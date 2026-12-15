package fieldedit

import (
	"reflect"
	"testing"
)

// A sign-on-like screen: two fields on one row, a numeric one and a
// hidden one below.
func form(values map[string]string, cursor string) *Form {
	return New([]Field{
		{Name: "A", Row: 2, Col: 10, Len: 5},
		{Name: "B", Row: 2, Col: 30, Len: 5},
		{Name: "NUM", Row: 4, Col: 10, Len: 3, Numeric: true},
		{Name: "PW", Row: 6, Col: 10, Len: 8, Hidden: true},
		{Name: "KEEP", Row: 8, Col: 10, Len: 4, MDT: true},
	}, values, cursor)
}

func typeAll(f *Form, s string) (refused int) {
	for _, r := range s {
		if !f.Type(r) {
			refused++
		}
	}
	return refused
}

func cursorIs(t *testing.T, f *Form, row, col int) {
	t.Helper()
	if r, c, ok := f.Cursor(); !ok || r != row || c != col {
		t.Errorf("cursor %d,%d, want %d,%d", r, c, row, col)
	}
}

func TestCursorAndTab(t *testing.T) {
	f := form(nil, "NUM")
	cursorIs(t, f, 4, 10)
	f.Do(Tab)
	cursorIs(t, f, 6, 10)
	f.Do(Tab)
	f.Do(Tab) // wraps to A
	cursorIs(t, f, 2, 10)
	f.Do(Backtab) // at a field's start: the previous field
	cursorIs(t, f, 8, 10)
	f.Do(Right)
	f.Do(Backtab) // inside a field: its start
	cursorIs(t, f, 8, 10)
	f.Do(Home)
	cursorIs(t, f, 2, 10)
	f.Do(Left) // from a field's start, the previous field's last cell
	cursorIs(t, f, 8, 13)
}

func TestVertical(t *testing.T) {
	f := form(nil, "B")
	f.Do(Down) // from column 30, the nearest below is NUM (row 4)
	cursorIs(t, f, 4, 12)
	f.Do(Up) // back up: A and B on row 2; B's cells are nearer... column 12 is in A
	cursorIs(t, f, 2, 12)
	f.Do(Up) // wraps to the bottom row
	cursorIs(t, f, 8, 12)
}

// Typing fills the field, then skips to the next one.
func TestTypeSkips(t *testing.T) {
	f := form(nil, "")
	if typeAll(f, "hello") != 0 {
		t.Fatal("refused")
	}
	cursorIs(t, f, 2, 30)
	typeAll(f, "wo")
	if got := f.Values(); !reflect.DeepEqual(got, map[string]string{"A": "hello", "B": "wo", "KEEP": ""}) {
		t.Errorf("values %v", got)
	}
}

func TestNumeric(t *testing.T) {
	f := form(nil, "NUM")
	if n := typeAll(f, "1a2"); n != 1 {
		t.Errorf("%d refused, want 1", n)
	}
	if v := f.Fields()[2].Value(); v != "12" {
		t.Errorf("NUM %q", v)
	}
	if !Allowed(f.Fields()[2], '-') || Allowed(f.Fields()[2], 'x') || Allowed(f.Fields()[0], '\x07') {
		t.Error("rules")
	}
}

func TestHidden(t *testing.T) {
	f := form(nil, "PW")
	typeAll(f, "secret")
	x := f.Fields()[3]
	if x.Value() != "secret" || x.Text('_') != "      __" {
		t.Errorf("value %q shown %q", x.Value(), x.Text('_'))
	}
}

func TestEditing(t *testing.T) {
	f := form(map[string]string{"A": "abcd"}, "A")
	if f.Fields()[0].Modified {
		t.Error("initial value marked modified")
	}
	f.Do(Right)
	f.Do(Delete) // abcd -> acd
	f.Do(Insert)
	f.Type('X') // aXcd
	f.Do(End)
	f.Do(Backspace) // aXc
	f.Do(Home)
	f.Do(Right)
	f.Do(Right)
	f.Do(EraseEOF) // aX
	if v := f.Fields()[0].Value(); v != "aX" {
		t.Errorf("A %q", v)
	}
	// Insert mode in a full field refuses.
	g := form(map[string]string{"A": "12345"}, "A")
	g.Do(Insert)
	if g.Type('x') {
		t.Error("insert into a full field accepted")
	}
	// Overtype past the end pads with blanks.
	h := form(nil, "A")
	h.Do(Right)
	h.Do(Right)
	h.Type('z')
	if v := h.Fields()[0].Value(); v != "  z" {
		t.Errorf("padded %q", v)
	}
}

func TestNoFields(t *testing.T) {
	f := New(nil, nil, "")
	if f.Type('a') || f.Do(Tab) || f.Current() != nil {
		t.Error("a form without fields edits")
	}
	if _, _, ok := f.Cursor(); ok {
		t.Error("a cursor without fields")
	}
}
