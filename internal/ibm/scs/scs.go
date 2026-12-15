// Package scs writes and reads SNA Character String (SCS), the printer
// data stream of 3270 (LU 1) and 5250 printer sessions (IBM GA27-3832,
// "SNA Character String Reference"): EBCDIC text (code page 037) with
// one-byte controls (NL, CR, FF...), Presentation Position (34) and the
// 2B family of commands with a count byte.
package scs

import (
	"fmt"
	"strings"

	"github.com/nebuloss/pipelette/internal/ibm/ebcdic"
)

// One-byte controls.
const (
	NUL  byte = 0x00 // null, ignored
	HT   byte = 0x05 // horizontal tab
	CR   byte = 0x0D // carriage return
	FF   byte = 0x0C // form feed: end of page
	NL   byte = 0x15 // new line: CR and LF
	LF   byte = 0x25 // line feed
	TRN  byte = 0x35 // transparent: a count, then bytes printed as they are
	ATRN byte = 0x03 // ASCII transparent: the same, the bytes in ASCII
	PP   byte = 0x34 // presentation position, then a function and a value
	CSP  byte = 0x2B // the 2B commands: a class, a count, the parameters
)

// Presentation Position functions.
const (
	AHPP byte = 0xC0 // absolute horizontal (column from 1)
	AVPP byte = 0xC4 // absolute vertical (line from 1)
	RDPP byte = 0x4C // relative down
	RRPP byte = 0xC8 // relative right
)

// Writer builds an SCS stream.
type Writer struct{ b []byte }

// Text writes text in EBCDIC; what code page 037 lacks becomes '?'.
func (w *Writer) Text(s string) *Writer {
	w.b = append(w.b, ebcdic.Encode(s)...)
	return w
}

// Raw writes bytes as they are (EBCDIC graphics or controls).
func (w *Writer) Raw(b ...byte) *Writer {
	w.b = append(w.b, b...)
	return w
}

// NL ends the line: the next one, column 1.
func (w *Writer) NL() *Writer { return w.Raw(NL) }

// CR goes back to column 1 of the line.
func (w *Writer) CR() *Writer { return w.Raw(CR) }

// FF ends the page.
func (w *Writer) FF() *Writer { return w.Raw(FF) }

// Line goes to line n (from 1) of the page, the column kept
// (Absolute Vertical Presentation Position).
func (w *Writer) Line(n int) *Writer { return w.Raw(PP, AVPP, byte(n)) }

// Column goes to column n (from 1) of the line (Absolute Horizontal
// Presentation Position).
func (w *Writer) Column(n int) *Writer { return w.Raw(PP, AHPP, byte(n)) }

// cmd writes a 2B command: its class, the count (itself included) and
// the parameters.
func (w *Writer) cmd(class byte, params ...byte) *Writer {
	w.b = append(w.b, CSP, class, byte(1+len(params)))
	w.b = append(w.b, params...)
	return w
}

// HorizontalFormat sets the line's last print position, in characters
// (Set Horizontal Format, 2B C1).
func (w *Writer) HorizontalFormat(width int) *Writer { return w.cmd(0xC1, byte(width)) }

// VerticalFormat sets the page's last line (Set Vertical Format, 2B C2).
func (w *Writer) VerticalFormat(lines int) *Writer { return w.cmd(0xC2, byte(lines)) }

// LineDensity sets the line spacing in 1/72 inch: 12 is 6 lines an inch
// (Set Line Density, 2B C6).
func (w *Writer) LineDensity(d int) *Writer { return w.cmd(0xC6, byte(d)) }

// GraphicErrorAction sets what an unprintable character does (Set
// Graphic Error Action, 2B C8): 40 01, print a blank and go on, as IBM i
// sends it.
func (w *Writer) GraphicErrorAction() *Writer { return w.cmd(0xC8, 0x40, 0x01) }

// d2 writes a 2B D2 command: count (itself and the function included),
// function, parameters.
func (w *Writer) d2(fn byte, params ...byte) *Writer {
	w.b = append(w.b, CSP, 0xD2, byte(2+len(params)), fn)
	w.b = append(w.b, params...)
	return w
}

// InitialConditions resets the printer to its defaults (Set Initial
// Conditions, 2B D2 03 45 01).
func (w *Writer) InitialConditions() *Writer { return w.d2(0x45, 0x01) }

// CharacterDistance sets the characters an inch: 10, 12 or 15 (Set
// Character Distance, 2B D2 04 29).
func (w *Writer) CharacterDistance(cpi int) *Writer { return w.d2(0x29, 0x00, byte(cpi)) }

// Bytes is the stream.
func (w *Writer) Bytes() []byte { return w.b }

// Decode renders an SCS stream as text, as a line printer would print
// it: a line ends with "\n", a page with "\f"; AHPP and AVPP become
// spaces and empty lines; CR returns to column 1, later text printing
// over the line. The 2B commands and the controls without a text
// meaning are skipped.
func Decode(b []byte) (string, error) {
	var out strings.Builder
	var line []rune
	col, row := 0, 1 // col from 0, row from 1
	flush := func() {
		out.WriteString(strings.TrimRight(string(line), " "))
		line, col = line[:0], 0
	}
	put := func(r rune) {
		for len(line) <= col {
			line = append(line, ' ')
		}
		line[col] = r
		col++
	}
	for i := 0; i < len(b); i++ {
		x := b[i]
		need := func(n int) error {
			if i+n >= len(b) {
				return fmt.Errorf("scs: %02X at %d cut short", x, i)
			}
			return nil
		}
		switch x {
		case NUL:
		case NL:
			flush()
			out.WriteByte('\n')
			row++
		case LF:
			c := col
			flush()
			out.WriteByte('\n')
			row++
			col = c
		case CR:
			col = 0
		case FF:
			flush()
			out.WriteByte('\f')
			row = 1
		case HT:
			put(' ')
			for col%8 != 0 {
				put(' ')
			}
		case TRN, ATRN:
			if err := need(1); err != nil {
				return "", err
			}
			n := int(b[i+1])
			if err := need(1 + n); err != nil {
				return "", err
			}
			data := b[i+2 : i+2+n]
			if x == TRN {
				// Device data; shown as EBCDIC text.
				data = []byte(ebcdic.Decode(data))
			}
			for _, r := range string(data) {
				put(r)
			}
			i += 1 + n
		case PP:
			if err := need(2); err != nil {
				return "", err
			}
			fn, n := b[i+1], int(b[i+2])
			i += 2
			switch fn {
			case AHPP:
				// Columns count from 1: AHPP 0 is column 1 too.
				if n-1 < col {
					col = max(n-1, 0)
				}
				for col < n-1 {
					put(' ')
				}
			case RRPP:
				for ; n > 0; n-- {
					put(' ')
				}
			case AVPP, RDPP:
				to := n
				if fn == RDPP {
					to = row + n
				}
				c := col
				if to < row {
					flush()
					out.WriteByte('\f')
					row = 1
				}
				if to > row {
					flush()
				}
				for ; row < to; row++ {
					out.WriteByte('\n')
				}
				col = c
			default:
				return "", fmt.Errorf("scs: presentation position %02X", fn)
			}
		case CSP:
			// 2B, a class, then a count including itself.
			if err := need(2); err != nil {
				return "", err
			}
			n := int(b[i+2])
			if n < 1 {
				return "", fmt.Errorf("scs: 2B %02X with count 0", b[i+1])
			}
			if err := need(1 + n); err != nil {
				return "", err
			}
			i += 1 + n
		default:
			if x < 0x40 {
				continue // a control with no text meaning
			}
			put([]rune(ebcdic.Decode([]byte{x}))[0])
		}
	}
	flush()
	return out.String(), nil
}
