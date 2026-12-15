// Package fieldedit is a screen of input fields edited on the server,
// as a block-mode terminal edits them itself: the cursor stays in the
// input fields, Tab and Backtab go from one to the next, typed
// characters follow the field's rules (numeric, length) and a full
// field skips to the next one, as a 3270 does when the cursor reaches
// a protected attribute (GA23-0059, "automatic skip"). It knows
// nothing of how the fields are drawn or what sends the keys: the
// caller draws Text at each field's place after every change.
package fieldedit

import (
	"strings"
	"unicode"
)

// Field is one input field.
type Field struct {
	Name     string
	Row, Col int // the first cell
	Len      int
	Hidden   bool // typed characters are not shown
	Numeric  bool // digits and + - , . and space only
	MDT      bool // sent back even when untouched
	// Modified is set by any change.
	Modified bool
	value    []rune
}

// Value is the field's contents.
func (f *Field) Value() string { return string(f.value) }

// Text is what the field shows: its contents padded with pad to the
// field's length, blanks for a hidden field.
func (f *Field) Text(pad rune) string {
	out := make([]rune, f.Len)
	for i := range out {
		switch {
		case i < len(f.value) && f.Hidden:
			out[i] = ' '
		case i < len(f.value):
			out[i] = f.value[i]
		default:
			out[i] = pad
		}
	}
	return string(out)
}

// Op is an editing operation.
type Op string

// The operations; a key map names them.
const (
	Tab       Op = "tab"       // the next field's start
	Backtab   Op = "backtab"   // this field's start, or the previous field's
	Left      Op = "left"      // one cell back, into the previous field at its start
	Right     Op = "right"     // one cell on, into the next field at its end
	Up        Op = "up"        // the nearest field on a row above
	Down      Op = "down"      // the nearest field on a row below
	Home      Op = "home"      // the first field's start
	End       Op = "end"       // after the field's last character
	Backspace Op = "backspace" // the character before the cursor, the rest moved left
	Delete    Op = "delete"    // the character at the cursor, the rest moved left
	EraseEOF  Op = "eraseeof"  // from the cursor to the field's end
	Insert    Op = "insert"    // insert mode on or off
)

// Ops lists every operation.
var Ops = []Op{Tab, Backtab, Left, Right, Up, Down, Home, End, Backspace, Delete, EraseEOF, Insert}

// Form is the fields of one screen and the cursor.
type Form struct {
	fields []*Field
	cur    int // the field index; -1 with no field
	off    int // the offset in it
	insert bool
}

// New makes a form of fields (in screen order) with initial values and
// the cursor at the start of the field named cursor (the first if none
// is).
func New(fields []Field, values map[string]string, cursor string) *Form {
	f := &Form{cur: -1}
	for i := range fields {
		x := fields[i]
		x.value = []rune(values[x.Name])
		if len(x.value) > x.Len {
			x.value = x.value[:x.Len]
		}
		f.fields = append(f.fields, &x)
		if x.Name == cursor || f.cur < 0 {
			f.cur = i
		}
	}
	return f
}

// Fields are the form's fields.
func (f *Form) Fields() []*Field { return f.fields }

// Current is the field the cursor is in, nil with none.
func (f *Form) Current() *Field {
	if f.cur < 0 {
		return nil
	}
	return f.fields[f.cur]
}

// Cursor is the cursor's cell; ok false with no field.
func (f *Form) Cursor() (row, col int, ok bool) {
	c := f.Current()
	if c == nil {
		return 0, 0, false
	}
	return c.Row, c.Col + min(f.off, c.Len-1), true
}

// Inserting reports insert mode.
func (f *Form) Inserting() bool { return f.insert }

// Allowed reports whether r may be typed in field x.
func Allowed(x *Field, r rune) bool {
	if !unicode.IsPrint(r) {
		return false
	}
	if x.Numeric {
		return unicode.IsDigit(r) || strings.ContainsRune("+-,. ", r)
	}
	return true
}

// Type types r at the cursor. It returns false when the field refuses
// it (a rule, a full field in insert mode, no field): the terminal's
// keyboard would lock, the caller rings the bell.
func (f *Form) Type(r rune) bool {
	x := f.Current()
	if x == nil || !Allowed(x, r) {
		return false
	}
	switch {
	case f.insert && f.off < len(x.value):
		if len(x.value) >= x.Len {
			return false
		}
		x.value = append(x.value[:f.off], append([]rune{r}, x.value[f.off:]...)...)
	case f.off < len(x.value):
		x.value[f.off] = r
	default:
		for len(x.value) < f.off {
			x.value = append(x.value, ' ')
		}
		x.value = append(x.value, r)
	}
	x.Modified = true
	f.off++
	if f.off >= x.Len {
		f.next()
	}
	return true
}

// next puts the cursor at the next field's start (wrapping).
func (f *Form) next() {
	f.cur = (f.cur + 1) % len(f.fields)
	f.off = 0
}

func (f *Form) prev() {
	f.cur = (f.cur + len(f.fields) - 1) % len(f.fields)
	f.off = 0
}

// Do applies an operation; false when it does nothing (no field).
func (f *Form) Do(op Op) bool {
	x := f.Current()
	if x == nil {
		return false
	}
	switch op {
	case Tab:
		f.next()
	case Backtab:
		if f.off == 0 {
			f.prev()
		}
		f.off = 0
	case Left:
		if f.off > 0 {
			f.off--
		} else {
			f.prev()
			f.off = f.fields[f.cur].Len - 1
		}
	case Right:
		if f.off < x.Len-1 {
			f.off++
		} else {
			f.next()
		}
	case Up, Down:
		f.vertical(op == Down)
	case Home:
		f.cur, f.off = 0, 0
	case End:
		f.off = min(len(x.value), x.Len-1)
	case Backspace:
		if f.off == 0 {
			return true
		}
		f.off--
		fallthrough
	case Delete:
		if f.off < len(x.value) {
			x.value = append(x.value[:f.off], x.value[f.off+1:]...)
			x.Modified = true
		}
	case EraseEOF:
		if f.off < len(x.value) {
			x.value = x.value[:f.off]
			x.Modified = true
		}
	case Insert:
		f.insert = !f.insert
	default:
		return false
	}
	return true
}

// vertical moves to the field on the nearest row below (or above)
// whose cells are closest to the cursor's column, wrapping round the
// screen.
func (f *Form) vertical(down bool) {
	row, col, _ := f.Cursor()
	best, bestRow, bestDist := -1, 0, 0
	for i, x := range f.fields {
		if x.Row == row {
			continue
		}
		// Rows ahead in the direction of travel, wrapping.
		d := x.Row - row
		if !down {
			d = -d
		}
		if d < 0 {
			d += 1 << 16
		}
		dist := 0
		switch {
		case col < x.Col:
			dist = x.Col - col
		case col >= x.Col+x.Len:
			dist = col - (x.Col + x.Len - 1)
		}
		if best < 0 || d < bestRow || (d == bestRow && dist < bestDist) {
			best, bestRow, bestDist = i, d, dist
		}
	}
	if best < 0 {
		return
	}
	x := f.fields[best]
	f.cur = best
	f.off = min(max(col-x.Col, 0), x.Len-1)
}

// Values are the fields a terminal sends back: those changed, and those
// marked MDT. The contents are as typed, trailing blanks dropped, as a
// 3270 suppresses nulls.
func (f *Form) Values() map[string]string {
	out := map[string]string{}
	for _, x := range f.fields {
		if x.Modified || x.MDT {
			out[x.Name] = strings.TrimRight(string(x.value), " ")
		}
	}
	return out
}
