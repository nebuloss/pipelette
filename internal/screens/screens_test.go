package screens

import (
	"bytes"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/nebuloss/pipelette/internal/term"
	"github.com/nebuloss/pipelette/internal/term/screen"
)

// Every screen draws on every terminal type without a write error;
// features it requires and the terminal lacks show up as Missing or as
// Unsupported operations, never as a failure.
func TestDrawEverywhere(t *testing.T) {
	if len(Sorted()) < 10 {
		t.Fatalf("only %d screens", len(Sorted()))
	}
	for _, name := range term.Profiles.Names() {
		p, _ := term.Lookup(name)
		for _, s := range Sorted() {
			var out bytes.Buffer
			w := p.NewWriter(&out, 80, 24)
			res, err := Draw(w, s)
			if err != nil {
				t.Errorf("%s on %s: %v", s.ID, name, err)
			}
			if len(s.Missing(w)) == 0 && len(res.Unsupported) > 0 {
				t.Logf("%s on %s: unsupported %v", s.ID, name, res.Unsupported)
			}
			if out.Len() == 0 {
				t.Errorf("%s on %s drew nothing", s.ID, name)
			}
		}
	}
}

func TestOrderAndRequires(t *testing.T) {
	list := Sorted()
	for i := 1; i < len(list); i++ {
		if list[i-1].Order > list[i].Order {
			t.Errorf("not sorted: %s before %s", list[i-1].ID, list[i].ID)
		}
	}
	p, _ := term.Lookup("vt100")
	w := p.NewWriter(&bytes.Buffer{}, 80, 24)
	s, _, _ := Registry.Lookup("colors-16")
	if m := s.Missing(w); strings.Join(m, ",") != "colors-8" {
		t.Errorf("vt100 missing %v", m)
	}
}

func TestHeaderAndText(t *testing.T) {
	p, _ := term.Lookup("xterm")
	var out bytes.Buffer
	s, _, _ := Registry.Lookup("unicode")
	if _, err := Draw(p.NewWriter(&out, 80, 24), s); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Unicode", "日本語", "\x1b[4;1H"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestLoadErrors(t *testing.T) {
	cases := map[string]string{
		"unknown op":        `{"id":"x","title":"x","ops":[{"op":"explode"}]}`,
		"unknown field":     `{"id":"x","title":"x","bogus":1}`,
		"unknown feature":   `{"id":"x","title":"x","requires":["telepathy"]}`,
		"bad colour":        `{"id":"x","title":"x","ops":[{"op":"attr","attr":{"fg":"red"}}]}`,
		"missing text file": `{"id":"x","title":"x","ops":[{"op":"text_file","src":"nope.txt"}]}`,
		"unknown generator": `{"id":"x","title":"x","ops":[{"op":"generate","name":"nope"}]}`,
		"bad args":          `{"id":"x","title":"x","ops":[{"op":"generate","name":"palette","args":{"colour":1}}]}`,
		"bad charset":       `{"id":"x","title":"x","ops":[{"op":"charset","set":"klingon"}]}`,
		"no title":          `{"id":"x"}`,
	}
	for name, src := range cases {
		fsys := fstest.MapFS{"d/x.json": {Data: []byte(src)}, "t/ok.txt": {Data: []byte("ok")}}
		if _, err := Load(fsys, "d", "t"); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestColorParse(t *testing.T) {
	if c, err := parseColor("#ff8000"); err != nil || c != screen.RGB(255, 128, 0) {
		t.Errorf("%v %v", c, err)
	}
	if c, err := parseColor(float64(12)); err != nil || c != screen.Indexed(12) {
		t.Errorf("%v %v", c, err)
	}
}
