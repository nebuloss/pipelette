package term

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/term/screen"
)

func mustLookup(t *testing.T, name string) Profile {
	t.Helper()
	p, _ := Lookup(name)
	if p == nil {
		t.Fatalf("no profile for %q", name)
	}
	return p
}

// The names TTerm lists are found through the ncurses aliases.
func TestTTermAliases(t *testing.T) {
	for alias, name := range map[string]string{"at386": "att6386", "t653x": "tandem653", "addsvp60": "vp60", "wyse60": "wy60", "i3164": "ibm3164"} {
		if p, exact := Lookup(alias); p == nil || !exact || p.Info().Name != name {
			t.Errorf("%s: %v exact=%v, want %s", alias, p, exact, name)
		}
	}
}

func TestEmbeddedProfiles(t *testing.T) {
	want := []string{"97801", "adm11", "ansi", "att6386", "d210", "d211", "freedom100", "hp2392", "ibm3151", "ibm3164",
		"icl7561", "linux", "mcdp12", "pt250", "putty", "putty-256color", "qnx", "scoansi", "t27", "tandem653", "tvi955",
		"v103", "v105", "vip7800", "vp60", "vt100", "vt102", "vt220", "vt52", "wang2110", "wy160", "wy50", "wy60",
		"wyse-vp", "xterm", "xterm-256color"}
	if got := strings.Join(Profiles.Names(), " "); got != strings.Join(want, " ") {
		t.Errorf("profiles: %s", got)
	}
	for _, n := range want {
		p := mustLookup(t, n)
		if p.Info().Name != n {
			t.Errorf("%s resolved to %s", n, p.Info().Name)
		}
	}
}

func TestLookup(t *testing.T) {
	cases := map[string][2]string{
		"VT100":          {"vt100", "exact"},
		"vt100-am":       {"vt100", "exact"},
		"xterm-kitty":    {"xterm", "fallback"},
		"vt220-8bit-foo": {"vt220", "fallback"},
	}
	for in, want := range cases {
		p, exact := Lookup(in)
		if p == nil || p.Info().Name != want[0] || exact != (want[1] == "exact") {
			t.Errorf("Lookup(%q) = %v %v", in, p, exact)
		}
	}
	if p, _ := Lookup("unknown-thing"); p != nil {
		t.Errorf("unknown resolved to %s", p.Info().Name)
	}
}

func TestFeatures(t *testing.T) {
	cases := map[string]map[screen.Feature]bool{
		"vt52":           {screen.FeatureBold: false, screen.FeatureScrollRgn: false, screen.FeatureLineDrawing: true, screen.FeatureLineSize: false},
		"vt100":          {screen.FeatureBold: true, screen.FeatureColor8: false, screen.FeatureLineDrawing: true, screen.FeatureLineSize: true, screen.FeatureScrollRgn: true, screen.FeatureUTF8: false},
		"vt220":          {screen.FeatureInsDel: true, screen.FeatureColor8: false},
		"xterm":          {screen.FeatureColor8: true, screen.FeatureColor256: false, screen.FeatureTrueColor: true, screen.FeatureUTF8: true},
		"xterm-256color": {screen.FeatureColor256: true, screen.FeatureItalic: true},
		"linux":          {screen.FeatureLineSize: false, screen.FeatureColor8: true},
	}
	for name, feats := range cases {
		p := mustLookup(t, name)
		for f, want := range feats {
			if p.Has(f) != want {
				t.Errorf("%s %s: %v", name, f, !want)
			}
		}
	}
}

func draw(t *testing.T, name string, f func(w screen.Writer) error) (string, error) {
	t.Helper()
	var b bytes.Buffer
	w := mustLookup(t, name).NewWriter(&b, 80, 24)
	err := f(w)
	if ferr := w.Flush(); ferr != nil {
		t.Fatal(ferr)
	}
	return b.String(), err
}

func TestWriterSequences(t *testing.T) {
	cases := []struct {
		term string
		f    func(w screen.Writer) error
		want string
	}{
		{"vt100", func(w screen.Writer) error { return w.Move(4, 9) }, "\x1b[5;10H"},
		{"vt52", func(w screen.Writer) error { return w.Move(4, 9) }, "\x1bY$)"},
		{"vt100", func(w screen.Writer) error { return w.Clear() }, "\x1b[H\x1b[J"},
		{"vt100", func(w screen.Writer) error { return w.SetLineSize(screen.DoubleHeightTop) }, "\x1b#3"},
		{"vt100", func(w screen.Writer) error { return w.ScrollRegion(2, 10) }, "\x1b[3;11r"},
		{"xterm-256color", func(w screen.Writer) error { return w.SetAttr(screen.Attr{Fg: screen.Indexed(196)}) }, "\x1b(B\x1b[m\x1b[38;5;196m"},
		{"xterm", func(w screen.Writer) error { return w.SetAttr(screen.Attr{Bg: screen.RGB(1, 2, 3)}) }, "\x1b(B\x1b[m\x1b[48;2;1;2;3m"},
		{"vt100", func(w screen.Writer) error { return w.Text("café") }, "caf?"},
		{"xterm", func(w screen.Writer) error { return w.Text("café") }, "café"},
		{"vt100", func(w screen.Writer) error {
			if err := w.SetCharset(screen.LineDrawing); err != nil {
				return err
			}
			if err := w.Text("lqk"); err != nil {
				return err
			}
			return w.SetCharset(screen.ASCII)
		}, "\x1b(B\x1b)0\x0elqk\x0f"},
		// A space stays a space in the line-drawing set: a frame's inside.
		{"xterm", func(w screen.Writer) error {
			if err := w.SetCharset(screen.LineDrawing); err != nil {
				return err
			}
			if err := w.Text("x  x"); err != nil {
				return err
			}
			return w.SetCharset(screen.ASCII)
		}, "\x1b(0x  x\x1b(B"},
	}
	for _, c := range cases {
		got, err := draw(t, c.term, c.f)
		if err != nil || got != c.want {
			t.Errorf("%s: got %q, %v; want %q", c.term, got, err, c.want)
		}
	}
}

func TestWriterUnsupported(t *testing.T) {
	_, err := draw(t, "vt100", func(w screen.Writer) error { return w.SetAttr(screen.Attr{Fg: screen.Indexed(1)}) })
	if !errors.Is(err, screen.ErrUnsupported) {
		t.Errorf("colour on vt100: %v", err)
	}
	_, err = draw(t, "vt52", func(w screen.Writer) error { return w.ScrollRegion(1, 2) })
	if !errors.Is(err, screen.ErrUnsupported) {
		t.Errorf("scroll region on vt52: %v", err)
	}
	_, err = draw(t, "linux", func(w screen.Writer) error { return w.SetLineSize(screen.DoubleWidth) })
	if !errors.Is(err, screen.ErrUnsupported) {
		t.Errorf("double width on linux: %v", err)
	}
}

func TestDecoder(t *testing.T) {
	d := mustLookup(t, "vt100").NewDecoder()
	keys := d.Feed([]byte("a\x1bOA\x1b[B\x1bOP\r\x7fé"))
	var names []string
	for _, k := range keys {
		names = append(names, k.Name())
	}
	if got := strings.Join(names, ","); got != "a,Up,Down,F1,Return,Delete (DEL),é" {
		t.Errorf("keys %s", got)
	}
	// Split across reads.
	if k := d.Feed([]byte("\x1b[")); len(k) != 0 || !d.Pending() {
		t.Error("partial sequence not kept")
	}
	if k := d.Feed([]byte("C")); len(k) != 1 || k[0].Name() != "Right" {
		t.Errorf("completed: %v", k)
	}
	// A lone ESC comes out on Flush.
	d.Feed([]byte{0x1b})
	if k := d.Flush(); len(k) != 1 || k[0].Name() != "Escape" {
		t.Errorf("flush: %v", k)
	}
	// Unknown sequences are cut whole.
	if k := d.Feed([]byte("\x1b[1;5A")); len(k) != 1 || k[0].Name() != `unknown \E[1;5A` {
		t.Errorf("unknown: %v", k)
	}
	vt52 := mustLookup(t, "vt52").NewDecoder()
	if k := vt52.Feed([]byte("\x1bA\x1bP")); len(k) != 2 || k[0].Name() != "Up" || k[1].Name() != "F1" {
		t.Errorf("vt52: %v", k)
	}
}

func TestIdentity(t *testing.T) {
	cases := map[string]string{
		"vt100": "\x1b[?1;2c",
		"vt102": "\x1b[?6c",
		"vt220": "\x1b[?62;1;2;6;7;8;9c",
		"xterm": "\x1b[?64;1;2;6;9;15;16;17;18;21;22;28c",
		"vt52":  "\x1b/Z",
	}
	for name, reply := range cases {
		id := mustLookup(t, name).Identity()
		if id.Reply == nil || !id.Reply.MatchString(reply) {
			t.Errorf("%s does not recognise %q", name, reply)
		}
	}
	if mustLookup(t, "vt100").Identity().Reply.MatchString("\x1b[?62c") {
		t.Error("vt100 claims a VT220 reply")
	}
}

func TestLoadProfilesErrors(t *testing.T) {
	ti := "demo|demo term,\n\tcup=\\E[%i%p1%d;%p2%dH,\n"
	cases := map[string]fstest.MapFS{
		"no metadata": {"d/demo.ti": {Data: []byte(ti)}, "d/profiles.json": {Data: []byte(`{}`)}},
		"no entry":    {"d/demo.ti": {Data: []byte(ti)}, "d/profiles.json": {Data: []byte(`{"demo":{"specs":[{"id":"x"}],"maturity":"stable"},"other":{}}`)}},
		"bad field":   {"d/demo.ti": {Data: []byte(ti)}, "d/profiles.json": {Data: []byte(`{"demo":{"specs":[{"id":"x"}],"maturity":"stable","bogus":1}}`)}},
		"bad regexp":  {"d/demo.ti": {Data: []byte(ti)}, "d/profiles.json": {Data: []byte(`{"demo":{"specs":[{"id":"x"}],"maturity":"stable","identity":{"query":"x","reply":"("}}}`)}},
		"no spec":     {"d/demo.ti": {Data: []byte(ti)}, "d/profiles.json": {Data: []byte(`{"demo":{"maturity":"stable"}}`)}},
		"no family":   {"d/demo.ti": {Data: []byte(ti)}, "d/profiles.json": {Data: []byte(`{"demo":{"specs":[{"id":"x"}],"maturity":"stable"}}`)}},
		"bad family":  {"d/demo.ti": {Data: []byte(ti)}, "d/profiles.json": {Data: []byte(`{"demo":{"specs":[{"id":"x"}],"maturity":"stable","family":"acme"}}`)}},
	}
	for name, fsys := range cases {
		if _, err := LoadProfiles(fsys, "d"); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	ok := fstest.MapFS{"d/demo.ti": {Data: []byte(ti)}, "d/profiles.json": {Data: []byte(`{"demo":{"specs":[{"id":"x"}],"maturity":"stable","family":"other"}}`)}}
	if ps, err := LoadProfiles(ok, "d"); err != nil || len(ps) != 1 {
		t.Errorf("valid: %v %v", ps, err)
	}
}

// Every terminal type has a family of the fixed set, its aliases and
// what it can draw in its catalog entry.
func TestProfileFamilies(t *testing.T) {
	want := map[string]plugin.Family{"vt100": plugin.FamilyDEC, "xterm": plugin.FamilyPC, "wy60": plugin.FamilyWyse,
		"hp2392": plugin.FamilyHP, "ibm3151": plugin.FamilyIBM, "d210": plugin.FamilyDG, "t27": plugin.FamilyUnisys,
		"vip7800": plugin.FamilyBull, "97801": plugin.FamilySiemens, "v105": plugin.FamilyStratus, "icl7561": plugin.FamilyICL,
		"wang2110": plugin.FamilyWang, "pt250": plugin.FamilyOther}
	used := map[plugin.Family]bool{}
	for _, i := range Profiles.Infos() {
		if err := plugin.ValidateFamily(i.Family); err != nil {
			t.Errorf("%s: %v", i.Name, err)
		}
		used[i.Family] = true
		if f, ok := want[i.Name]; ok && i.Family != f {
			t.Errorf("%s: family %q, want %q", i.Name, i.Family, f)
		}
	}
	for _, f := range plugin.TerminalFamilies {
		if !used[f.ID] {
			t.Errorf("family %q has no terminal type", f.ID)
		}
	}
	hp, _, _ := Profiles.Lookup("hp2392")
	i := hp.Info()
	if strings.Join(i.Aliases, " ") != "hp2392a hp70092 hp70092a" {
		t.Errorf("hp2392 aliases %v", i.Aliases)
	}
	if !strings.Contains(" "+strings.Join(i.Features, " ")+" ", " soft-labels ") {
		t.Errorf("hp2392 features %v", i.Features)
	}
}

func TestDescribeDA1(t *testing.T) {
	got := strings.Join(DescribeDA1("\x1b[?62;1;6;22c"), " | ")
	if got != "62: VT200 family (level 2) | 1: 132 columns | 6: selective erase | 22: ANSI colour" {
		t.Errorf("%s", got)
	}
	if DescribeDA1("garbage") != nil {
		t.Error("non-DA1 described")
	}
	if ids := strings.Join(Identify("\x1b[?6c"), ","); ids != "linux,putty,putty-256color,vt102" {
		t.Errorf("Identify: %s", ids)
	}
}
