package term

import (
	"bytes"
	"strings"
	"testing"

	"github.com/nebuloss/pipelette/internal/term/screen"
)

// The terminal types TTerm for Linux emulates without a terminfo entry:
// the TERM names TTerm announces resolve to them, cursor addressing
// follows each terminal's encoding, attributes that take a cell cost one
// cookie, and the keys decode from the bytes TTerm's tables send.

func TestTTermOwnNames(t *testing.T) {
	exact := map[string]string{
		"UNISYS-T27":            "t27",
		"UNISYS-TD830":          "t27",
		"VIP7800":               "vip7800",
		"97801":                 "97801",
		"v103":                  "v103",
		"STRATUS-V103":          "v103",
		"vt220":                 "vt220", // TTerm's V105 announces itself as a VT220
		"v105":                  "v105",
		"STRATUS-V105":          "v105",
		"MCDONNELL-DOUGLAS-P12": "mcdp12",
		"freedom100":            "freedom100",
		"FREEDOM-100":           "freedom100",
		"ICL-7561":              "icl7561",
		"wang2110":              "wang2110",
		"WANG-2110A":            "wang2110",
		"WANG-2110":             "wang2110",
	}
	for alias, name := range exact {
		if p, ok := Lookup(alias); p == nil || !ok || p.Info().Name != name {
			t.Errorf("%s: %v exact=%v, want %s", alias, p, ok, name)
		}
	}
	// Other T27 personalities fall back to the T27.
	if p, ok := Lookup("UNISYS-TD830-ASCII"); p == nil || ok || p.Info().Name != "t27" {
		t.Errorf("UNISYS-TD830-ASCII: %v exact=%v", p, ok)
	}
}

// Move(4, 9) is row 4, column 9 counted from 0.
func TestTTermCursorAddress(t *testing.T) {
	cases := []struct {
		term     string
		row, col int
		want     string
	}{
		{"t27", 4, 9, "\x1b\")$"},     // ESC " column row, +0x20, column first
		{"vip7800", 4, 9, "\x1bf)$"},  // ESC f column row, +0x20, column first
		{"97801", 4, 9, "\x1b[5;10H"}, // CUP, 1-based
		{"v103", 4, 9, "\x1b=$)"},     // ESC = row column, +0x20, row first
		{"v103", 4, 100, "\x1b=$~4"},  // column 80 and up: ~ then column - 0x30
		{"v103", 23, 79, "\x1b=7o"},
		{"v105", 4, 9, "\x1b[5;10H"},
		{"mcdp12", 4, 9, "\x1b[5;10H"},
		{"freedom100", 4, 9, "\x1b=$)"}, // ESC = row column, +0x20, row first
		{"icl7561", 4, 9, "\x0b$\t)"},   // VT row, HT column, +0x20
		{"icl7561", 24, 79, "\x0b8\to"}, // the 25th line
		{"wang2110", 4, 9, "\x1b[5;10H"},
		{"t27", 0, 0, "\x1b\"  "},
	}
	for _, c := range cases {
		got, err := draw(t, c.term, func(w screen.Writer) error { return w.Move(c.row, c.col) })
		got = strings.TrimSuffix(got, "\x03") // XEOM
		if err != nil || got != c.want {
			t.Errorf("%s Move(%d,%d): got %q, %v; want %q", c.term, c.row, c.col, got, err, c.want)
		}
	}
}

func TestTTermAttributes(t *testing.T) {
	type step func(w screen.Writer) error
	set := func(a screen.Attr) step { return func(w screen.Writer) error { return w.SetAttr(a) } }
	reset := func(w screen.Writer) error { return w.ResetAttr() }
	text := func(s string) step { return func(w screen.Writer) error { return w.Text(s) } }
	cases := []struct {
		name, term string
		steps      []step
		want       string
	}{
		// A cookie terminal: one cell per change, no reset first, and no
		// reset cookie when nothing is set.
		{"t27 reverse", "t27", []step{reset, set(screen.Attr{Reverse: true}), text("x"), reset, reset}, "\x0ex\x17"},
		{"t27 one of two", "t27", []step{set(screen.Attr{Bold: true, Underline: true})}, "\x18"},
		{"mcdp12 reverse+underline", "mcdp12", []step{set(screen.Attr{Reverse: true, Underline: true}), reset}, "\x03F\x03@"},
		{"mcdp12 blink", "mcdp12", []step{set(screen.Attr{Blink: true})}, "\x03P"},
		{"v103 reverse+underline", "v103", []step{set(screen.Attr{Reverse: true, Underline: true})}, "\x1bG<\x1b("},
		{"v103 dim", "v103", []step{set(screen.Attr{Dim: true}), reset}, "\x1bG0\x1b)\x1bG0\x1b("},
		{"icl7561 underline", "icl7561", []step{set(screen.Attr{Underline: true}), reset}, "\x17\x14"},
		{"icl7561 dim+underline", "icl7561", []step{set(screen.Attr{Dim: true, Underline: true})}, "\x12"},
		{"cookie gone with clear", "t27", []step{set(screen.Attr{Reverse: true}), func(w screen.Writer) error { return w.Clear() }, reset}, "\x0e\x0c"},
		// No cookie: one attribute is sgr0 then its capability, several
		// are one sgr (TeleVideo-style codes replace each other).
		{"freedom100 reverse", "freedom100", []step{set(screen.Attr{Reverse: true})}, "\x1bG0\x1bG4"},
		{"freedom100 reverse+underline", "freedom100", []step{set(screen.Attr{Reverse: true, Underline: true})}, "\x1bG6"},
		{"vip7800 reverse", "vip7800", []step{set(screen.Attr{Reverse: true})}, "\x1bsR\x1bsU\x1bsI"},
		{"vip7800 underline+blink", "vip7800", []step{set(screen.Attr{Underline: true, Blink: true})}, "\x1bsR\x1bsU\x1bsB\x1bs_"},
		{"97801 bold+underline", "97801", []step{set(screen.Attr{Bold: true, Underline: true})}, "\x1b[0;1;4m"},
		{"wang2110 dim", "wang2110", []step{set(screen.Attr{Dim: true})}, "\x1b[m\x1b[2m"},
	}
	for _, c := range cases {
		got, err := draw(t, c.term, func(w screen.Writer) error {
			for _, s := range c.steps {
				if err := s(w); err != nil {
					return err
				}
			}
			return nil
		})
		got = strings.TrimSuffix(got, "\x03") // XEOM, tested below
		if err != nil || got != c.want {
			t.Errorf("%s: got %q, %v; want %q", c.name, got, err, c.want)
		}
	}
	// What a terminal lacks is reported, and costs no cookie.
	got, err := draw(t, "t27", func(w screen.Writer) error { return w.SetAttr(screen.Attr{Italic: true}) })
	if got != "" || err == nil || !strings.Contains(err.Error(), "sitm") {
		t.Errorf("italic on t27: %q %v", got, err)
	}
}

// Block-mode terminals get XEOM (ETX) after each block, once.
func TestEndOfMessage(t *testing.T) {
	for _, name := range []string{"icl7561", "t27"} {
		var b bytes.Buffer
		w := mustLookup(t, name).NewWriter(&b, 80, 24)
		if err := w.Text("hello"); err != nil {
			t.Fatal(err)
		}
		if err := w.Flush(); err != nil {
			t.Fatal(err)
		}
		if err := w.Flush(); err != nil {
			t.Fatal(err)
		}
		if b.String() != "hello\x03" {
			t.Errorf("%s: %q", name, b.String())
		}
	}
	got, _ := draw(t, "vt100", func(w screen.Writer) error { return w.Text("hello") })
	if got != "hello" {
		t.Errorf("vt100: %q", got)
	}
}

func TestTTermKeys(t *testing.T) {
	cases := map[string][]struct{ seq, name string }{
		"vip7800": {{"\x1b0", "F1"}, {"\x1b6", "F3"}, {"\x1b\\", "F11"}, {"\x1b_", "Shift-F12"}, {"\x1bA", "Up"},
			{"\x1bD", "Left"}, {"\x1bH", "Home"}, {"\x1b[Z", "BackTab"}, {"\x1b[P", "Delete"}, {"\x1b`", "Clear"}},
		"97801": {{"\x1b@", "F1"}, {"\x1bF", "F6"}, {"\x1bL", "F12"}, {"\x1b ", "Shift-F1"}, {"\x1b%", "Shift-F6"},
			{"\x1b+", "Shift-F12"}, {"\x1b[A", "Up"}, {"\x1b[H", "Home"}, {"\x1b>", "Help"}, {"\x1b[@", "Insert"}},
		"v103": {{"\x01 \r", "F1"}, {"\x01K\r", "F12"}, {"\x01`\r", "Shift-F1"}, {"\x10", "Up"}, {"\x0e", "Down"},
			{"\x02", "Left"}, {"\x06", "Right"}, {"\x1e", "Home"}, {"\x7f", "Delete"}, {"\x1bI", "BackTab"}, {"\x1bp", "Shift-Up"}},
		"v105": {{"\x1bOP", "F1"}, {"\x1b[M", "F5"}, {"\x1b[24~", "F12"}, {"\x1b[112~", "Shift-F1"}, {"\x1b[124~", "Shift-F12"},
			{"\x1b[A", "Up"}, {"\x1bp", "Shift-Up"}, {"\x1bb", "Shift-Left"}, {"\x1b[1~", "End"}, {"\x1bA", "unknown \\EA"}},
		"mcdp12": {{"\x0201\r", "F1"}, {"\x0212\r", "F12"}, {"\x0221\r", "Shift-F1"}, {"\x1a", "Up"}, {"\x0a", "Down"},
			{"\x06", "Right"}, {"\x15", "Left"}, {"\x01", "Home"}, {"\x19", "BackTab"}},
		"freedom100": {{"\x01@\r", "F1"}, {"\x01K\r", "F12"}, {"\x01`\r", "Shift-F1"}, {"\x0b", "Up"}, {"\x16", "Down"},
			{"\x0c", "Right"}, {"\x18", "Left"}, {"\x1e", "Home"}, {"\x1bJ", "PageUp"}},
		"wang2110": {{"\x1bOP", "F1"}, {"\x1b[16~", "F5"}, {"\x1b[24~", "F12"}, {"\x1b[31~", "Shift-F1"}, {"\x1b[1~", "Shift-F9"},
			{"\x1b[37~", "Cancel"}, {"\x1b[28~", "Help"}, {"\x1b[K", "ClearToEOL"}, {"\x1b[3~", "Delete"}},
		"t27":     {{"\r", "Return"}},
		"icl7561": {{"\r", "Return"}},
	}
	for name, keys := range cases {
		for _, k := range keys {
			d := mustLookup(t, name).NewDecoder()
			got := d.Feed([]byte(k.seq))
			if d.Pending() {
				got = append(got, d.Flush()...)
			}
			if len(got) != 1 || got[0].Name() != k.name {
				var names []string
				for _, g := range got {
					names = append(names, g.Name())
				}
				t.Errorf("%s %q: %v, want %s", name, k.seq, names, k.name)
			}
		}
	}
}

// Keys that start with a control character other than ESC (SOH @ CR on
// TeleVideo-style terminals) wait for their end like ESC sequences do.
func TestControlPrefixKeys(t *testing.T) {
	d := mustLookup(t, "freedom100").NewDecoder()
	if k := d.Feed([]byte("\x01")); len(k) != 0 || !d.Pending() {
		t.Fatalf("SOH not kept: %v", k)
	}
	if k := d.Feed([]byte("@\r")); len(k) != 1 || k[0].Name() != "F1" {
		t.Errorf("split F1: %v", k)
	}
	// A lone Ctrl-A comes out on Flush, and Ctrl-A then a letter is two keys.
	d.Feed([]byte("\x01"))
	if k := d.Flush(); len(k) != 1 || k[0].Name() != "Ctrl-A" {
		t.Errorf("flush: %v", k)
	}
	if k := d.Feed([]byte("\x01Z")); len(k) != 2 || k[0].Name() != "Ctrl-A" || k[1].Name() != "Z" {
		t.Errorf("Ctrl-A Z: %v", k)
	}
	// The ncurses TeleVideo entries benefit too.
	if k := mustLookup(t, "tvi955").NewDecoder().Feed([]byte("\x01@\r")); len(k) != 1 || k[0].Name() != "F1" {
		t.Errorf("tvi955 F1: %v", k)
	}
}

func TestTTermIdentity(t *testing.T) {
	cases := map[string]string{
		"wang2110":   "\x1b[?77;2;1c",
		"mcdp12":     "\x1b[<10;12;6;6;30c",
		"v103":       "V103 1.06    3\r",
		"freedom100": "FRONE,02.3,04.3,2\r",
	}
	for name, reply := range cases {
		id := mustLookup(t, name).Identity()
		if id.Reply == nil || !id.Reply.MatchString(reply) {
			t.Errorf("%s does not recognise %q", name, reply)
		}
	}
	if got := strings.Join(Identify("\x1b[?77;2;1c"), ","); got != "wang2110" {
		t.Errorf("Wang DA1 identifies %s", got)
	}
}

func TestPartialNote(t *testing.T) {
	for _, name := range []string{"icl7561", "wang2110"} {
		if s := mustLookup(t, name).Info().Summary; !strings.Contains(s, "(partial: ") {
			t.Errorf("%s: %s", name, s)
		}
	}
}
