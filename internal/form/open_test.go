package form

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/termio"
)

// dev is a device that records how it was opened.
type dev struct {
	family string
	b      Binding
	reads  []error
	closed int
}

func (d *dev) Caps() Caps         { return Caps{Family: d.family} }
func (d *dev) Show(*Screen) error { return nil }
func (d *dev) Facts() []Fact      { return []Fact{{Var: "D", Value: d.family}} }
func (d *dev) Close()             { d.closed++ }
func (d *dev) Read(context.Context) (Reply, error) {
	if len(d.reads) == 0 {
		return Reply{Key: Enter}, nil
	}
	err := d.reads[0]
	d.reads = d.reads[1:]
	return Reply{}, err
}

var (
	fakesOnce sync.Once
	opened    = map[string][]*dev{}
	openedMu  sync.Mutex
	// hpReads are what the next HP device's reads return.
	hpReads []error
)

func fakes() {
	fakesOnce.Do(func() {
		for _, f := range []string{Device3270, Device5250, DeviceHP, DeviceChar} {
			RegisterDevice(f, func(_ context.Context, b Binding) (Terminal, error) {
				openedMu.Lock()
				defer openedMu.Unlock()
				d := &dev{family: f, b: b}
				if f == DeviceHP {
					d.reads, hpReads = hpReads, nil
				}
				opened[f] = append(opened[f], d)
				return d, nil
			})
		}
	})
}

type channel struct{ w termio.Wire }

func (channel) ReadRecord(ctx context.Context) ([]byte, error) { <-ctx.Done(); return nil, ctx.Err() }
func (channel) WriteRecord([]byte) error                       { return nil }
func (c channel) Wire() termio.Wire                            { return c.w }

func family(t *testing.T, tm Terminal) string {
	t.Helper()
	return tm.Caps().Family
}

// A record channel binds the device of the agreed type's family; a
// stream binds the HP block device for an hp terminal type, else
// character mode, with the profile's match.
func TestOpenChooses(t *testing.T) {
	fakes()
	for _, c := range []struct {
		term, wire, want, match string
		ch                      bool
	}{
		{term: "IBM-3278-2", ch: true, want: Device3270},
		{term: "xterm", wire: "IBM-3279-2-E", ch: true, want: Device3270},
		{term: "IBM-3477-FC", ch: true, want: Device5250},
		{term: "hp2392", want: DeviceHP, match: "exact"},
		{term: "vt100", want: DeviceChar, match: "exact"},
		{term: "vt100-nosuch", want: DeviceChar, match: "fallback"},
		{term: "nosuch", want: DeviceChar, match: "unknown"},
	} {
		s := session.New(session.Params{Term: c.term, TermRequested: c.term})
		if c.ch {
			s.SetChannel(channel{termio.Wire{Type: c.wire}})
		}
		tm, err := Open(context.Background(), s, Options{})
		if err != nil {
			t.Errorf("%s: %v", c.term, err)
			continue
		}
		if got := family(t, tm); got != c.want {
			t.Errorf("%s: %s, want %s", c.term, got, c.want)
		}
		if again, _ := Open(context.Background(), s, Options{}); again != tm {
			t.Errorf("%s: a second Open opened another terminal", c.term)
		}
		if !c.ch {
			if m := s.Fact("forms.profile"); m == "" {
				t.Errorf("%s: no forms.profile fact", c.term)
			}
			openedMu.Lock()
			d := opened[c.want][len(opened[c.want])-1]
			openedMu.Unlock()
			if d.b.Match != c.match {
				t.Errorf("%s: match %q, want %q", c.term, d.b.Match, c.match)
			}
		}
		Close(s)
		s.Close("test")
	}
}

// A stream terminal type on a record channel is no block display.
func TestOpenRefuses(t *testing.T) {
	fakes()
	s := session.New(session.Params{Term: "vt100", TermRequested: "vt100"})
	s.SetChannel(channel{})
	if _, err := Open(context.Background(), s, Options{}); err == nil {
		t.Error("vt100 bound on a record channel")
	}
}

// An HP terminal that refuses block reads goes on in character mode:
// ErrChanged once, the HP device closed, the fallback in the facts.
func TestOpenFallback(t *testing.T) {
	fakes()
	hpReads = []error{termio.ErrBlockRefused}
	s := session.New(session.Params{Term: "hp2392", TermRequested: "hp2392"})
	defer s.Close("test")
	tm, err := Open(context.Background(), s, Options{})
	if err != nil {
		t.Fatal(err)
	}
	openedMu.Lock()
	hp := opened[DeviceHP][len(opened[DeviceHP])-1]
	openedMu.Unlock()
	if _, err := tm.Read(context.Background()); err != ErrChanged {
		t.Fatalf("read: %v", err)
	}
	if family(t, tm) != DeviceChar || hp.closed != 1 || s.Fact("forms.blockmode") != "refused" || s.Fact("forms.terminal") != "charmode" {
		t.Errorf("after the refusal: %s, closed %d, facts %v", family(t, tm), hp.closed, s.Facts())
	}
	facts := tm.Facts()
	if last := facts[len(facts)-1]; last.Var != "FALLBACK" || last.Value == "" {
		t.Errorf("facts %+v", facts)
	}
	if r, err := tm.Read(context.Background()); err != nil || r.Key != Enter {
		t.Errorf("read in character mode: %+v %v", r, err)
	}
	Close(s)
}

// Every message of res/text is used, and every one used exists.
func TestCatalog(t *testing.T) {
	var srcs []string
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		srcs = append(srcs, string(b))
	}
	missing, unused := cat.Check(srcs)
	if len(missing)+len(unused) > 0 {
		t.Errorf("missing %v, unused %v", missing, unused)
	}
}
