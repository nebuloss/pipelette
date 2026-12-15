package form

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/nebuloss/pipelette/internal/catalog"
)

var set = fstest.MapFS{
	"p/attrs.txt":      {Data: []byte("attr % text high\nattr + text turquoise\nattr _ input green underline\n")},
	"p/one.txt":        {Data: []byte("cursor OPT\n---\n%  TITLE &USER\n+  Option ===>_OPT  +rest\n")},
	"p/two.txt":        {Data: []byte("---\n%  SHARED &PF3 back\n")},
	"p/5250/attrs.txt": {Data: []byte("attr + text blue\nattr ` text green\n")},
	"p/5250/one.txt":   {Data: []byte("---\n`  FIVE&USER\n")},
}

func pieceText(ps []Piece) string {
	var got []string
	for _, x := range ps {
		got = append(got, strings.Join([]string{x.Field, x.Text}, ":"))
	}
	return strings.Join(got, ",")
}

func TestLayout(t *testing.T) {
	s, err := Load(set, "p")
	if err != nil {
		t.Fatal(err)
	}
	p, ok := s.Panel("", "one")
	if !ok {
		t.Fatal("no panel one")
	}
	pieces, err := p.Layout(24, 80, map[string]string{"USER": "a_b+c", "OPT": "toolong"})
	if err != nil {
		t.Fatal(err)
	}
	// The user name's _ and + make no field; OPT is cut to its 5 cells.
	if want := ":  TITLE a_b+c,:  Option ===>,OPT:toolo,:rest"; pieceText(pieces) != want {
		t.Errorf("pieces %s, want %s", pieceText(pieces), want)
	}
	if pieces[2].Col != 14 || pieces[2].Len != 5 || !pieces[2].Attr.Input || pieces[3].Col != 20 {
		t.Errorf("positions %+v", pieces)
	}
	if pieces[3].Attr.Color != "turquoise" {
		t.Errorf("shared + is %+v", pieces[3].Attr)
	}
}

// A family's panel replaces the shared one; its attrs.txt adds to the
// shared attributes, for its own panels and the shared ones it sees.
func TestOverrides(t *testing.T) {
	s, err := Load(set, "p")
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Families(); len(got) != 1 || got[0] != "5250" {
		t.Errorf("families %v", got)
	}
	one, _ := s.Panel("5250", "one")
	ps, err := one.Layout(24, 80, map[string]string{"USER": "u"})
	if err != nil || pieceText(ps) != ":  FIVEu" || ps[0].Attr.Color != "green" {
		t.Errorf("5250 one: %s %v", pieceText(ps), err)
	}
	two, ok := s.Panel("5250", "two")
	if !ok || two.Attrs['+'].Color != "blue" || !two.Attrs['%'].High {
		t.Errorf("5250 two attrs %+v", two)
	}
	// A family without a directory sees the shared panels.
	if one, _ := s.Panel("char", "one"); one.Cursor != "OPT" {
		t.Errorf("char one %+v", one)
	}
	if got := strings.Join(s.Names("5250"), " "); got != "one two" {
		t.Errorf("names %s", got)
	}
}

// Lay puts in the key labels and the message.
func TestLay(t *testing.T) {
	s := MustLoad(set, "p")
	two, _ := s.Panel("", "two")
	c := Caps{Rows: 24, Cols: 80, Labels: map[Key]string{PF(3): "F3"}}
	sc, err := Lay(two, c, nil, "")
	if err != nil || sc.Pieces[0].Text != "  SHARED F3 back" {
		t.Fatalf("%+v %v", sc, err)
	}
	c.Labels = nil
	sc, _ = Lay(two, c, nil, "")
	if sc.Pieces[0].Text != "  SHARED PF3 back" {
		t.Errorf("default label: %q", sc.Pieces[0].Text)
	}
	one, _ := s.Panel("", "one")
	sc, _ = Lay(one, c, map[string]string{"OPT": "1"}, "hello")
	if sc.Message != "hello" || sc.CursorField() != 0 || len(sc.Inputs()) != 1 || sc.Inputs()[0].Text != "1" {
		t.Errorf("%+v", sc)
	}
}

func TestErrors(t *testing.T) {
	for _, body := range []string{"---\n_OPT", "---\n_  +", "attr x\n---\n", "bogus\n---\n", "attr + text sparkly\n---\n"} {
		p, err := Parse("x", body, map[rune]Attr{'_': {Input: true}, '+': {}})
		if err == nil {
			_, err = p.Layout(24, 80, nil)
		}
		if err == nil {
			t.Errorf("%q accepted", body)
		}
	}
	bad := fstest.MapFS{"p/attrs.txt": {Data: []byte("attr % text\n")}, "p/x/y/z.txt": {Data: []byte("---\n")}}
	if _, err := Load(bad, "p"); err == nil {
		t.Error("a family's subdirectory accepted")
	}
	if _, err := Load(fstest.MapFS{"p/one.txt": {Data: []byte("---\n")}}, "p"); err == nil {
		t.Error("a set without attrs.txt accepted")
	}
}

func TestMsg(t *testing.T) {
	c, _ := catalog.Parse("t", "hi: Hello {who}.\n5250.hi: CPF0000 Hello {who}.\n")
	if got := Msg(c, "5250", "hi", "who", "you"); got != "CPF0000 Hello you." {
		t.Errorf("5250: %q", got)
	}
	if got := Msg(c, "3270", "hi", "who", "you"); got != "Hello you." {
		t.Errorf("3270: %q", got)
	}
	if got := FamilyKeys(c, "5250", "3270"); len(got) != 1 || got[0] != "5250.hi" {
		t.Errorf("family keys %v", got)
	}
}

// Key lines name what the panel's keys do; Lay hands them to the
// terminal. An unknown key is an error.
func TestKeyLines(t *testing.T) {
	p, err := Parse("k", "key PF3 Exit\nkey ENTER Sign on\n---\n%  X\n", map[rune]Attr{'%': {}})
	if err != nil {
		t.Fatal(err)
	}
	if p.Keys[PF(3)] != "Exit" || p.Keys[Enter] != "Sign on" || len(p.Keys) != 2 {
		t.Errorf("keys %v", p.Keys)
	}
	sc, err := Lay(p, Caps{Rows: 24, Cols: 80}, nil, "")
	if err != nil || sc.Keys[PF(3)] != "Exit" {
		t.Errorf("laid out keys %v %v", sc.Keys, err)
	}
	if _, err := Parse("k", "key PF99 Nothing\n---\n", nil); err == nil {
		t.Error("unknown key accepted")
	}
}
