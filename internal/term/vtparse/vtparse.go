// Package vtparse finds where control sequences end in a byte stream,
// following the structure ECMA-48 (5th edition, section 5) defines and
// the DEC ANSI parser state machine (Paul Williams, "A parser for DEC's
// ANSI-compatible video terminals", vt100.net/emu/dec_ansi_parser)
// implements. It does not interpret sequences: it only cuts them, so a
// key decoder can match whole sequences, including ones it does not know.
//
// Only 7-bit forms are recognised (ESC Fe); 8-bit C1 controls are
// treated as ordinary bytes, since pipelette's terminals receive UTF-8.
package vtparse

const (
	esc = 0x1b
	can = 0x18
	sub = 0x1a
	bel = 0x07
	// MaxLen bounds a sequence; longer ones are cut, so a client cannot
	// make the decoder buffer without limit.
	MaxLen = 4096
)

// Kind classifies a sequence.
type Kind uint8

const (
	// Incomplete: more bytes are needed.
	Incomplete Kind = iota
	// Escape is ESC [intermediates] final (ECMA-48 5.3, Fe / Fp / Fs).
	Escape
	// CSI is ESC [ parameters intermediates final (ECMA-48 5.4).
	CSI
	// SS3 is ESC O and one character (ECMA-48 8.3.142), the application
	// keypad and cursor keys.
	SS3
	// String is a control string: OSC, DCS, SOS, PM or APC up to ST (or
	// BEL for OSC, as xterm accepts) (ECMA-48 5.6).
	String
	// Cancelled ended with CAN or SUB (ECMA-48 8.3.6, 8.3.148).
	Cancelled
	// TooLong was cut at MaxLen.
	TooLong
)

// Split returns the length and kind of the sequence starting at b[0],
// which must be ESC. A lone ESC followed by another ESC is an Escape of
// length 1.
func Split(b []byte) (int, Kind) {
	if len(b) == 0 || b[0] != esc {
		return 0, Incomplete
	}
	if len(b) < 2 {
		return 0, Incomplete
	}
	switch c := b[1]; {
	case c == esc:
		return 1, Escape
	case c == '[':
		return csi(b)
	case c == 'O':
		if len(b) < 3 {
			return 0, Incomplete
		}
		return 3, SS3
	case c == ']' || c == 'P' || c == 'X' || c == '^' || c == '_':
		return controlString(b, c == ']')
	case c == can || c == sub:
		return 2, Cancelled
	}
	// ESC, intermediates 0x20-0x2F, final 0x30-0x7E.
	for i := 1; i < len(b); i++ {
		c := b[i]
		switch {
		case c >= 0x20 && c <= 0x2f:
			continue
		case c >= 0x30 && c <= 0x7e:
			return i + 1, Escape
		case c == can || c == sub:
			return i + 1, Cancelled
		default:
			// A control character inside: the escape ends before it.
			return i, Escape
		}
	}
	if len(b) >= MaxLen {
		return MaxLen, TooLong
	}
	return 0, Incomplete
}

func csi(b []byte) (int, Kind) {
	for i := 2; i < len(b); i++ {
		if i >= MaxLen {
			return MaxLen, TooLong
		}
		c := b[i]
		switch {
		case c >= 0x20 && c <= 0x3f:
			continue
		case c >= 0x40 && c <= 0x7e:
			return i + 1, CSI
		case c == can || c == sub:
			return i + 1, Cancelled
		case c == esc:
			// A new sequence starts: this one was malformed.
			return i, Cancelled
		}
	}
	return 0, Incomplete
}

func controlString(b []byte, osc bool) (int, Kind) {
	for i := 2; i < len(b); i++ {
		if i >= MaxLen {
			return MaxLen, TooLong
		}
		c := b[i]
		switch {
		case osc && c == bel:
			return i + 1, String
		case c == esc:
			if i+1 >= len(b) {
				return 0, Incomplete
			}
			if b[i+1] == '\\' {
				return i + 2, String
			}
			return i, Cancelled
		case c == can || c == sub:
			return i + 1, Cancelled
		}
	}
	return 0, Incomplete
}
