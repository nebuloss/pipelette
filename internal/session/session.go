// Package session is the contract between protocols and backends.
//
// A protocol creates a Session when a client connects, feeds it what the
// client sends (Input) and what it negotiated (SetTerm, SetSize...), and
// gives it a writer towards the client. A backend reads and writes the
// session and never knows which protocol carried it.
package session

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nebuloss/pipelette/internal/charset"
	"github.com/nebuloss/pipelette/internal/ldisc"
	"github.com/nebuloss/pipelette/internal/termio"
	"github.com/nebuloss/pipelette/internal/vfs"
)

// Size is the terminal size.
type Size struct {
	Cols, Rows       int
	XPixels, YPixels int
}

// Speed is the line speed in bits per second.
type Speed struct{ Tx, Rx int }

// EventKind says what changed.
type EventKind int

const (
	EventResize EventKind = iota + 1
	EventTerm
	EventSpeed
	EventEnv
	EventBreak
	EventSignal
)

func (k EventKind) String() string {
	switch k {
	case EventResize:
		return "resize"
	case EventTerm:
		return "term"
	case EventSpeed:
		return "speed"
	case EventEnv:
		return "env"
	case EventBreak:
		return "break"
	case EventSignal:
		return "signal"
	}
	return "unknown"
}

// Event is a change a backend may react to.
type Event struct {
	Kind  EventKind
	Size  Size
	Term  string
	Speed Speed
	Name  string
	Value string
}

// Params are fixed when the session is created.
type Params struct {
	Protocol string
	Listener string
	// ListenerID is the listener's row id: unlike its name, it never changes.
	ListenerID int64
	Local      net.Addr
	Remote     net.Addr
	// Output is the protocol's writer towards the client (it encodes
	// the protocol's framing, e.g. telnet IAC doubling).
	Output io.Writer
	Log    *slog.Logger
	Files  *vfs.FS
	Term   string
	Size   Size
	// Modes are the initial line discipline modes; zero means Sane.
	Modes *ldisc.Modes
	// OnUser, if set, is told who logged in (the connection log).
	OnUser func(user string)
	// TermDefault says Term is the server's default, the client having
	// sent none (yet): an account's own default may replace it.
	TermDefault bool
	// TermForced keeps Term whatever the client asks for; what it asks
	// for is kept as RequestedTerm. TermRequested is what it asked for at
	// the start.
	TermForced    bool
	TermRequested string
	// Driver, if set, serves ReadRecord and WriteRecord: the protocol
	// reads records natively (NS/VT). Else termio.Stream does, on the
	// line discipline.
	Driver termio.Driver
	// Charset is the character set the host sends and reads on the wire
	// (translator); nil is UTF-8.
	Charset *charset.Set
	// OnCharset, if set, is told the character set at the start and at
	// each change (the admin UI's terminal follows it).
	OnCharset func(*charset.Set)
}

var lastID atomic.Uint64

// Session is one client's terminal session.
type Session struct {
	id      uint64
	p       Params
	started time.Time
	ld      *ldisc.Discipline
	log     *slog.Logger
	events  chan Event
	mirror  *mirror
	tr      *translator
	stream  *termio.Stream

	mu      sync.Mutex
	user    string
	term    string
	termDef bool   // term is a default, not the client's
	forced  bool   // term stays, whatever the client asks
	asked   string // the TERM the client asked for, if any
	size    Size
	speed   Speed
	env     map[string]string
	facts   map[string]string
	dropped int
	channel termio.Channel // a block terminal's records

	closeOnce sync.Once
	done      chan struct{}
	reason    string
}

// DefaultSize is used until the client tells its size.
var DefaultSize = Size{Cols: 80, Rows: 24}

// New creates a session.
func New(p Params) *Session {
	if p.Log == nil {
		p.Log = slog.New(slog.DiscardHandler)
	}
	if p.Files == nil {
		p.Files = vfs.New(0)
	}
	if p.Output == nil {
		p.Output = io.Discard
	}
	if p.Size.Cols <= 0 || p.Size.Rows <= 0 {
		p.Size = DefaultSize
	}
	modes := ldisc.Sane()
	if p.Modes != nil {
		modes = *p.Modes
	}
	s := &Session{
		id:      lastID.Add(1),
		p:       p,
		started: time.Now(),
		events:  make(chan Event, 64),
		term:    p.Term,
		termDef: p.TermDefault && !p.TermForced,
		forced:  p.TermForced,
		asked:   p.TermRequested,
		size:    p.Size,
		env:     map[string]string{},
		facts:   map[string]string{},
		done:    make(chan struct{}),
	}
	s.log = p.Log.With("session", s.id, "proto", p.Protocol)
	if p.Remote != nil {
		s.log = s.log.With("remote", p.Remote.String())
	}
	s.tr = &translator{out: p.Output}
	s.mirror = &mirror{out: s.tr}
	s.ld = ldisc.New(s.mirror, modes, func(sig ldisc.Signal) {
		s.post(Event{Kind: EventSignal, Name: string(sig)})
	})
	s.stream = &termio.Stream{LD: s.ld, Out: s.mirror}
	s.SetCharset(p.Charset)
	return s
}

func (s *Session) ID() uint64                  { return s.id }
func (s *Session) Protocol() string            { return s.p.Protocol }
func (s *Session) Listener() string            { return s.p.Listener }
func (s *Session) ListenerID() int64           { return s.p.ListenerID }
func (s *Session) Remote() net.Addr            { return s.p.Remote }
func (s *Session) Local() net.Addr             { return s.p.Local }
func (s *Session) Started() time.Time          { return s.started }
func (s *Session) Log() *slog.Logger           { return s.log }
func (s *Session) Files() *vfs.FS              { return s.p.Files }
func (s *Session) LD() *ldisc.Discipline       { return s.ld }
func (s *Session) Events() <-chan Event        { return s.events }
func (s *Session) Done() <-chan struct{}       { return s.done }
func (s *Session) Read(p []byte) (int, error)  { return s.ld.Read(p) }
func (s *Session) Write(p []byte) (int, error) { return s.ld.Write(p) }

// Input feeds bytes received from the client, in the session's
// character set.
func (s *Session) Input(p []byte) { s.ld.Input(s.tr.decode(p)) }

// CloseInput says the client will send nothing more; output continues.
func (s *Session) CloseInput() { s.ld.CloseInput() }

// InputClosed reports whether the client said it will send nothing more.
func (s *Session) InputClosed() bool { return s.ld.InputClosed() }

// post delivers an event without ever blocking the protocol: when the
// backend does not keep up, events are counted and dropped.
func (s *Session) post(e Event) {
	select {
	case s.events <- e:
	default:
		s.mu.Lock()
		s.dropped++
		s.mu.Unlock()
	}
}

// SetChannel gives the session the record channel of a block terminal
// (a 3270, a 5250): its wire carries records, not a byte stream, and
// its device is the form terminal form.Open binds to the channel.
func (s *Session) SetChannel(c termio.Channel) {
	s.mu.Lock()
	s.channel = c
	s.mu.Unlock()
}

// Channel is the session's record channel; nil for a stream session.
func (s *Session) Channel() termio.Channel {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.channel
}

// SetUser records who logged in.
func (s *Session) SetUser(u string) {
	s.mu.Lock()
	s.user = u
	s.mu.Unlock()
	s.log.Info("User signed in", "user", u)
	if s.p.OnUser != nil {
		s.p.OnUser(u)
	}
}

func (s *Session) User() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.user
}

// SetTerm records the terminal type the client announced.
// RequestedTerm is the TERM the client asked for; "" when it sent none.
func (s *Session) RequestedTerm() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.asked
}

// SetDefaultTerm sets the TERM only while it is a default: the client's
// own, once sent, is kept. It reports whether it set it.
func (s *Session) SetDefaultTerm(t string) bool {
	s.mu.Lock()
	def := s.termDef
	s.mu.Unlock()
	if !def || t == "" {
		return false
	}
	s.SetTerm(t)
	return true
}

func (s *Session) SetTerm(t string) {
	s.mu.Lock()
	if s.forced {
		asked := s.asked != t
		s.asked = t
		s.mu.Unlock()
		if asked {
			s.log.Info("Ignored the client's terminal type: the server forces its own", "asked", t, "term", s.Term())
		}
		return
	}
	s.asked = t
	changed := s.term != t
	s.term = t
	s.termDef = false
	s.mu.Unlock()
	if changed {
		s.log.Info("Set the terminal type", "term", t)
		s.post(Event{Kind: EventTerm, Term: t})
	}
}

func (s *Session) Term() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.term
}

// SetSize records a window size. Sizes the client cannot mean (zero or
// absurd) are logged and ignored.
func (s *Session) SetSize(z Size) {
	if z.Cols <= 0 || z.Rows <= 0 || z.Cols > 4096 || z.Rows > 4096 {
		s.log.Warn("Ignored an out-of-range window size", "cols", z.Cols, "rows", z.Rows)
		return
	}
	s.mu.Lock()
	changed := s.size != z
	s.size = z
	s.mu.Unlock()
	if changed {
		s.log.Debug("Client resized its window", "cols", z.Cols, "rows", z.Rows, "xpixels", z.XPixels, "ypixels", z.YPixels)
		s.post(Event{Kind: EventResize, Size: z})
	}
}

func (s *Session) Size() Size {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.size
}

// SetSpeed records the line speed.
func (s *Session) SetSpeed(sp Speed) {
	s.mu.Lock()
	s.speed = sp
	s.mu.Unlock()
	s.log.Debug("Received the terminal speed", "tx", sp.Tx, "rx", sp.Rx)
	s.post(Event{Kind: EventSpeed, Speed: sp})
}

func (s *Session) Speed() Speed {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.speed
}

// SetEnv records an environment variable the client sent.
func (s *Session) SetEnv(name, value string) {
	s.mu.Lock()
	s.env[name] = value
	s.mu.Unlock()
	s.log.Debug("Received environment variables", "name", name, "value", value)
	s.post(Event{Kind: EventEnv, Name: name, Value: value})
}

// Env returns a copy of the environment.
func (s *Session) Env() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.env)
}

// Break reports a BREAK from the client. It also ends a record read in
// progress on the stream (ReadRecord without a driver).
func (s *Session) Break() {
	s.log.Info("Received a break")
	s.post(Event{Kind: EventBreak})
	s.stream.Break()
}

// ReadRecord reads one record (docs/ARCHITECTURE.md, "The stream
// device"): with the protocol's driver when it has one, else on the line
// discipline. One reader at a time, and not while another goroutine
// reads the session as a stream.
func (s *Session) ReadRecord(ctx context.Context, o termio.ReadOpts) (termio.Record, error) {
	if s.p.Driver != nil {
		rec, err := s.p.Driver.ReadRecord(ctx, o)
		if !o.Binary {
			rec.Data = s.tr.decode(rec.Data)
		}
		return rec, err
	}
	return s.stream.ReadRecord(ctx, o)
}

// WriteRecord displays one record with MPE carriage control.
func (s *Session) WriteRecord(data []byte, cc termio.CarriageControl) error {
	if s.p.Driver != nil {
		wire := data
		if cs := s.Charset(); !cs.UTF8() && !s.tr.wireOut.Load() {
			var n int
			wire, n = cs.Encode(nil, data)
			s.tr.missing.Add(int64(n))
		}
		if err := s.p.Driver.WriteRecord(wire, cc); err != nil {
			return err
		}
		s.mirror.observe(cc.Frame(data))
		return nil
	}
	return s.stream.WriteRecord(data, cc)
}

// RecordDriver reports whether the protocol reads records itself.
func (s *Session) RecordDriver() bool { return s.p.Driver != nil }

// Signal reports a signal the protocol carried (SSH "signal", telnet IP).
func (s *Session) Signal(name string) {
	s.log.Info("Received a signal", "signal", name)
	s.post(Event{Kind: EventSignal, Name: name})
}

// SetFact records something the protocol negotiated, for display
// ("telnet.naws" = "yes", "ssh.kex" = "curve25519-sha256").
func (s *Session) SetFact(key, value string) {
	s.mu.Lock()
	s.facts[key] = value
	s.mu.Unlock()
}

// Fact returns one negotiated item, "" when absent.
func (s *Session) Fact(key string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.facts[key]
}

// Fact is one negotiated item.
type Fact struct{ Key, Value string }

// Facts returns the negotiated items sorted by key.
func (s *Session) Facts() []Fact {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Fact, 0, len(s.facts))
	for k, v := range s.facts {
		out = append(out, Fact{k, v})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// DroppedEvents counts events the backend did not consume in time.
func (s *Session) DroppedEvents() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dropped
}

// Close ends the session: readers get io.EOF, writers an error.
func (s *Session) Close(reason string) {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.reason = reason
		s.mu.Unlock()
		s.ld.Close()
		s.mirror.close()
		close(s.done)
		s.log.Info("Session closed", "reason", reason, "duration", time.Since(s.started).Round(time.Millisecond))
	})
}

// ErrLineTooLong is returned by ReadLine for a line over ldisc.MaxLine.
var ErrLineTooLong = errors.New("session: line too long")

// ReadLine reads one line in canonical mode, without its terminator.
// It returns io.EOF on the EOF character or when the session ends, and
// ldisc.ErrInterrupted after a signal character.
func (s *Session) ReadLine() (string, error) {
	var line []byte
	buf := make([]byte, 512)
	for {
		n, err := s.Read(buf)
		line = append(line, buf[:n]...)
		if err != nil {
			if err == io.EOF && len(line) > 0 {
				return string(line), nil
			}
			return "", err
		}
		if n > 0 && (line[len(line)-1] == '\n' || line[len(line)-1] == '\r') {
			return string(line[:len(line)-1]), nil
		}
		if len(line) > ldisc.MaxLine+1 {
			return "", ErrLineTooLong
		}
	}
}
