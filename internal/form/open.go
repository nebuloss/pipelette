package form

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/nebuloss/pipelette/internal/catalog"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/term"
	"github.com/nebuloss/pipelette/internal/termio"
)

// Binding a session to its form terminal (docs/ARCHITECTURE.md,
// "Terminal types and device binding"): the protocol gives the channels
// (a stream always, a record channel when the wire has one), the
// terminal type's entry in term.Profiles gives the class and family, and
// Open puts them together. No other code chooses a form terminal.

//go:embed res/text
var textFS embed.FS

var cat = catalog.MustLoad(textFS, "res/text/*.txt")

// The device families Open binds to; each device package registers its
// own (RegisterDevice), so that this package imports none of them.
const (
	// Device3270 and Device5250 are the IBM block displays, on a record
	// channel (form/ibm3270, form/ibm5250).
	Device3270 = string(plugin.Block3270)
	Device5250 = string(plugin.Block5250)
	// DeviceHP is an HP terminal in format mode and block mode, on a
	// stream (form/hpblock).
	DeviceHP = string(plugin.BlockHP)
	// DeviceChar is character-mode forms on any stream (form/charmode).
	DeviceChar = "char"
)

// Options are what the application chooses for the terminal it opens.
type Options struct {
	// FallbackTerm is the stream terminal type taken when the session's
	// TERM is not one (default vt100).
	FallbackTerm string
	// EscTimeout is how long a lone ESC waits for the rest of a
	// sequence, in character mode.
	EscTimeout time.Duration
}

// Binding is what a device is opened with.
type Binding struct {
	S *session.Session
	// Profile is the terminal type's entry: a block one on a record
	// channel, a stream one otherwise.
	Profile term.Profile
	// Match says how a stream entry was found: "exact", "fallback" (a
	// shorter name) or "unknown" (Options.FallbackTerm).
	Match string
	// Channel is the session's record channel; nil on a stream.
	Channel termio.Channel
	// Wire is what the channel says of the wire (Channel.Wire).
	Wire    termio.Wire
	Options Options
}

// Opener opens a device on a session.
type Opener func(ctx context.Context, b Binding) (Terminal, error)

var (
	devMu   sync.RWMutex
	devices = map[string]Opener{}
)

// RegisterDevice makes a device available to Open, for its family:
// Device3270, Device5250, DeviceHP, DeviceChar. The device's package
// calls it from init.
func RegisterDevice(family string, o Opener) {
	devMu.Lock()
	defer devMu.Unlock()
	if _, dup := devices[family]; dup {
		panic("form: device " + family + " registered twice")
	}
	devices[family] = o
}

// Devices lists the families registered.
func Devices() []string {
	devMu.RLock()
	defer devMu.RUnlock()
	out := make([]string, 0, len(devices))
	for f := range devices {
		out = append(out, f)
	}
	sort.Strings(out)
	return out
}

func device(family string) (Opener, error) {
	devMu.RLock()
	defer devMu.RUnlock()
	o, ok := devices[family]
	if !ok {
		return nil, fmt.Errorf("form: no %s device linked in", family)
	}
	return o, nil
}

// Closer is a terminal that hands the session back when the application
// is done (character mode, a clear screen).
type Closer interface{ Close() }

// Hooker is a terminal that adds to the application without the
// application knowing it (the 3270's IND$FILE): the application takes
// its Hooks.
type Hooker interface{ Hooks() Hooks }

// open are the sessions' terminals, so that a sign-on (plugin.Greeter,
// a block terminal's) and the application after it share one.
var open = struct {
	sync.Mutex
	m map[*session.Session]Terminal
}{m: map[*session.Session]Terminal{}}

// Open returns s's form terminal, binding it on the first call: the
// 3270 or 5250 device for a block terminal on a record channel
// (s.Channel), the HP block-mode device for a stream terminal of block
// family hp (falling back to character mode for good when the terminal
// refuses block reads: Read returns ErrChanged once), else character
// mode. Later calls return the same terminal until Close.
func Open(ctx context.Context, s *session.Session, o Options) (Terminal, error) {
	open.Lock()
	t, ok := open.m[s]
	open.Unlock()
	if ok {
		return t, nil
	}
	// Bound without the lock: a device may wait for its terminal (the
	// 3270 query), and other sessions' Open must not.
	t, err := bind(ctx, s, o)
	if err != nil {
		return nil, err
	}
	open.Lock()
	defer open.Unlock()
	if first, ok := open.m[s]; ok {
		// Opened meanwhile by another goroutine of the session.
		if c, isCloser := t.(Closer); isCloser {
			c.Close()
		}
		return first, nil
	}
	open.m[s] = t
	go func() {
		<-s.Done()
		forget(s, t)
	}()
	return t, nil
}

// Close closes s's form terminal, if it has one: the session is handed
// back; the next Open binds again.
func Close(s *session.Session) {
	open.Lock()
	t, ok := open.m[s]
	delete(open.m, s)
	open.Unlock()
	if c, isCloser := t.(Closer); ok && isCloser {
		c.Close()
	}
}

func forget(s *session.Session, t Terminal) {
	open.Lock()
	defer open.Unlock()
	if open.m[s] == t {
		delete(open.m, s)
	}
}

func bind(ctx context.Context, s *session.Session, o Options) (Terminal, error) {
	if o.FallbackTerm == "" {
		o.FallbackTerm = "vt100"
	}
	if ch := s.Channel(); ch != nil {
		w := ch.Wire()
		typ := w.Type
		if typ == "" {
			typ = s.RequestedTerm()
		}
		p, exact := term.Lookup(typ)
		if p == nil || !exact || p.Device().Block == nil || p.Device().Class != plugin.ClassBlock {
			return nil, fmt.Errorf("form: %q on a record channel is not a block display type", typ)
		}
		open, err := device(string(p.Device().Block.Family))
		if err != nil {
			return nil, err
		}
		return open(ctx, Binding{S: s, Profile: p, Match: "exact", Channel: ch, Wire: w, Options: o})
	}
	p, match := streamProfile(s.Term(), o.FallbackTerm)
	if p == nil {
		return nil, fmt.Errorf("form: no stream terminal type %q", o.FallbackTerm)
	}
	s.SetFact("forms.profile", p.Info().Name)
	b := Binding{S: s, Profile: p, Match: match, Options: o}
	if blk := p.Device().Block; blk != nil && blk.Family == plugin.BlockHP {
		hp, err := device(DeviceHP)
		if err != nil {
			return nil, err
		}
		t, err := hp(ctx, b)
		if err != nil {
			return nil, err
		}
		s.SetFact("forms.terminal", "hpblock")
		return &fallback{b: b, cur: t}, nil
	}
	return charmode(ctx, b)
}

// streamProfile is the stream entry of TERM and how it was found.
func streamProfile(t, fallbackTerm string) (term.Profile, string) {
	p, exact := term.LookupStream(t)
	switch {
	case p == nil:
		p, _ = term.LookupStream(fallbackTerm)
		return p, "unknown"
	case !exact:
		return p, "fallback"
	}
	return p, "exact"
}

func charmode(ctx context.Context, b Binding) (Terminal, error) {
	cm, err := device(DeviceChar)
	if err != nil {
		return nil, err
	}
	t, err := cm(ctx, b)
	if err != nil {
		return nil, err
	}
	b.S.SetFact("forms.terminal", "charmode")
	return t, nil
}

// fallback is an HP block-mode terminal that goes on in character mode
// for the rest of the session when it refuses the first block read: Read
// returns ErrChanged once, and the facts say so.
type fallback struct {
	b        Binding
	cur      Terminal
	fellBack bool
}

func (t *fallback) Caps() Caps            { return t.cur.Caps() }
func (t *fallback) Show(sc *Screen) error { return t.cur.Show(sc) }

// Read implements Terminal; a refused block read switches to character
// mode.
func (t *fallback) Read(ctx context.Context) (Reply, error) {
	r, err := t.cur.Read(ctx)
	if errors.Is(err, termio.ErrBlockRefused) && !t.fellBack {
		t.b.S.Log().Info("The terminal refused block mode: forms go on in character mode", "profile", t.b.Profile.Info().Name)
		if c, ok := t.cur.(Closer); ok {
			c.Close()
		}
		t.fellBack = true
		t.b.S.SetFact("forms.blockmode", "refused")
		cm, cerr := charmode(ctx, t.b)
		if cerr != nil {
			return Reply{}, cerr
		}
		t.cur = cm
		return Reply{}, ErrChanged
	}
	return r, err
}

// Facts implements Terminal: the terminal's, and the fallback.
func (t *fallback) Facts() []Fact {
	f := t.cur.Facts()
	if t.fellBack {
		f = append(f, Fact{Var: "FALLBACK", Label: cat.Msg("fact-fallback"), Value: cat.Msg("fallback")})
	}
	return f
}

// Close implements Closer.
func (t *fallback) Close() {
	if c, ok := t.cur.(Closer); ok {
		c.Close()
	}
}
