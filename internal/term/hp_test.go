package term

import (
	"strings"
	"testing"

	"github.com/nebuloss/pipelette/internal/term/screen"
)

// hp2392 against the HP 2392A Reference Manual (02390-90001).
func TestHP2392Capabilities(t *testing.T) {
	p := mustLookup(t, "hp2392")
	for _, alias := range []string{"hp2392a", "hp70092", "HP70092A"} {
		if q, exact := Lookup(alias); q == nil || !exact || q.Info().Name != "hp2392" {
			t.Errorf("%s: %v", alias, q)
		}
	}
	call := func(name string, params ...any) string {
		t.Helper()
		s, ok := p.Capability(name)
		if !ok {
			t.Fatalf("no %s", name)
		}
		out, err := Tparm(s, nil, params...)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return out
	}
	// sgr parameters: standout, underline, reverse, blink, dim, bold,
	// invisible, protect, altcharset. Table 4-1 (4-21) and 4-21's
	// security forms.
	sgr := func(so, ul, rev, blink, dim, invis, acs int) string {
		return call("sgr", so, ul, rev, blink, dim, 0, invis, 0, acs)
	}
	for got, want := range map[string]string{
		sgr(0, 0, 0, 0, 0, 0, 0):                 "\x1b&d@\x0f",
		sgr(0, 0, 1, 1, 0, 0, 0):                 "\x1b&dC\x0f", // example 1: inverse and blinking
		sgr(1, 0, 0, 0, 0, 0, 0):                 "\x1b&dB\x0f",
		sgr(0, 1, 1, 1, 1, 0, 0):                 "\x1b&dO\x0f",
		sgr(0, 1, 0, 0, 1, 0, 1):                 "\x1b&dL\x0e",
		sgr(0, 0, 0, 0, 0, 1, 0):                 "\x1b&dS\x0f",
		sgr(0, 0, 1, 0, 0, 1, 0):                 "\x1b&dsB\x0f",
		call("cup", 6, 19):                       "\x1b&a6y19C", // 4-9 example
		call("cuu", 3):                           "\x1b&a-3Y",
		call("cud", 3):                           "\x1b&a+3Y",
		call("cub", 15):                          "\x1b&a-15C",
		call("cuf", 15):                          "\x1b&a+15C",
		call("pln", 1, "LOG-ON"):                 "\x1b&f2a1k6d2LLOG-ON\x1bp",
		call("pln", 8, ""):                       "\x1b&f2a8k0d2L\x1bw",
		call("pfkey", 5, "HELLO USER.ACCOUNT\r"): "\x1b&f0a5k0d19LHELLO USER.ACCOUNT\r",
		call("smln"):                             "\x1b&jB",
		call("rmln"):                             "\x1b&j@",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	for f, want := range map[screen.Feature]bool{
		screen.FeatureBlink: true, screen.FeatureDim: true, screen.FeatureReverse: true,
		screen.FeatureUnderline: true, screen.FeatureLineDrawing: true, screen.FeatureLabels: true,
		screen.FeatureBold: false, screen.FeatureScrollRgn: false,
	} {
		if p.Has(f) != want {
			t.Errorf("%s: %v", f, !want)
		}
	}
}

// Keys of appendix A: Next/Prev and the rolls are no longer taken for
// f6/f7 or swapped.
func TestHP2392Keys(t *testing.T) {
	d := mustLookup(t, "hp2392").NewDecoder()
	in := "\x1bU\x1bV\x1bS\x1bT\x1bp\r\x1bu\r\x1bw\r\x1bh\x1bF\x1bi\x1bQ\x1bP"
	var names []string
	for _, k := range d.Feed([]byte(in)) {
		names = append(names, k.Name())
	}
	want := "PageDown,PageUp,Shift-Up,Shift-Down,F1,F6,F8,Home,HomeDown,BackTab,Insert,Delete"
	if got := strings.Join(names, ","); got != want {
		t.Errorf("keys:\n got %s\nwant %s", got, want)
	}
}

// The terminal ID exchange of 7-2: ESC * s ^, DC1 for the default
// handshake, and the 5-character reply.
func TestHP2392Identity(t *testing.T) {
	id := mustLookup(t, "hp2392").Identity()
	if id.Query != "\x1b*s^\x11" {
		t.Errorf("query %q", id.Query)
	}
	for _, r := range []string{"2392A\r", "70092\r\n", "70094"} {
		if !id.Reply.MatchString(r) {
			t.Errorf("reply %q not recognised", r)
		}
	}
	if got := Identify("2392A\r"); strings.Join(got, ",") != "hp2392" {
		t.Errorf("Identify: %v", got)
	}
	if id.Reply.MatchString("\x1b[?1;2c") {
		t.Error("claims a VT100 reply")
	}
}

// The line-drawing set ends at the end of the line and at each
// enhancement on the 2392A (4-24): the writer selects it again.
func TestLineDrawingPerLine(t *testing.T) {
	got, err := draw(t, "hp2392", func(w screen.Writer) error {
		for _, err := range []error{
			w.SetCharset(screen.LineDrawing), w.Text("lqk"), w.Move(1, 0), w.Text("x"),
			w.SetAttr(screen.Attr{Reverse: true}), w.Text("x"), w.SetCharset(screen.ASCII),
		} {
			if err != nil {
				return err
			}
		}
		return nil
	})
	want := "\x0er,t\x1b&a1y0C\x0e.\x1b&d@\x0f\x0e\x1b&dB\x0e.\x0f"
	if err != nil || got != want {
		t.Errorf("got %q, %v\nwant %q", got, err, want)
	}
	// Other terminals keep the set across lines.
	got, _ = draw(t, "vt100", func(w screen.Writer) error {
		_ = w.SetCharset(screen.LineDrawing)
		return w.Move(1, 0)
	})
	if strings.Count(got, "\x0e") != 1 {
		t.Errorf("vt100 reshifted: %q", got)
	}
}
