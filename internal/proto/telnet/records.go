package telnet

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/nebuloss/pipelette/internal/auth"
	"github.com/nebuloss/pipelette/internal/form"
	"github.com/nebuloss/pipelette/internal/ibm/ebcdic"
	"github.com/nebuloss/pipelette/internal/login"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/termio"
)

// Block-mode terminals (IBM 3270, 5250) do not send characters to a line
// discipline: they exchange whole records, each ended by IAC EOR (RFC
// 885), with BINARY on both ways (RFC 856). A BlockMode takes such a
// connection over once negotiation shows it is one (RFC 1576, RFC 2355,
// RFC 1205): it does the wire's part (records agreed, TN3270E, RFC 4777
// automatic sign-on, printer sessions), then ServeBlock gives the
// session its record channel and runs the backend, whose form terminal
// form.Open binds to the channel (docs/ARCHITECTURE.md, "Terminal types
// and device binding").

// BlockMode is a record-mode application, registered by its package.
type BlockMode struct {
	// Match reports, once negotiation has settled, whether the
	// connection is for this mode: its terminal type, or an option's
	// state (TN3270E). Called with the negotiation lock held.
	Match func(c *Conn) bool
	// Serve runs the connection: the wire's part, then ServeBlock (a
	// display) or a printer session.
	Serve func(ctx context.Context, c *Conn, env plugin.Env, o BlockOptions) error
}

// BlockOptions are the listener's settings a block mode uses.
type BlockOptions struct {
	// Login is the listener's setting: false means run as Account (one
	// of the server's accounts) without asking.
	Login   bool
	Account string
	// IndFile is the 3270 file transfer mode: "auto", "dft" or "cut".
	IndFile string
	// PrintRepeat is how often a 5250 printer gets its test job again;
	// 0 is once.
	PrintRepeat time.Duration
	// Page is the host's EBCDIC code page (option code_page).
	Page *ebcdic.Page
}

// BlockModes is the registry of block modes, listed with the other
// extensions (the admin's catalog, `pipelette list`); one turned off in
// Settings is not taken.
var BlockModes = plugin.NewRegistry[BlockMode]("telnet block mode")

func init() { plugin.AddLister(BlockModes) }

// RegisterBlockMode adds a block mode; it panics on a duplicate name.
func RegisterBlockMode(info plugin.Info, m BlockMode) { BlockModes.Register(info, m) }

// blockMode is the mode this connection matches, if any, and its name;
// only names it, when not empty (an IBM 3270 or 5250 host only).
func (c *Conn) blockMode(only string) (string, BlockMode, bool) {
	infos := BlockModes.Infos()
	names := make([]string, 0, len(infos))
	for _, i := range infos {
		names = append(names, i.Name)
	}
	sort.Strings(names)
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, n := range names {
		if only != "" && n != only {
			continue
		}
		m, _, err := BlockModes.Lookup(n)
		if err == nil && m.Match(c) {
			return n, m, true
		}
	}
	return "", BlockMode{}, false
}

// BlockSignOn is what a block mode knows of the user before the
// backend, for ServeBlock.
type BlockSignOn struct {
	// User was signed on by the wire already (RFC 4777 automatic
	// sign-on); "" shows the sign-on panel.
	User string
	// Hint fills the sign-on panel's user field; Message is shown on it
	// first (a refused automatic sign-on).
	Hint, Message string
}

// errLeft: the user left the sign-on panel; the connection ends.
var errLeft = errors.New("telnet: the user left the sign-on panel")

// ServeBlock runs a block terminal's session once the wire is ready: ch
// becomes the session's record channel, the user signs on (the
// listener's account when login is off, the admin's on the admin
// terminal, the one the wire signed on, else the sign-on panel of the
// forms application, form.SignOn, on the session's form terminal), and
// the backend runs (plugin.Env.RunBackend) on the same form terminal.
func (c *Conn) ServeBlock(ctx context.Context, env plugin.Env, o BlockOptions, ch termio.Channel, so BlockSignOn) error {
	s := c.s
	s.SetChannel(ch)
	defer form.Close(s)
	u, err := c.blockUser(ctx, env, o, so)
	if errors.Is(err, errLeft) {
		return nil
	}
	if err != nil {
		return err
	}
	return env.RunBackend(ctx, s, u)
}

func (c *Conn) blockUser(ctx context.Context, env plugin.Env, o BlockOptions, so BlockSignOn) (auth.User, error) {
	s := c.s
	if !o.Login {
		return login.As(s, env.Users, o.Account)
	}
	known := func(name string) auth.User {
		if u, ok := env.Users.Lookup(name); ok {
			return u
		}
		return auth.User{Name: name}
	}
	if name, ok := auth.SignedIn(s.Remote()); ok {
		s.SetUser(name)
		return known(name), nil
	}
	if so.User != "" {
		return known(so.User), nil
	}
	t, err := form.Open(ctx, s, form.Options{})
	if err != nil {
		return auth.User{}, err
	}
	name, err := form.SignOn(ctx, t, form.Session{S: s, Users: env.Users, SignOn: true, UserHint: so.Hint, Message: so.Message, Log: c.log})
	switch {
	case err != nil:
		return auth.User{}, err
	case name == "":
		return auth.User{}, errLeft
	}
	return known(name), nil
}

// records is the record-mode state: data gathered until IAC EOR.
type records struct {
	mu  sync.Mutex
	on  bool
	buf []byte
	out chan []byte
}

// maxRecord bounds one inbound record: a 27x132 screen read back whole
// with its orders is well under it.
const maxRecord = 64 << 10

// ErrClosed: the client went away while a record was awaited.
var ErrClosed = errors.New("telnet: connection closed")

// StartRecords switches the connection to record mode: from now on,
// client data is gathered into records (ReadRecord) instead of going to
// the session's line discipline.
func (c *Conn) StartRecords() {
	c.rec.mu.Lock()
	defer c.rec.mu.Unlock()
	if !c.rec.on {
		c.rec.on = true
		c.rec.out = make(chan []byte, 16)
		// Records are binary whatever BINARY's state (TN3270E implies
		// it, RFC 2355): no NVT CR rule may touch them.
		c.binIn.Store(true)
	}
}

// data takes client data in record mode; false: not in record mode.
func (c *Conn) recordData(p []byte) bool {
	c.rec.mu.Lock()
	defer c.rec.mu.Unlock()
	if !c.rec.on {
		return false
	}
	if len(c.rec.buf)+len(p) > maxRecord {
		c.log.Warn("Dropped an oversized telnet record", "bytes", len(c.rec.buf)+len(p))
		c.rec.buf = c.rec.buf[:0]
		return true
	}
	c.rec.buf = append(c.rec.buf, p...)
	return true
}

// recordEnd ends the record under way (IAC EOR in record mode).
func (c *Conn) recordEnd() bool {
	c.rec.mu.Lock()
	defer c.rec.mu.Unlock()
	if !c.rec.on {
		return false
	}
	r := append([]byte(nil), c.rec.buf...)
	c.rec.buf = c.rec.buf[:0]
	select {
	case c.rec.out <- r:
	default:
		c.log.Warn("Dropped a telnet record: the application is not reading")
	}
	return true
}

// ReadRecord returns the next record the client sent (IAC IAC undoubled,
// without its IAC EOR).
func (c *Conn) ReadRecord(ctx context.Context) ([]byte, error) {
	select {
	case r := <-c.rec.out:
		return r, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.s.Done():
		return nil, ErrClosed
	}
}

// ReadRecordTimeout is ReadRecord with a time limit; ok false when it
// passed.
func (c *Conn) ReadRecordTimeout(ctx context.Context, d time.Duration) (r []byte, ok bool, err error) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case r := <-c.rec.out:
		return r, true, nil
	case <-t.C:
		return nil, false, nil
	case <-ctx.Done():
		return nil, false, ctx.Err()
	case <-c.s.Done():
		return nil, false, ErrClosed
	}
}

// WriteRecord sends one record: IAC doubled, then IAC EOR.
func (c *Conn) WriteRecord(rec []byte) error {
	b := make([]byte, 0, len(rec)+len(rec)/64+2)
	for _, x := range rec {
		if x == IAC {
			b = append(b, IAC)
		}
		b = append(b, x)
	}
	b = append(b, IAC, EOR)
	return c.w.command(b)
}

// RequestRecords asks for BINARY and END-OF-RECORD both ways (RFC 1576)
// and waits, up to d, for the client to agree; it reports whether all
// four sides are on.
func (c *Conn) RequestRecords(ctx context.Context, d time.Duration) bool {
	c.mu.Lock()
	for _, code := range []byte{OptBinary, OptEOR} {
		c.Request(Us, code, true)
		c.Request(Him, code, true)
	}
	c.mu.Unlock()
	t := time.NewTimer(d)
	defer t.Stop()
	for {
		c.mu.Lock()
		ok := c.Enabled(Us, OptBinary) && c.Enabled(Him, OptBinary) && c.Enabled(Us, OptEOR) && c.Enabled(Him, OptEOR)
		c.mu.Unlock()
		if ok {
			return true
		}
		select {
		case <-c.kick:
		case <-t.C:
			return false
		case <-ctx.Done():
			return false
		case <-c.s.Done():
			return false
		}
	}
}

// EnvAsker is implemented by the NEW-ENVIRON handler: Ask sends SEND
// with a list of variables (the bytes after SEND, RFC 1572) and reports
// whether it could (the client agreed to NEW-ENVIRON); Busy is true
// until the answer (IS) arrives.
type EnvAsker interface {
	Ask(list []byte) bool
	Busy() bool
}

// AskEnv asks the client for environment variables through NEW-ENVIRON
// and waits, up to d, for its answer: a block mode asking again with its
// own list (RFC 4777's server seed travels in one). It reports whether
// the answer came.
func (c *Conn) AskEnv(ctx context.Context, list []byte, d time.Duration) bool {
	c.mu.Lock()
	a, ok := c.handlers[OptNewEnviron].(EnvAsker)
	ok = ok && a.Ask(list)
	c.mu.Unlock()
	if !ok {
		return false
	}
	t := time.NewTimer(d)
	defer t.Stop()
	for {
		c.mu.Lock()
		busy := a.Busy()
		c.mu.Unlock()
		if !busy {
			return true
		}
		select {
		case <-c.kick:
		case <-t.C:
			return false
		case <-ctx.Done():
			return false
		case <-c.s.Done():
			return false
		}
	}
}

// Lock takes the negotiation lock, for a block mode calling the option
// methods (Request, SendSub, Handler) as handlers do.
func (c *Conn) Lock() { c.mu.Lock() }

// Unlock releases the negotiation lock.
func (c *Conn) Unlock() { c.mu.Unlock() }
