package cli

import (
	"errors"
	"reflect"
	"testing"

	"github.com/nebuloss/pipelette/internal/catalog"
)

func TestTableLookup(t *testing.T) {
	tb := &Table[int]{Fold: true}
	tb.Add("SHOWME", 0, 1)
	tb.Add("SHOWJOB", 5, 2)
	tb.Add("SHOWTIME", 5, 3)
	tb.Add("LISTF", 0, 4)
	tb.Add("LISTF", 0, 5) // replaces
	for _, tc := range []struct {
		word string
		name string
		v    int
		err  error
	}{
		{"showme", "SHOWME", 1, nil},
		{"SHOWJ", "SHOWJOB", 2, nil},
		{"showt", "SHOWTIME", 3, nil},
		{"SHOW", "", 0, ErrUnknown},  // shorter than min
		{"SHOWM", "", 0, ErrUnknown}, // SHOWME takes no abbreviation
		{"listf", "LISTF", 5, nil},
		{"", "", 0, ErrUnknown},
		{"BYE", "", 0, ErrUnknown},
	} {
		name, v, err := tb.Lookup(tc.word)
		if name != tc.name || v != tc.v || !errors.Is(err, tc.err) {
			t.Errorf("Lookup(%q) = %q %d %v", tc.word, name, v, err)
		}
	}
	tb.Add("SHOWJAZZ", 5, 6)
	if _, _, err := tb.Lookup("SHOWJ"); !errors.Is(err, ErrAmbiguous) {
		t.Errorf("ambiguous: %v", err)
	}
	if got := tb.Names(); !reflect.DeepEqual(got, []string{"LISTF", "SHOWJAZZ", "SHOWJOB", "SHOWME", "SHOWTIME"}) {
		t.Errorf("Names %v", got)
	}
	if got := tb.Complete("showj"); !reflect.DeepEqual(got, []string{"SHOWJAZZ", "SHOWJOB"}) {
		t.Errorf("Complete %v", got)
	}
	cs := &Table[int]{}
	cs.Add("ls", 0, 1)
	if _, _, err := cs.Lookup("LS"); err == nil {
		t.Error("a case-sensitive table folded case")
	}
}

func TestSplit(t *testing.T) {
	for in, want := range map[string][]string{
		`a  b`:          {"a", "b"},
		`'a b' "c\"d"`:  {"a b", `c"d`},
		`a\ b`:          {"a b"},
		`"\x"`:          {`\x`},
		``:              nil,
		`'' x`:          {"", "x"},
		"tab\there\r\n": {"tab", "here"},
	} {
		got, err := Split(in)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("Split(%q) = %q %v", in, got, err)
		}
	}
	for _, bad := range []string{`'open`, `"open`, `trail\`} {
		if _, err := Split(bad); err == nil {
			t.Errorf("Split(%q) accepted", bad)
		}
	}
}

func TestCommandAndParams(t *testing.T) {
	name, rest := Command("  HELLO USER.ACCT,GRP;TERM=10", ",;")
	if name != "HELLO" || rest != "USER.ACCT,GRP;TERM=10" {
		t.Errorf("Command: %q %q", name, rest)
	}
	if name, rest := Command("SETVAR,X 1", ",;"); name != "SETVAR" || rest != ",X 1" {
		t.Errorf("Command with a separator: %q %q", name, rest)
	}
	if name, rest := Command("BYE", ",;"); name != "BYE" || rest != "" {
		t.Errorf("Command alone: %q %q", name, rest)
	}
	type P = Param
	for in, want := range map[string][]P{
		"USER.ACCT,GRP;TERM=10": {{"USER.ACCT", 0}, {"GRP", ','}, {"TERM=10", ';'}},
		"S, U.A":                {{"S", 0}, {"U.A", ','}},
		"A B":                   {{"A", 0}, {"B", ' '}},
		"A ,B":                  {{"A", 0}, {"B", ','}},
		",B":                    {{"", 0}, {"B", ','}},
		"A,,C":                  {{"A", 0}, {"", ','}, {"C", ','}},
		"A,":                    {{"A", 0}, {"", ','}},
		`"a, b" 'it''s'`:        {{`"a, b"`, 0}, {`'it''s'`, ' '}},
		"":                      nil,
	} {
		got, err := Params(in, ",;")
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("Params(%q) = %q %v", in, got, err)
		}
	}
	if _, err := Params(`"open`, ",;"); err == nil {
		t.Error("unterminated quote accepted")
	}
}

func TestHelpAndHistory(t *testing.T) {
	cat, err := catalog.Parse("t", "cmd.ls.summary: list files\ncmd.ls.usage: [path]\n")
	if err != nil {
		t.Fatal(err)
	}
	if h := HelpOf(cat, "cmd.", "LS"); h != (Help{"list files", "[path]"}) {
		t.Errorf("HelpOf %+v", h)
	}
	if h := HelpOf(cat, "cmd.", "cd"); h != (Help{}) {
		t.Errorf("missing help %+v", h)
	}
	if got := HelpKeys("cmd.", "LS"); !reflect.DeepEqual(got, []string{"cmd.ls.summary", "cmd.ls.usage"}) {
		t.Errorf("HelpKeys %v", got)
	}
	h := History{Max: 2}
	for _, l := range []string{"a", "a", " ", "b", "c"} {
		h.Add(l)
	}
	if h.Len() != 2 || h.At(0) != "b" || !reflect.DeepEqual(h.Lines(), []string{"b", "c"}) {
		t.Errorf("history %v", h.Lines())
	}
	var d History
	for i := 0; i < DefaultHistory+5; i++ {
		d.Add(string(rune('a'+i%26)) + string(rune('0'+i%10)))
	}
	if d.Len() != DefaultHistory {
		t.Errorf("default size %d", d.Len())
	}
}
