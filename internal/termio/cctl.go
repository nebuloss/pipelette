package termio

import "fmt"

// CarriageControl is an MPE carriage-control code (FWRITE, Intrinsics
// Reference Manual table 4-10): the octal code in the low byte, and Pre
// for prespace movement (the spacing before the text; FCONTROL 1 or
// code %101), else postspace (after the text, MPE's default).
type CarriageControl uint16

// The codes of table 4-10 a terminal acts on.
const (
	// Single spacing: any code the table does not list, %40 (" ")
	// for instance. 0 is FWRITE's "print the full record single
	// spaced", the same on a terminal.
	Single CarriageControl = 0o40
	// NoSpace returns to column 1 without advancing (%53, "+"):
	// the next line overprints this one.
	NoSpace CarriageControl = 0o53
	// Double and Triple space (%60 "0", %55 "-").
	Double CarriageControl = 0o60
	Triple CarriageControl = 0o55
	// Page is a conditional page eject, a form feed on a terminal
	// (%61, "1").
	Page CarriageControl = 0o61
	// TopOfForm skips to the top of the form (%300, VFC channel 1).
	TopOfForm CarriageControl = 0o300
	// Prompt is "no space, no return" (%320): the next output follows
	// on the same line. The CI writes its prompt with it.
	Prompt CarriageControl = 0o320
	// Pre makes the movement happen before the text.
	Pre CarriageControl = 0x100
)

// Skip spaces n lines, 0 to 63 (%200 + n): %200 is a bare carriage
// return, %201 one line.
func Skip(n int) CarriageControl {
	return CarriageControl(0o200 + min(max(n, 0), 0o77))
}

// Code is the octal code, the byte an NS/VT write request carries
// first.
func (cc CarriageControl) Code() byte { return byte(cc) }

// Prespace reports whether the movement comes before the text.
func (cc CarriageControl) Prespace() bool { return cc&Pre != 0 }

// Movement is what the terminal does for cc, as bytes for a byte
// stream: CR, then LFs or a form feed; nothing for Prompt and for the
// mode-setting codes %100-%103.
func (cc CarriageControl) Movement() []byte {
	c := cc.Code()
	switch {
	case c == 0o320 || (c >= 0o100 && c <= 0o103):
		return nil
	case c == 0o53:
		return []byte("\r")
	case c == 0o60:
		return []byte("\r\n\n")
	case c == 0o55:
		return []byte("\r\n\n\n")
	case c == 0o61 || c == 0o300:
		return []byte("\r\f")
	case c >= 0o200 && c <= 0o277:
		b := []byte("\r")
		for range int(c - 0o200) {
			b = append(b, '\n')
		}
		return b
	}
	return []byte("\r\n")
}

// Frame returns data with its movement before or after it, as a byte
// stream shows the record.
func (cc CarriageControl) Frame(data []byte) []byte {
	mv := cc.Movement()
	out := make([]byte, 0, len(data)+len(mv))
	if cc.Prespace() {
		out = append(append(out, mv...), data...)
	} else {
		out = append(append(out, data...), mv...)
	}
	return out
}

func (cc CarriageControl) String() string {
	s := fmt.Sprintf("%%%o", cc.Code())
	if cc.Prespace() {
		s += " prespace"
	}
	return s
}
