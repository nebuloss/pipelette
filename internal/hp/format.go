package hp

import (
	"fmt"
	"strings"
)

// Format mode (4-26): only unprotected fields take input, Tab moves
// between them, and Enter in block mode sends their contents only.
const (
	FormatOn          = "\x1bW" // the cursor goes to the first unprotected field
	FormatOff         = "\x1bX"
	StartUnprotected  = "\x1b["
	StartTransmitOnly = "\x1b{" // 2394A; the 2392A makes it unprotected (4-26)
	EndField          = "\x1b]" // the end of the line also ends a field
)

// FieldKind is what the operator may do in a field.
type FieldKind int

const (
	// Unprotected: typed into, sent to the host.
	Unprotected FieldKind = iota
	// TransmitOnly: the cursor never enters it by itself (Tab skips
	// it), but its contents are sent with the others (2394A, 4-40).
	TransmitOnly
)

// FieldType is the 2394A edit check of a field (table 4-3, 4-41; codes
// 4-47): the characters it accepts, the format it enforces and the
// editing done when the cursor leaves it.
type FieldType int

const (
	AllCharacters FieldType = iota
	Alphabetic
	AutoUpshift
	Alphanumeric
	Integer
	SignedDecimal
	ImpliedDecimal
	Constant
	IntegerFill
	SignedDecimalFill
	ImpliedDecimalFill
	Numeric
)

var fieldTypeNames = [...]string{"all characters", "alphabetic", "auto-upshift", "alphanumeric",
	"integer", "signed decimal", "implied decimal", "constant", "integer fill",
	"signed decimal fill", "implied decimal fill", "numeric"}

func (t FieldType) String() string {
	if t < 0 || int(t) >= len(fieldTypeNames) {
		return fmt.Sprintf("field type %d", int(t))
	}
	return fieldTypeNames[t]
}

// Accepts tells whether the field type takes c as typed (table 4-3,
// "valid input characters"). Format rules (one decimal point, sign
// position, no embedded spaces) are checked on the whole entry, not
// here.
func (t FieldType) Accepts(c byte) bool {
	digit := c >= '0' && c <= '9'
	alpha := c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
	switch t {
	case AllCharacters, AutoUpshift:
		return true
	case Alphabetic:
		return alpha || c == ' '
	case Alphanumeric:
		return alpha || digit || strings.IndexByte(" .-+,", c) >= 0
	case Integer, IntegerFill:
		return digit || c == ' '
	case SignedDecimal, SignedDecimalFill, ImpliedDecimal, ImpliedDecimalFill:
		return digit || strings.IndexByte(" .-+", c) >= 0
	case Numeric:
		return digit || strings.IndexByte(" .,-+", c) >= 0
	}
	return false // Constant
}

// Field is a format-mode field definition.
type Field struct {
	Kind FieldKind
	// Enhancement is set before the field starts and ended after it.
	Enhancement Enhancement
	// The edit checks below are the 2394A's; a 2392A ignores them.
	Type         FieldType
	Required     bool // the operator must fill it before Enter (4-42)
	Justify      bool // justified when the cursor leaves it (4-43)
	TotalFill    bool // every position or none (4-43)
	PermanentMDT bool // always sent, modified or not (4-43)
}

// HasEdits tells whether the field needs an ESC & e sequence: anything
// other than "all characters" with no attribute.
func (f Field) HasEdits() bool {
	return f.Type != AllCharacters || f.Required || f.Justify || f.TotalFill || f.PermanentMDT
}

// Edits is the ESC & e sequence of the edit checks (4-47): r j t p for
// the attributes that are on, then the type code, the last identifier
// in upper case. It also starts a subfield where it is sent inside a
// field.
func (f Field) Edits() string {
	params := []string{}
	for _, x := range []struct {
		on bool
		l  string
	}{{f.Required, "r"}, {f.Justify, "j"}, {f.TotalFill, "t"}, {f.PermanentMDT, "p"}} {
		if x.on {
			params = append(params, x.l)
		}
	}
	params = append(params, fmt.Sprintf("%de", int(f.Type)))
	last := len(params) - 1
	params[last] = strings.ToUpper(params[last])
	return "\x1b&e" + strings.Join(params, "")
}

// Start begins the field at the cursor: the enhancement first, then the
// field start, then the edit checks (the order of 4-45 and 4-47).
func (f Field) Start() string {
	var b strings.Builder
	if f.Enhancement != 0 {
		b.WriteString(f.Enhancement.Sequence())
	}
	if f.Kind == TransmitOnly {
		b.WriteString(StartTransmitOnly)
	} else {
		b.WriteString(StartUnprotected)
	}
	if f.HasEdits() {
		b.WriteString(f.Edits())
	}
	return b.String()
}

// End closes the field, and its enhancement if it has one.
func (f Field) End() string {
	if f.Enhancement != 0 {
		return EndField + EndEnhancement
	}
	return EndField
}

// Draw is the field with its initial contents, padded with spaces to
// width: Start, contents, End. The cursor must be where the field
// begins; a field may not cross the end of the line.
func (f Field) Draw(contents string, width int) string {
	if len(contents) > width {
		contents = contents[:width]
	}
	return f.Start() + contents + strings.Repeat(" ", width-len(contents)) + f.End()
}

// ParseEdits reads an ESC & e sequence.
func ParseEdits(s string) (Field, error) {
	groups, final, err := parseParams(s, "\x1b&e")
	if err != nil {
		return Field{}, err
	}
	var f Field
	for _, p := range append(groups, final) {
		switch p.letter | 0x20 {
		case 'r':
			f.Required = true
		case 'j':
			f.Justify = true
		case 't':
			f.TotalFill = true
		case 'p':
			f.PermanentMDT = true
		case 'e':
			if p.n < 0 || p.n > int(Numeric) {
				return Field{}, fmt.Errorf("hp: field type %d", p.n)
			}
			f.Type = FieldType(p.n)
		default:
			return Field{}, fmt.Errorf("hp: field parameter %q", p.letter)
		}
	}
	return f, nil
}

// Block is a block of data from the terminal, split as table 3-1 says.
type Block struct {
	// Fields are the unprotected fields (format mode) or the lines
	// (block page mode without format), in order.
	Fields []string
	// Terminated tells whether the block terminator was seen; a block
	// line or character mode transfer ends with CR instead.
	Terminated bool
}

// ParseBlock splits the data of a block transfer. In block page format
// mode the terminal sends each unprotected field followed by the field
// separator, the last by the block terminator (3-20); without format
// mode each line ends with CR LF and the last with the terminator. sep
// and term are the configured separator and terminator (US and RS by
// default, 2-9). A trailing CR or CR LF after the terminator is dropped.
func ParseBlock(data string, sep, term byte) Block {
	var b Block
	data = strings.TrimLeft(data, "\x11\x12")
	if i := strings.IndexByte(data, term); i >= 0 {
		data, b.Terminated = data[:i], true
	} else {
		data = strings.TrimSuffix(strings.TrimSuffix(data, "\n"), "\r")
	}
	if strings.IndexByte(data, sep) >= 0 || !strings.Contains(data, "\r\n") {
		b.Fields = strings.Split(data, string(sep))
		return b
	}
	b.Fields = strings.Split(strings.TrimSuffix(data, "\r\n"), "\r\n")
	return b
}
