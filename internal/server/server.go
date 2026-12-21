// Package server runs listeners and the connections they accept, through
// their transport, protocol and backend extensions.
//
// The set of listeners changes while the server runs: Open starts one (or
// replaces the one of the same name), Close stops one and every connection
// it accepted, SetAccounts swaps the account table. The server keeps no
// configuration of its own beyond what is running; what should run is the
// business of package control, which reads it from the database.
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"

	"github.com/nebuloss/pipelette/internal/auth"
	"github.com/nebuloss/pipelette/internal/charset"
	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/vfs"
)

// Options are the server's own settings.
type Options struct {
	// StateDir keeps generated host keys and certificates.
	StateDir string
	// OnConn, if set, is told of every connection when it ends, and of
	// every one refused (the connection log).
	OnConn func(Conn)
	// QuotaBytes is what one session may upload; 0 means 64 MiB.
	QuotaBytes int64
}

// DefaultQuota is the upload quota of a session when none is set.
const DefaultQuota = 64 << 20

// Server is the running set of listeners.
type Server struct {
	opt  Options
	log  *slog.Logger
	seed *vfs.FS

	// users holds each listener's account table, by listener name. A
	// table, once made, is only swapped, so a running listener sees
	// account changes at its next login.
	usersMu sync.Mutex
	users   map[string]*auth.Users

	mu      sync.Mutex
	running map[string]*listener
	closed  bool
}

type listener struct {
	cfg       model.Listener // as opened; its name may change since (name)
	name      atomic.Pointer[string]
	transport plugin.Transport
	handler   plugin.Handler
	log       *slog.Logger
	slots     chan struct{}

	nl      net.Listener
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup // the accept loop and every connection
	since   time.Time
	conns   atomic.Int64
	total   atomic.Int64
	refused atomic.Int64
	failed  atomic.Pointer[string] // accept loop error, if it died

	onConn func(Conn)
	openMu sync.Mutex
	// open are the connections now, by their remote address value: each
	// admin terminal's is its own (*auth.SignedInAddr), even from one browser.
	open map[net.Addr]*liveConn
	// login is how long a connection may take to sign in (protocols that
	// sign in only); 0: no limit.
	login time.Duration

	sessMu   sync.Mutex
	sessions map[uint64]*session.Session // the live ones
	// through: the proxy listener a live session's connection came
	// through, by session id; absent for a direct one.
	through map[uint64]int64
}

// Conn is one connection of a listener, for the connection log: who,
// from where, how much, how it ended.
type Conn struct {
	Listener   string
	ListenerID int64
	Remote     string
	// Admin: opened by the admin UI's terminal (server.Connect).
	Admin   bool
	User    string
	Started time.Time
	Ended   time.Time // zero while open
	In, Out int64
	// Refused over max_conns; Err how the protocol ended it, if not well.
	Refused bool
	Err     string
	// ProxyID: it came through that proxy listener's tunnel (Reach).
	ProxyID int64
	// ReachedID, on a proxy's connection: the listener its tunnel reached.
	ReachedID int64
}

// liveConn is an open connection's record and its byte counters.
type liveConn struct {
	Conn
	in, out atomic.Int64
	c       net.Conn
	pending atomic.Bool // under the login deadline
}

// LoginTimeout is how long a connection to a protocol that signs in may
// take to do so (SSH handshake and auth, a login prompt): sockets that say
// nothing would otherwise hold their max_conns slot for ever.
var LoginTimeout = 60 * time.Second

// New returns a server with no listener and no account.
func New(log *slog.Logger, opt Options) *Server {
	if opt.QuotaBytes == 0 {
		opt.QuotaBytes = DefaultQuota
	}
	return &Server{opt: opt, log: log, users: map[string]*auth.Users{}, seed: vfs.Seed(), running: map[string]*listener{}}
}

// Rename gives a running listener a new name in place: its connections
// and its account table go on. False when it is not running or the new
// name is taken.
func (s *Server) Rename(old, name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.running[old]
	if !ok || s.running[name] != nil {
		return false
	}
	delete(s.running, old)
	l.name.Store(&name)
	s.running[name] = l
	s.usersMu.Lock()
	if us, ok := s.users[old]; ok {
		delete(s.users, old)
		s.users[name] = us
	}
	s.usersMu.Unlock()
	return true
}

// SetOnConn sets the connection log's hook (Options.OnConn); listeners
// opened afterwards report to it.
func (s *Server) SetOnConn(f func(Conn)) {
	s.mu.Lock()
	s.opt.OnConn = f
	s.mu.Unlock()
}

// Users is the live account table of a listener, by name; empty until
// SetAccounts fills it.
func (s *Server) Users(listener string) *auth.Users {
	s.usersMu.Lock()
	defer s.usersMu.Unlock()
	us, ok := s.users[listener]
	if !ok {
		us, _ = auth.New(nil)
		s.users[listener] = us
	}
	return us
}

// CheckAccount reports what SetAccounts would refuse in one account of
// a listener of protocol proto.
func (s *Server) CheckAccount(proto string, a model.Account) error {
	var errs []error
	if err := a.Validate(); err != nil {
		errs = append(errs, err)
	}
	if err := auth.Check(a); err != nil {
		errs = append(errs, err)
	}
	// Turned off or not: its accounts can still be edited.
	if info, ok := plugin.Protocols.Info(proto); !ok {
		errs = append(errs, fmt.Errorf("unknown protocol %q", proto))
	} else if len(info.Auth) == 0 {
		errs = append(errs, fmt.Errorf("%s servers have no accounts", proto))
	} else {
		if len(a.Keys) > 0 && !info.HasAuth(plugin.AuthPublicKey) {
			errs = append(errs, fmt.Errorf("%s servers do not take keys", proto))
		}
		// The protocol's own rule for the name's form.
		if name, err := info.CheckAccountName(a.Name); err != nil {
			errs = append(errs, err)
		} else if name != a.Name {
			errs = append(errs, fmt.Errorf("name %q: %s accounts write it %q", a.Name, proto, name))
		}
	}
	// A backend turned off in Settings may still be named: the account
	// stays usable (renamed, its password changed, removed) and its
	// sessions fail until the backend is on again. Refusing it here would
	// make SetAccounts refuse the whole table, which then keeps a removed
	// account, key or password working.
	if a.Backend != "" {
		if _, err := s.backend(a.Backend, a.BackendOptions); err != nil && !errors.Is(err, plugin.ErrOff) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// NormalizeAccount writes an account's name in the form its protocol
// stores it (plugin.Info.CheckAccountName: an upper case MPE user name,
// say). Errors are CheckAccount's to report.
func (s *Server) NormalizeAccount(proto string, a *model.Account) {
	info, ok := plugin.Protocols.Info(proto)
	if !ok {
		return
	}
	if name, err := info.CheckAccountName(a.Name); err == nil {
		a.Name = name
	}
}

// SetAccounts replaces the account table of a listener (proto is its
// protocol). Nothing changes on error.
func (s *Server) SetAccounts(listener, proto string, accounts []model.Account) error {
	var errs []error
	for _, a := range accounts {
		if err := s.CheckAccount(proto, a); err != nil {
			errs = append(errs, fmt.Errorf("account %s: %w", a.Name, err))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	return s.Users(listener).Replace(accounts)
}

// AccountCount is the number of accounts, every listener together.
func (s *Server) AccountCount() int {
	s.usersMu.Lock()
	defer s.usersMu.Unlock()
	n := 0
	for _, us := range s.users {
		n += us.Len()
	}
	return n
}

// Check resolves every extension a listener names and builds its handler,
// without opening anything: a bad name or option fails here.
func (s *Server) Check(l model.Listener) error {
	_, err := s.prepare(l)
	return err
}

func (s *Server) backend(name string, opts []byte) (plugin.Backend, error) {
	factory, _, err := plugin.Backends.Lookup(name)
	if err != nil {
		return nil, err
	}
	b, err := factory(opts)
	if err != nil {
		return nil, fmt.Errorf("backend %s: %w", name, err)
	}
	return b, nil
}

func (s *Server) prepare(lc model.Listener) (*listener, error) {
	lc.Normalize()
	if err := lc.Validate(); err != nil {
		return nil, err
	}
	tr, _, err := plugin.Transports.Lookup(lc.Transport)
	if err != nil {
		return nil, err
	}
	proto, pinfo, err := plugin.Protocols.Lookup(lc.Proto)
	if err != nil {
		return nil, err
	}
	var greeter plugin.Greeter
	if lc.Backend != "" {
		b, err := s.backend(lc.Backend, lc.BackendOptions)
		if err != nil {
			return nil, err
		}
		// A backend with its own logon dialog runs it on the protocols
		// that have none (plugin.Env.Logon).
		greeter, _ = b.(plugin.Greeter)
	}
	// listener_id, not the name, says whose a record is: a rename does not
	// cut a server from its logs.
	log := s.log.With("listener", lc.Name, "listener_id", lc.ID)
	users := s.Users(lc.Name)
	env := plugin.Env{
		Log:        log,
		Listener:   lc,
		Users:      users,
		StateDir:   s.opt.StateDir,
		NewFiles:   func() *vfs.FS { return s.seed.Clone(s.opt.QuotaBytes) },
		RunBackend: s.runBackend(lc),
		Greeter:    greeter,
	}
	l := &listener{cfg: lc, transport: tr, log: log, slots: make(chan struct{}, lc.MaxConns), onConn: s.opt.OnConn, open: map[net.Addr]*liveConn{}}
	l.name.Store(&lc.Name)
	if len(pinfo.Auth) > 0 {
		l.login = LoginTimeout
	}
	env.SignedIn = l.signedIn
	env.OnSession = l.addSession
	env.Reach = func(port int, local, remote net.Addr) (net.Conn, string, error) {
		return s.Reach(port, local, remote, l)
	}
	h, err := proto(lc.Options, env)
	if err != nil {
		return nil, fmt.Errorf("protocol %s: %w", lc.Proto, err)
	}
	l.handler = h
	return l, nil
}

// runBackend picks the listener's backend, else the user's, else the
// default; on a block terminal, the forms application when that one is
// not a form application (docs/ARCHITECTURE.md, "Terminal types and
// device binding").
func (s *Server) runBackend(lc model.Listener) func(context.Context, *session.Session, auth.User) error {
	return func(ctx context.Context, sess *session.Session, u auth.User) error {
		name, opts := model.DefaultBackend, []byte(nil)
		admin, _ := sess.Remote().(*auth.SignedInAddr)
		switch {
		case lc.Backend != "":
			name, opts = lc.Backend, lc.BackendOptions
		case admin != nil && admin.Backend != "":
			name, opts = admin.Backend, admin.BackendOptions
		case u.Backend != "":
			name, opts = u.Backend, u.BackendOptions
		}
		if sess.Channel() != nil {
			// A block terminal can only be a form terminal: an emulation
			// that needs another device gives way to the forms one.
			if info, ok := plugin.Backends.Info(name); ok && (info.Landing == nil || info.Landing.Device != plugin.DeviceForm) {
				sess.Log().Info("The terminal is a block terminal: running the forms application instead of the backend",
					"backend", name, "term", sess.RequestedTerm(), "instead", model.FormBackend)
				name, opts = model.FormBackend, nil
			}
		}
		b, err := s.backend(name, opts)
		if err != nil {
			return err
		}
		// The account's TERM, when the client sent none.
		sess.SetDefaultTerm(u.Term)
		// The account's character set, over the server's.
		if u.Charset != "" {
			if cs, ok := charset.Lookup(u.Charset); ok && cs != sess.Charset() {
				sess.SetCharset(cs)
			}
		}
		sess.SetFact("backend", name)
		return b.Run(ctx, sess)
	}
}

// ErrClosed is returned by Open once Shutdown has been called.
var ErrClosed = errors.New("server is shut down")

// Open starts a listener and returns its bound address. A listener of the
// same name is closed first, with its connections; if the new one cannot
// open, the old one is opened again and the error returned.
func (s *Server) Open(lc model.Listener) (net.Addr, error) {
	l, err := s.prepare(lc)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, ErrClosed
	}
	old := s.running[l.cfg.Name]
	delete(s.running, l.cfg.Name)
	s.mu.Unlock()
	// Stopped without the lock: stop waits for its connections, and one
	// may call into the server as it ends (a proxy's tunnel, Reach). Opens
	// of one name are serialized by the caller (package control).
	if old != nil {
		old.stop()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, ErrClosed
	}
	if err := s.start(l); err != nil {
		if old != nil {
			cfg := old.cfg
			cfg.Name = old.Name()
			if again, perr := s.prepare(cfg); perr == nil && s.start(again) == nil {
				s.running[again.cfg.Name] = again
			}
		}
		return nil, err
	}
	s.running[l.cfg.Name] = l
	return l.nl.Addr(), nil
}

func (s *Server) start(l *listener) error {
	ctx, cancel := context.WithCancel(context.Background())
	nl, err := l.transport(ctx, l.cfg.Addr, l.cfg.TransportOptions, plugin.TransportEnv{Log: l.log, StateDir: s.opt.StateDir})
	if err != nil {
		cancel()
		return err
	}
	l.nl, l.ctx, l.cancel, l.since = nl, ctx, cancel, time.Now()
	l.log.Info("Server is listening", "addr", nl.Addr().String(), "proto", l.cfg.Proto, "transport", l.cfg.Transport)
	l.wg.Add(1)
	go func() {
		defer l.wg.Done()
		l.accept(ctx)
	}()
	return nil
}

// Close stops the named listener and every connection it accepted. It
// reports whether one was running.
func (s *Server) Close(name string) bool {
	s.mu.Lock()
	l := s.running[name]
	delete(s.running, name)
	s.mu.Unlock()
	// Its accounts go with it; SetAccounts gives them again before an
	// Open under this name.
	s.usersMu.Lock()
	delete(s.users, name)
	s.usersMu.Unlock()
	if l == nil {
		return false
	}
	l.stop()
	return true
}

// Shutdown closes every listener and connection; Open fails afterwards.
func (s *Server) Shutdown() {
	s.mu.Lock()
	s.closed = true
	all := make([]*listener, 0, len(s.running))
	for _, l := range s.running {
		all = append(all, l)
	}
	s.running = map[string]*listener{}
	s.mu.Unlock()
	var wg sync.WaitGroup
	for _, l := range all {
		wg.Go(l.stop)
	}
	wg.Wait()
}

// Status is what the admin UI shows of a running listener.
type Status struct {
	Name string    `json:"name"`
	Addr string    `json:"addr"`
	At   time.Time `json:"since"`
	// Conns is open now; Total since it opened; Refused over max_conns.
	Conns   int64 `json:"conns"`
	Total   int64 `json:"total"`
	Refused int64 `json:"refused"`
	// Error is set when the accept loop died.
	Error string `json:"error,omitempty"`
}

// Running lists the running listeners, by name.
func (s *Server) Running() []Status {
	s.mu.Lock()
	out := make([]Status, 0, len(s.running))
	for _, l := range s.running {
		st := Status{Name: l.Name(), Addr: l.nl.Addr().String(), At: l.since,
			Conns: l.conns.Load(), Total: l.total.Load(), Refused: l.refused.Load()}
		if e := l.failed.Load(); e != nil {
			st.Error = *e
		}
		out = append(out, st)
	}
	s.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Addr returns a running listener's bound address.
func (s *Server) Addr(name string) (net.Addr, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.running[name]
	if !ok {
		return nil, false
	}
	return l.nl.Addr(), true
}

func (l *listener) stop() {
	l.cancel()
	l.nl.Close()
	// Every connection is closed by its AfterFunc, which ends its session.
	l.wg.Wait()
	l.log.Info("Server stopped listening", "addr", l.nl.Addr().String())
}

func (l *listener) accept(ctx context.Context) {
	for {
		c, err := l.nl.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				time.Sleep(50 * time.Millisecond)
				continue
			}
			msg := err.Error()
			l.failed.Store(&msg)
			l.log.Error("Server stopped accepting connections", "err", err)
			return
		}
		if !l.take(c) {
			c.Close()
			continue
		}
		go l.serve(ctx, c)
	}
}

// Name is the listener's name now (Rename changes it while it runs).
func (l *listener) Name() string { return *l.name.Load() }

// take books a slot for a connection; false when max_conns is reached.
func (l *listener) take(c net.Conn) bool {
	select {
	case l.slots <- struct{}{}:
	default:
		l.refused.Add(1)
		l.log.Warn("Refused a connection: too many at once", "remote", c.RemoteAddr().String(), "max_conns", l.cfg.MaxConns)
		if l.onConn != nil {
			now := time.Now()
			rec := l.newConn(c, now)
			rec.Ended, rec.Refused = now, true
			l.onConn(rec.snapshot())
		}
		return false
	}
	l.total.Add(1)
	l.conns.Add(1)
	l.wg.Add(1)
	return true
}

// serve runs the protocol on a connection that holds a slot.
func (l *listener) serve(ctx context.Context, c net.Conn) {
	defer l.wg.Done()
	defer l.conns.Add(-1)
	defer func() { <-l.slots }()
	defer c.Close()
	// Closing the connection on shutdown unblocks the protocol.
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	l.log.Debug("Accepted a connection", "remote", c.RemoteAddr().String())
	rec := l.newConn(c, time.Now())
	rec.c = c
	key := c.RemoteAddr()
	if l.login > 0 {
		rec.pending.Store(true)
		c.SetDeadline(time.Now().Add(l.login))
	}
	l.openMu.Lock()
	l.open[key] = rec
	l.openMu.Unlock()
	err := l.handler.Serve(ctx, &countConn{Conn: c, rec: rec})
	failed := err != nil && ctx.Err() == nil
	if failed {
		l.log.Info("A connection ended with an error", "remote", key.String(), "err", err)
	}
	l.openMu.Lock()
	delete(l.open, key)
	rec.Ended = time.Now()
	if failed {
		rec.Err = err.Error()
	}
	l.openMu.Unlock()
	if l.onConn != nil {
		l.onConn(rec.snapshot())
	}
}

func (l *listener) newConn(c net.Conn, at time.Time) *liveConn {
	_, admin := auth.SignedIn(c.RemoteAddr())
	remote := c.RemoteAddr()
	if a, ok := remote.(*auth.SignedInAddr); ok {
		remote = a.Addr
	}
	rec := &liveConn{Conn: Conn{Listener: l.Name(), ListenerID: l.cfg.ID, Remote: remote.String(), Admin: admin || isAdminConn(c), Started: at}}
	if a, ok := c.(*addrConn); ok && a.proxied {
		rec.ProxyID = a.proxy
	}
	return rec
}

// record is the open connection from remote: by its address value, else
// (a protocol that wraps the address) by its text among the network ones.
// Under openMu.
func (l *listener) record(remote net.Addr) *liveConn {
	if rec := l.open[remote]; rec != nil {
		return rec
	}
	for k, r := range l.open {
		if _, admin := k.(*auth.SignedInAddr); !admin && k.String() == remote.String() {
			return r
		}
	}
	return nil
}

// reached records, on the proxy connection from remote, the listener its
// tunnel reached.
func (l *listener) reached(remote net.Addr, id int64) {
	l.openMu.Lock()
	defer l.openMu.Unlock()
	if rec := l.record(remote); rec != nil {
		rec.ReachedID = id
	}
}

// signedIn records who signed in on the connection from remote, and lifts
// its login deadline.
func (l *listener) signedIn(remote net.Addr, user string) {
	l.openMu.Lock()
	defer l.openMu.Unlock()
	rec := l.record(remote)
	if rec == nil {
		return
	}
	rec.User = user
	if rec.pending.Swap(false) {
		rec.c.SetDeadline(time.Time{})
	}
}

// snapshot copies a record with its byte counts.
func (c *liveConn) snapshot() Conn {
	out := c.Conn
	out.In, out.Out = c.in.Load(), c.out.Load()
	return out
}

// addSession lists a session until it ends.
func (l *listener) addSession(s *session.Session) {
	var proxy int64
	if r := s.Remote(); r != nil {
		l.openMu.Lock()
		if rec := l.record(r); rec != nil {
			proxy = rec.ProxyID
		}
		l.openMu.Unlock()
	}
	l.sessMu.Lock()
	if l.sessions == nil {
		l.sessions = map[uint64]*session.Session{}
		l.through = map[uint64]int64{}
	}
	l.sessions[s.ID()] = s
	if proxy != 0 {
		l.through[s.ID()] = proxy
	}
	l.sessMu.Unlock()
	go func() {
		<-s.Done()
		l.sessMu.Lock()
		delete(l.sessions, s.ID())
		delete(l.through, s.ID())
		l.sessMu.Unlock()
	}()
}

// Through is the id of the proxy listener a live session came through,
// 0 for a direct one or a session that is gone.
func (s *Server) Through(id uint64) int64 {
	s.mu.Lock()
	ls := make([]*listener, 0, len(s.running))
	for _, l := range s.running {
		ls = append(ls, l)
	}
	s.mu.Unlock()
	for _, l := range ls {
		l.sessMu.Lock()
		p := l.through[id]
		l.sessMu.Unlock()
		if p != 0 {
			return p
		}
	}
	return 0
}

// Sessions returns a running listener's live sessions, oldest first.
func (s *Server) Sessions(name string) []*session.Session {
	s.mu.Lock()
	l, ok := s.running[name]
	s.mu.Unlock()
	if !ok {
		return nil
	}
	l.sessMu.Lock()
	defer l.sessMu.Unlock()
	out := make([]*session.Session, 0, len(l.sessions))
	for _, x := range l.sessions {
		out = append(out, x)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID() < out[j].ID() })
	return out
}

// Session finds a live session of any running listener by its id.
func (s *Server) Session(id uint64) *session.Session {
	s.mu.Lock()
	ls := make([]*listener, 0, len(s.running))
	for _, l := range s.running {
		ls = append(ls, l)
	}
	s.mu.Unlock()
	for _, l := range ls {
		l.sessMu.Lock()
		x := l.sessions[id]
		l.sessMu.Unlock()
		if x != nil {
			return x
		}
	}
	return nil
}

// Open returns a listener's connections now, oldest first.
func (s *Server) OpenConns(name string) []Conn {
	s.mu.Lock()
	l, ok := s.running[name]
	s.mu.Unlock()
	if !ok {
		return nil
	}
	l.openMu.Lock()
	defer l.openMu.Unlock()
	out := make([]Conn, 0, len(l.open))
	for _, c := range l.open {
		out = append(out, c.snapshot())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Started.Before(out[j].Started) })
	return out
}

// countConn counts what a connection carries, for its record.
type countConn struct {
	net.Conn
	rec *liveConn
}

func (c *countConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	c.rec.in.Add(int64(n))
	return n, err
}

func (c *countConn) Write(b []byte) (int, error) {
	n, err := c.Conn.Write(b)
	c.rec.out.Add(int64(n))
	return n, err
}

// ErrNotRunning is Connect's error for a listener that is not open.
var ErrNotRunning = errors.New("this server is not running")

// ErrFull is Connect's error when the listener has max_conns connections.
var ErrFull = errors.New("this server has max_conns connections already")

// Connect opens a connection to a running listener inside the process,
// as if a client had connected from remote (the admin UI's browser): the
// listener's protocol serves the other end, counted, limited by
// max_conns and closed with the listener like any connection. Nothing
// touches the network.
func (s *Server) Connect(name string, remote net.Addr) (net.Conn, error) {
	// Under s.mu: a listener is taken out of running before it stops, so
	// the slot is booked before stop can wait for the connections.
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.running[name]
	if !ok || l.ctx.Err() != nil {
		return nil, ErrNotRunning
	}
	client, srv, err := socketPair()
	if err != nil {
		return nil, err
	}
	sc := &addrConn{Conn: srv, local: l.nl.Addr(), remote: remote}
	if !l.take(sc) {
		client.Close()
		srv.Close()
		return nil, ErrFull
	}
	go l.serve(l.ctx, sc)
	return &addrConn{Conn: client, local: remote, remote: l.nl.Addr()}, nil
}

// ErrNoServer: no running server listens on the port a proxy asked for.
var ErrNoServer = errors.New("no pipelette server on that port")

// Reach opens a connection inside the process to the running listener
// bound on port, for a proxy (SOCKS, HTTP CONNECT) on listener from: the
// tunnel ends at pipelette's own servers, never further. The connection
// counts as the target's, with the client's address, not as an admin one.
func (s *Server) Reach(port int, local, remote net.Addr, from *listener) (net.Conn, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var l *listener
	for _, r := range s.running {
		if a, ok := r.nl.Addr().(*net.TCPAddr); ok && a.Port == port && r != from && r.ctx.Err() == nil {
			l = r
			break
		}
	}
	if l == nil {
		return nil, "", ErrNoServer
	}
	client, srv, err := socketPair()
	if err != nil {
		return nil, "", err
	}
	sc := &addrConn{Conn: srv, local: reachedAt(local, l.nl.Addr()), remote: remote, proxied: true}
	if from != nil {
		sc.proxy = from.cfg.ID
	}
	if !l.take(sc) {
		client.Close()
		srv.Close()
		return nil, "", ErrFull
	}
	var served net.Conn = sc
	if w, ok := l.nl.(plugin.Wrapper); ok {
		// The tunnel's client speaks what a direct one does: TLS on a
		// TLS listener.
		served = w.Wrap(sc)
	}
	go l.serve(l.ctx, served)
	if from != nil {
		from.reached(remote, l.cfg.ID)
	}
	return &addrConn{Conn: client, local: remote, remote: l.nl.Addr(), proxied: true}, l.Name(), nil
}

// reachedAt is the local address a tunnelled connection gets: the
// address the client reached the proxy at, with the server's port, so a
// server that announces its own address (FTP PASV, EPSV) gives one the
// client can reach rather than the listener's 0.0.0.0 or [::]. The
// listener's own when the proxy's is not a known IP.
func reachedAt(proxy, server net.Addr) net.Addr {
	p, ok1 := proxy.(*net.TCPAddr)
	s, ok2 := server.(*net.TCPAddr)
	if !ok1 || !ok2 || p.IP == nil || p.IP.IsUnspecified() {
		return server
	}
	return &net.TCPAddr{IP: p.IP, Port: s.Port, Zone: p.Zone}
}

// socketPair returns the two ends of an AF_UNIX stream socket pair: a
// connection inside the process, buffered by the kernel both ways (a
// net.Pipe is not, and two ends writing at once, as telnet negotiation
// does, would block each other) and with deadlines.
func socketPair() (net.Conn, net.Conn, error) {
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}
	var conns [2]net.Conn
	for i, fd := range fds {
		f := os.NewFile(uintptr(fd), "pipelette-admin")
		c, err := net.FileConn(f)
		f.Close() // FileConn holds its own copy
		if err != nil {
			for _, o := range conns[:i] {
				o.Close()
			}
			for _, o := range fds[i+1:] {
				unix.Close(o)
			}
			return nil, nil, err
		}
		conns[i] = c
	}
	return conns[0], conns[1], nil
}

// addrConn gives a pipe end the addresses of the connection it stands for.
type addrConn struct {
	net.Conn
	local, remote net.Addr
	proxied       bool  // Reach's: a proxy's tunnel, not the admin terminal
	proxy         int64 // Reach's: the proxy listener's id
}

func (c *addrConn) LocalAddr() net.Addr  { return c.local }
func (c *addrConn) RemoteAddr() net.Addr { return c.remote }

// isAdminConn: a connection server.Connect made inside the process.
func isAdminConn(c net.Conn) bool {
	a, ok := c.(*addrConn)
	return ok && !a.proxied
}
