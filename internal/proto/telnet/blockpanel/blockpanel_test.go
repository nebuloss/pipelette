package blockpanel

import (
	"strings"
	"testing"
	"testing/fstest"
)

var set = fstest.MapFS{
	"p/attrs.txt":    {Data: []byte("attr % text high\nattr + text turquoise\nattr _ input green underline\n")},
	"p/messages.txt": {Data: []byte("hi: Hello {who}.\n")},
	"p/one.txt":      {Data: []byte("cursor OPT\n---\n%  TITLE &USER\n+  Option ===>_OPT  +rest\n")},
}

func TestLayout(t *testing.T) {
	s, err := Load(set, "p")
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Msg("hi", "who", "you"); got != "Hello you." {
		t.Errorf("Msg: %q", got)
	}
	p := s.Panels["one"]
	pieces, err := p.Layout(24, 80, map[string]string{"USER": "a_b+c", "OPT": "toolong"})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, x := range pieces {
		got = append(got, strings.Join([]string{x.Field, x.Text}, ":"))
	}
	// The user name's _ and + make no field; OPT is cut to its 5 cells.
	if want := ":  TITLE a_b+c,:  Option ===>,OPT:toolo,:rest"; strings.Join(got, ",") != want {
		t.Errorf("pieces %v, want %s", got, want)
	}
	if pieces[2].Col != 14 || pieces[2].Len != 5 || !pieces[2].Attr.Input || pieces[3].Col != 20 {
		t.Errorf("positions %+v", pieces)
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
}
