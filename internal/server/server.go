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
	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/vfs"
)

// Options are the server's own settings.
type Options struct {
	// StateDir keeps generated host keys and certificates.
	StateDir string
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

	// users holds one account table per server type: every SSH listener
	// checks the SSH accounts. A table, once made, is only swapped.
	usersMu sync.Mutex
	users   map[string]*auth.Users

	mu      sync.Mutex
	running map[string]*listener
	closed  bool
}

type listener struct {
	cfg       model.Listener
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
}

// New returns a server with no listener and no account.
func New(log *slog.Logger, opt Options) *Server {
	if opt.QuotaBytes == 0 {
		opt.QuotaBytes = DefaultQuota
	}
	return &Server{opt: opt, log: log, users: map[string]*auth.Users{}, seed: vfs.Seed(), running: map[string]*listener{}}
}

// Users is the live account table of one server type (a protocol).
func (s *Server) Users(proto string) *auth.Users {
	s.usersMu.Lock()
	defer s.usersMu.Unlock()
	us, ok := s.users[proto]
	if !ok {
		us, _ = auth.New(nil)
		s.users[proto] = us
	}
	return us
}

// AccountCount is the number of accounts, all types together.
func (s *Server) AccountCount() int {
	s.usersMu.Lock()
	defer s.usersMu.Unlock()
	n := 0
	for _, us := range s.users {
		n += us.Len()
	}
	return n
}

// CheckAccount reports what SetAccounts would refuse in one account.
func (s *Server) CheckAccount(a model.Account) error {
	var errs []error
	if err := a.Validate(); err != nil {
		errs = append(errs, err)
	}
	if err := auth.Check(a); err != nil {
		errs = append(errs, err)
	}
	if a.Proto != "" {
		if _, info, err := plugin.Protocols.Lookup(a.Proto); err != nil {
			errs = append(errs, err)
		} else if len(info.Auth) == 0 {
			errs = append(errs, fmt.Errorf("%s servers have no accounts", a.Proto))
		} else if len(a.Keys) > 0 && !info.HasAuth(plugin.AuthPublicKey) {
			errs = append(errs, fmt.Errorf("%s accounts cannot sign in with keys", a.Proto))
		}
	}
	if a.Backend != "" {
		if _, err := s.backend(a.Backend, a.BackendOptions); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// SetAccounts replaces the account table. Nothing changes on error.
func (s *Server) SetAccounts(accounts []model.Account) error {
	var errs []error
	for _, a := range accounts {
		if err := s.CheckAccount(a); err != nil {
			errs = append(errs, fmt.Errorf("account %s: %w", a.Name, err))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	byProto := map[string][]model.Account{}
	for _, a := range accounts {
		byProto[a.Proto] = append(byProto[a.Proto], a)
	}
	// Check every table before swapping any: all or nothing.
	for proto, as := range byProto {
		if _, err := auth.New(as); err != nil {
			return fmt.Errorf("%s accounts: %w", proto, err)
		}
	}
	s.usersMu.Lock()
	protos := map[string]bool{}
	for p := range s.users {
		protos[p] = true
	}
	s.usersMu.Unlock()
	for p := range byProto {
		protos[p] = true
	}
	for p := range protos {
		if err := s.Users(p).Replace(byProto[p]); err != nil {
			return err
		}
	}
	return nil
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
	proto, _, err := plugin.Protocols.Lookup(lc.Proto)
	if err != nil {
		return nil, err
	}
	if lc.Backend != "" {
		if _, err := s.backend(lc.Backend, lc.BackendOptions); err != nil {
			return nil, err
		}
	}
	log := s.log.With("listener", lc.Name)
	users := s.Users(lc.Proto)
	if lc.AccountsOnly {
		users = users.Only(lc.Accounts)
	}
	env := plugin.Env{
		Log:        log,
		Listener:   lc,
		Users:      users,
		StateDir:   s.opt.StateDir,
		NewFiles:   func() *vfs.FS { return s.seed.Clone(s.opt.QuotaBytes) },
		RunBackend: s.runBackend(lc),
	}
	h, err := proto(lc.Options, env)
	if err != nil {
		return nil, fmt.Errorf("protocol %s: %w", lc.Proto, err)
	}
	return &listener{cfg: lc, transport: tr, handler: h, log: log, slots: make(chan struct{}, lc.MaxConns)}, nil
}

// runBackend picks the listener's backend, else the user's, else the
// default.
func (s *Server) runBackend(lc model.Listener) func(context.Context, *session.Session, auth.User) error {
	return func(ctx context.Context, sess *session.Session, u auth.User) error {
		name, opts := model.DefaultBackend, []byte(nil)
		switch {
		case lc.Backend != "":
			name, opts = lc.Backend, lc.BackendOptions
		case u.Backend != "":
			name, opts = u.Backend, u.BackendOptions
		}
		b, err := s.backend(name, opts)
		if err != nil {
			return err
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
	defer s.mu.Unlock()
	if s.closed {
		return nil, ErrClosed
	}
	old := s.running[l.cfg.Name]
	if old != nil {
		delete(s.running, l.cfg.Name)
		old.stop()
	}
	if err := s.start(l); err != nil {
		if old != nil {
			if again, perr := s.prepare(old.cfg); perr == nil && s.start(again) == nil {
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
	l.log.Info("listening", "addr", nl.Addr().String(), "proto", l.cfg.Proto, "transport", l.cfg.Transport)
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
		st := Status{Name: l.cfg.Name, Addr: l.nl.Addr().String(), At: l.since,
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
	l.log.Info("closed", "addr", l.nl.Addr().String())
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
			l.log.Error("accept", "err", err)
			return
		}
		if !l.take(c) {
			c.Close()
			continue
		}
		go l.serve(ctx, c)
	}
}

// take books a slot for a connection; false when max_conns is reached.
func (l *listener) take(c net.Conn) bool {
	select {
	case l.slots <- struct{}{}:
	default:
		l.refused.Add(1)
		l.log.Warn("connection refused: max_conns reached", "remote", c.RemoteAddr().String(), "max_conns", l.cfg.MaxConns)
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
	l.log.Debug("connection", "remote", c.RemoteAddr().String())
	if err := l.handler.Serve(ctx, c); err != nil && ctx.Err() == nil {
		l.log.Info("connection ended", "remote", c.RemoteAddr().String(), "err", err)
	}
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
}

func (c *addrConn) LocalAddr() net.Addr  { return c.local }
func (c *addrConn) RemoteAddr() net.Addr { return c.remote }
