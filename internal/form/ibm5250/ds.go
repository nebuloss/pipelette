package ibm5250

import (
	"encoding/binary"
	"fmt"

	"github.com/nebuloss/pipelette/internal/ibm/ebcdic"
)

// The 5250 data stream (IBM SA21-9247, "5250 Functions Reference") in
// the records of RFC 1205: each record has a GDS header (length, record
// type 12A0, a variable header with flags and an opcode) before the data.

// Record opcodes (RFC 1205 section 3).
const (
	OpNoOp      byte = 0x00
	OpInvite    byte = 0x01
	OpOutput    byte = 0x02
	OpPutGet    byte = 0x03
	OpSave      byte = 0x04
	OpRestore   byte = 0x05
	OpReadImmed byte = 0x06
	OpReadScr   byte = 0x08
	OpCancel    byte = 0x0A
	OpMsgOn     byte = 0x0B
	OpMsgOff    byte = 0x0C
)

// Header flags (first flag byte).
const (
	FlagERR byte = 0x80
	FlagATN byte = 0x40 // the Attention key
	FlagSRQ byte = 0x04 // System Request
	FlagTRQ byte = 0x02 // Test Request
	FlagHLP byte = 0x01 // Help in error state
)

// GDSType is the record type of every 5250 record.
const GDSType = 0x12A0

// Commands follow ESC (0x04).
const (
	esc                byte = 0x04
	CmdClearUnit       byte = 0x40
	CmdClearUnitAlt    byte = 0x20
	CmdClearFmtTable   byte = 0x50
	CmdWriteToDisplay  byte = 0x11
	CmdWriteErrorCode  byte = 0x21
	CmdReadInputFields byte = 0x42
	CmdReadMDTFields   byte = 0x52
	CmdReadImmediate   byte = 0x72
	CmdWriteStructured byte = 0xF3
)

// Orders inside Write To Display.
const (
	OrdSOH byte = 0x01 // start of header
	OrdRA  byte = 0x02 // repeat to address
	OrdEA  byte = 0x03 // erase to address
	OrdTD  byte = 0x10 // transparent data
	OrdSBA byte = 0x11 // set buffer address (row, column from 1)
	OrdWEA byte = 0x12 // write extended attribute
	OrdIC  byte = 0x13 // insert cursor
	OrdMC  byte = 0x14 // move cursor
	OrdSF  byte = 0x1D // start of field
)

// Display attributes: 0x20 green; +1 reverse, +4 underline, 7 hidden.
const (
	AttrGreen     byte = 0x20
	AttrWhite     byte = 0x22
	AttrRed       byte = 0x28
	AttrRedBlink  byte = 0x2A
	AttrTurquoise byte = 0x30
	AttrYellow    byte = 0x32
	AttrPink      byte = 0x38
	AttrBlue      byte = 0x3A
	AttrHidden    byte = 0x27
	AttrReverse   byte = 0x01
	AttrUnderline byte = 0x04
)

// Field format word bits.
const (
	FFWInput   uint16 = 0x4000
	FFWBypass  uint16 = 0x2000
	FFWMDT     uint16 = 0x0800
	FFWNumeric uint16 = 0x0300 // numeric only
)

// Record wraps data in a GDS header.
func Record(op, flags byte, data []byte) []byte {
	b := make([]byte, 10, 10+len(data))
	binary.BigEndian.PutUint16(b, uint16(10+len(data)))
	binary.BigEndian.PutUint16(b[2:], GDSType)
	b[6] = 4 // variable header length
	b[7] = flags
	b[9] = op
	return append(b, data...)
}

// Header is a received record's header.
type Header struct {
	Flags byte
	Op    byte
}

// Unwrap checks a record's GDS header and returns it and the data.
func Unwrap(rec []byte) (Header, []byte, error) {
	if len(rec) < 10 {
		return Header{}, nil, fmt.Errorf("record of %d bytes", len(rec))
	}
	if n := int(binary.BigEndian.Uint16(rec)); n != len(rec) {
		return Header{}, nil, fmt.Errorf("record length %d, %d received", n, len(rec))
	}
	if binary.BigEndian.Uint16(rec[2:]) != GDSType {
		return Header{}, nil, fmt.Errorf("record type %04X", binary.BigEndian.Uint16(rec[2:]))
	}
	vl := int(rec[6])
	if vl < 4 || 6+vl > len(rec) {
		return Header{}, nil, fmt.Errorf("variable header length %d", vl)
	}
	return Header{Flags: rec[7], Op: rec[9]}, rec[6+vl:], nil
}

// Stream builds the data of an outbound record.
type Stream struct {
	b    []byte
	page *ebcdic.Page // nil: code page 037
}

// In sets the code page of the text written after it.
func (s *Stream) In(p *ebcdic.Page) *Stream {
	s.page = p
	return s
}

func (s *Stream) encode(t string) []byte {
	if s.page != nil {
		return s.page.Encode(t)
	}
	return ebcdic.Encode(t)
}

// Clear clears the screen at its default size (24x80) or, alt, at the
// alternate one (27x132).
func (s *Stream) Clear(alt bool) *Stream {
	if alt {
		s.b = append(s.b, esc, CmdClearUnitAlt, 0x00)
	} else {
		s.b = append(s.b, esc, CmdClearUnit)
	}
	return s
}

// Write starts Write To Display with its control characters, and a
// start of header saying where error messages go.
func (s *Stream) Write(cc1, cc2 byte, errorRow int) *Stream {
	s.b = append(s.b, esc, CmdWriteToDisplay, cc1, cc2, OrdSOH, 7, 0, 0, 0, byte(errorRow), 0, 0, 0)
	return s
}

// At sets the address (row and column from 0).
func (s *Stream) At(row, col int) *Stream {
	s.b = append(s.b, OrdSBA, byte(row+1), byte(col+1))
	return s
}

// Attr writes a display attribute (it takes a cell).
func (s *Stream) Attr(a byte) *Stream {
	s.b = append(s.b, a)
	return s
}

// Field starts an input field: the attribute at the current address, the
// field after it.
func (s *Stream) Field(ffw uint16, attr byte, n int) *Stream {
	s.b = append(s.b, OrdSF, byte(ffw>>8), byte(ffw), attr, byte(n>>8), byte(n))
	return s
}

// Text writes text in EBCDIC.
func (s *Stream) Text(t string) *Stream {
	s.b = append(s.b, s.encode(t)...)
	return s
}

// Cursor puts the cursor at row, col (from 0) once the keyboard unlocks.
func (s *Stream) Cursor(row, col int) *Stream {
	s.b = append(s.b, OrdIC, byte(row+1), byte(col+1))
	return s
}

// RepeatTo repeats ch up to row, col (from 0), included.
func (s *Stream) RepeatTo(row, col int, ch rune) *Stream {
	s.b = append(s.b, OrdRA, byte(row+1), byte(col+1), s.encode(string(ch))[0])
	return s
}

// ReadMDT asks for the modified fields after the next AID key.
func (s *Stream) ReadMDT() *Stream {
	s.b = append(s.b, esc, CmdReadMDTFields, 0x00, 0x00)
	return s
}

// Bytes is the data.
func (s *Stream) Bytes() []byte { return s.b }

// Query is Write Structured Field, 5250 Query.
func Query() []byte { return []byte{esc, CmdWriteStructured, 0x00, 0x05, 0xD9, 0x70, 0x00} }

// AIDs.
var aidNames = map[byte]string{
	0xF1: "Enter", 0xBD: "Clear", 0xF3: "Help", 0xF4: "Roll Down", 0xF5: "Roll Up",
	0xF6: "Print", 0xF8: "Record Backspace", 0x3F: "Auto Enter", 0x88: "structured field",
	0x31: "F1", 0x32: "F2", 0x33: "F3", 0x34: "F4", 0x35: "F5", 0x36: "F6",
	0x37: "F7", 0x38: "F8", 0x39: "F9", 0x3A: "F10", 0x3B: "F11", 0x3C: "F12",
	0xB1: "F13", 0xB2: "F14", 0xB3: "F15", 0xB4: "F16", 0xB5: "F17", 0xB6: "F18",
	0xB7: "F19", 0xB8: "F20", 0xB9: "F21", 0xBA: "F22", 0xBB: "F23", 0xBC: "F24",
}

// AIDs the application acts on.
const (
	AIDEnter byte = 0xF1
	AIDF3    byte = 0x33
	AIDF12   byte = 0x3C
	AIDQuery byte = 0x88
)

// AIDName names an AID byte.
func AIDName(a byte) string {
	if n, ok := aidNames[a]; ok {
		return n
	}
	return fmt.Sprintf("AID %02X", a)
}

// FieldData is a field read back: its first data cell (from 0) and text.
type FieldData struct {
	Row, Col int
	Text     string
}

// Input is an inbound record's data: the cursor, the AID, the fields.
type Input struct {
	Row, Col int // cursor, from 0
	AID      byte
	Fields   []FieldData
	// Device and Model from a query reply ("3477", "FC").
	Device, Model string
}

// ParseInput reads an inbound record's data, its text in code page 037.
func ParseInput(d []byte) (Input, error) { return ParseInputIn(d, nil) }

// ParseInputIn reads an inbound record's data, its text in page (nil:
// 037). The query reply's device type and model are invariant
// characters, the same in every page.
func ParseInputIn(d []byte, page *ebcdic.Page) (Input, error) {
	decode := ebcdic.Decode
	if page != nil {
		decode = page.Decode
	}
	if len(d) < 3 {
		return Input{}, fmt.Errorf("input of %d bytes", len(d))
	}
	in := Input{Row: int(d[0]) - 1, Col: int(d[1]) - 1, AID: d[2]}
	rest := d[3:]
	if in.AID == AIDQuery {
		// Length(2) D9 70 80, controller class(2), code level(3),
		// reserved(16), device kind(1), type(4), model(3)...
		if len(rest) >= 34 && rest[2] == 0xD9 && rest[3] == 0x70 {
			in.Device = ebcdic.Decode(rest[27:31])
			in.Model = ebcdic.Decode(rest[31:34])
		}
		return in, nil
	}
	for len(rest) > 0 {
		if rest[0] != OrdSBA || len(rest) < 3 {
			return in, fmt.Errorf("unexpected byte %02X in the fields read back", rest[0])
		}
		f := FieldData{Row: int(rest[1]) - 1, Col: int(rest[2]) - 1}
		rest = rest[3:]
		end := 0
		for end < len(rest) && rest[end] != OrdSBA {
			end++
		}
		f.Text = decode(rest[:end])
		in.Fields = append(in.Fields, f)
		rest = rest[end:]
	}
	return in, nil
}
