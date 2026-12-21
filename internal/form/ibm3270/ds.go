package ibm3270

import (
	"fmt"

	"github.com/nebuloss/pipelette/internal/ibm/ebcdic"
)

// Encode and Decode are code page 037 (package ebcdic).
var (
	Encode = ebcdic.Encode
	Decode = ebcdic.Decode
)

// The 3270 data stream (IBM GA23-0059, "3270 Information Display System
// Data Stream Programmer's Reference"): commands, orders, field
// attributes and buffer addresses.

// Commands, in their non-SNA (CCW) codes, which TN3270 uses.
const (
	CmdWrite          byte = 0xF1
	CmdEraseWrite     byte = 0xF5
	CmdEraseWriteAlt  byte = 0x7E
	CmdReadBuffer     byte = 0xF2
	CmdReadModified   byte = 0xF6
	CmdWriteStructure byte = 0xF3
)

// Orders.
const (
	OrdSF  byte = 0x1D // start field
	OrdSFE byte = 0x29 // start field extended
	OrdSBA byte = 0x11 // set buffer address
	OrdIC  byte = 0x13 // insert cursor
	OrdRA  byte = 0x3C // repeat to address
	OrdSA  byte = 0x28 // set attribute
	OrdEUA byte = 0x12 // erase unprotected to address
	OrdPT  byte = 0x05 // program tab
	OrdMF  byte = 0x2C // modify field
)

// WCC bits (write control character).
const (
	WCCReset    byte = 0x40
	WCCPrint    byte = 0x08
	WCCAlarm    byte = 0x04
	WCCRestore  byte = 0x02 // unlock the keyboard
	WCCResetMDT byte = 0x01
)

// Field attribute bits.
const (
	FAProtected byte = 0x20
	FANumeric   byte = 0x10
	FANormal    byte = 0x00
	FADetect    byte = 0x04
	FAIntense   byte = 0x08
	FAHidden    byte = 0x0C
	FAMDT       byte = 0x01
)

// Extended attribute types (SFE, SA) and their values.
const (
	XField     byte = 0xC0 // the basic field attribute
	XHighlight byte = 0x41
	XColor     byte = 0x42

	HiDefault   byte = 0x00
	HiBlink     byte = 0xF1
	HiReverse   byte = 0xF2
	HiUnderline byte = 0xF4
)

// Colours (XColor values).
var Colors = map[string]byte{
	"default": 0x00, "blue": 0xF1, "red": 0xF2, "pink": 0xF3, "green": 0xF4,
	"turquoise": 0xF5, "yellow": 0xF6, "white": 0xF7,
}

// codeTable maps six bits to the EBCDIC graphic that carries them in
// buffer addresses, WCCs and field attributes.
var codeTable = [64]byte{
	0x40, 0xC1, 0xC2, 0xC3, 0xC4, 0xC5, 0xC6, 0xC7, 0xC8, 0xC9, 0x4A, 0x4B, 0x4C, 0x4D, 0x4E, 0x4F,
	0x50, 0xD1, 0xD2, 0xD3, 0xD4, 0xD5, 0xD6, 0xD7, 0xD8, 0xD9, 0x5A, 0x5B, 0x5C, 0x5D, 0x5E, 0x5F,
	0x60, 0x61, 0xE2, 0xE3, 0xE4, 0xE5, 0xE6, 0xE7, 0xE8, 0xE9, 0x6A, 0x6B, 0x6C, 0x6D, 0x6E, 0x6F,
	0xF0, 0xF1, 0xF2, 0xF3, 0xF4, 0xF5, 0xF6, 0xF7, 0xF8, 0xF9, 0x7A, 0x7B, 0x7C, 0x7D, 0x7E, 0x7F,
}

// Six encodes six bits as a graphic.
func Six(v byte) byte { return codeTable[v&0x3F] }

// EncodeAddr encodes a buffer address: 12-bit (two graphics) below 4096,
// 14-bit binary above.
func EncodeAddr(a int) [2]byte {
	if a < 4096 {
		return [2]byte{Six(byte(a >> 6)), Six(byte(a))}
	}
	return [2]byte{byte(a>>8) & 0x3F, byte(a)}
}

// DecodeAddr decodes a 12-bit or 14-bit address (the top two bits of the
// first byte say which: 00 is 14-bit).
func DecodeAddr(b0, b1 byte) int {
	if b0&0xC0 == 0 {
		return int(b0&0x3F)<<8 | int(b1)
	}
	return int(b0&0x3F)<<6 | int(b1&0x3F)
}

// Stream builds an outbound record.
type Stream struct {
	b    []byte
	cols int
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
	return Encode(t)
}

// NewStream starts a record with a write command and its WCC.
func NewStream(cmd, wcc byte, cols int) *Stream {
	return &Stream{b: []byte{cmd, Six(wcc)}, cols: cols}
}

// At sets the buffer address to row, col (from 0).
func (s *Stream) At(row, col int) *Stream {
	a := EncodeAddr(row*s.cols + col)
	s.b = append(s.b, OrdSBA, a[0], a[1])
	return s
}

// Field starts a field with a basic attribute.
func (s *Stream) Field(attr byte) *Stream {
	s.b = append(s.b, OrdSF, Six(attr))
	return s
}

// FieldExt starts a field with extended attributes: the basic attribute
// plus (type, value) pairs.
func (s *Stream) FieldExt(attr byte, pairs ...byte) *Stream {
	if len(pairs)%2 != 0 {
		panic("ibm3270: FieldExt pairs")
	}
	s.b = append(s.b, OrdSFE, byte(1+len(pairs)/2), XField, Six(attr))
	s.b = append(s.b, pairs...)
	return s
}

// SetAttr sets a character attribute for what follows (SA).
func (s *Stream) SetAttr(typ, value byte) *Stream {
	s.b = append(s.b, OrdSA, typ, value)
	return s
}

// Text writes text, in EBCDIC.
func (s *Stream) Text(t string) *Stream {
	s.b = append(s.b, s.encode(t)...)
	return s
}

// Order writes order bytes as they are (the NL order, 0x15, of a 3287
// in LU 3).
func (s *Stream) Order(b ...byte) *Stream {
	s.b = append(s.b, b...)
	return s
}

// Cursor puts the cursor at the current address.
func (s *Stream) Cursor() *Stream {
	s.b = append(s.b, OrdIC)
	return s
}

// RepeatTo fills with ch (a character) up to row, col (exclusive).
func (s *Stream) RepeatTo(row, col int, ch rune) *Stream {
	a := EncodeAddr(row*s.cols + col)
	s.b = append(s.b, OrdRA, a[0], a[1], s.encode(string(ch))[0])
	return s
}

// Bytes is the record.
func (s *Stream) Bytes() []byte { return s.b }

// ReadPartitionQuery asks the terminal for its Query Replies (WSF, Read
// Partition, partition FF, Query).
func ReadPartitionQuery() []byte {
	return []byte{CmdWriteStructure, 0x00, 0x05, 0x01, 0xFF, 0x02}
}

// AIDs: what a key sends.
var aidNames = map[byte]string{
	0x60: "no AID", 0x7D: "ENTER", 0x6D: "CLEAR", 0x6C: "PA1", 0x6E: "PA2", 0x6B: "PA3",
	0xF0: "SYSREQ", 0x88: "structured field", 0x7E: "light pen", 0xE6: "magnetic reader",
	0xF1: "PF1", 0xF2: "PF2", 0xF3: "PF3", 0xF4: "PF4", 0xF5: "PF5", 0xF6: "PF6",
	0xF7: "PF7", 0xF8: "PF8", 0xF9: "PF9", 0x7A: "PF10", 0x7B: "PF11", 0x7C: "PF12",
	0xC1: "PF13", 0xC2: "PF14", 0xC3: "PF15", 0xC4: "PF16", 0xC5: "PF17", 0xC6: "PF18",
	0xC7: "PF19", 0xC8: "PF20", 0xC9: "PF21", 0x4A: "PF22", 0x4B: "PF23", 0x4C: "PF24",
}

// AID values the application acts on.
const (
	AIDEnter byte = 0x7D
	AIDClear byte = 0x6D
	AIDPF3   byte = 0xF3
	AIDPF12  byte = 0x7C
	AIDQuery byte = 0x88
	AIDPA1   byte = 0x6C
	AIDPA2   byte = 0x6E
	AIDPA3   byte = 0x6B
)

// AIDName names an AID byte.
func AIDName(a byte) string {
	if n, ok := aidNames[a]; ok {
		return n
	}
	return fmt.Sprintf("AID %02X", a)
}

// FieldData is one modified field read back: its address (the first
// data position) and its contents.
type FieldData struct {
	Addr int
	Text string
}

// Input is an inbound record (Read Modified, or the answer to a key).
type Input struct {
	AID    byte
	Cursor int // -1 for short reads (PA keys, CLEAR)
	Fields []FieldData
	// Replies are the Query Replies of an AID 0x88 record.
	Replies []QueryReply
}

// ParseInput reads an inbound record, its text in code page 037.
func ParseInput(rec []byte) (Input, error) { return ParseInputIn(rec, nil) }

// ParseInputIn reads an inbound record, its text in page (nil: 037).
func ParseInputIn(rec []byte, page *ebcdic.Page) (Input, error) {
	decode := Decode
	if page != nil {
		decode = page.Decode
	}
	if len(rec) == 0 {
		return Input{}, fmt.Errorf("empty record")
	}
	in := Input{AID: rec[0], Cursor: -1}
	if in.AID == AIDQuery {
		r, err := parseReplies(rec[1:])
		in.Replies = r
		return in, err
	}
	if len(rec) < 3 {
		// Short read: PA keys and CLEAR send the AID only.
		return in, nil
	}
	in.Cursor = DecodeAddr(rec[1], rec[2])
	rest := rec[3:]
	for len(rest) > 0 {
		if rest[0] != OrdSBA || len(rest) < 3 {
			return in, fmt.Errorf("unexpected byte %02X in the fields read back", rest[0])
		}
		addr := DecodeAddr(rest[1], rest[2])
		rest = rest[3:]
		end := 0
		for end < len(rest) && rest[end] != OrdSBA {
			end++
		}
		in.Fields = append(in.Fields, FieldData{Addr: addr, Text: decode(rest[:end])})
		rest = rest[end:]
	}
	return in, nil
}
