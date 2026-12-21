package ibm3270

import (
	"encoding/binary"
	"fmt"
	"strings"
)

// QueryReply is one structured field of the terminal's answer to Read
// Partition Query (GA23-0059, "Query Reply").
type QueryReply struct {
	Code byte
	Data []byte // after the code
}

var queryNames = map[byte]string{
	0x80: "Summary", 0x81: "Usable Area", 0x84: "Alphanumeric Partitions", 0x85: "Character Sets",
	0x86: "Color", 0x87: "Highlighting", 0x88: "Reply Modes", 0x8A: "Field Outlining",
	0x8C: "Field Validation", 0x95: "DDM", 0x96: "Document Interchange Architecture",
	0x99: "Auxiliary Device", 0xA6: "Implicit Partition", 0xA8: "Transparency",
	0x9D: "Distributed Data Management", 0xA1: "RPQ Names", 0xB0: "Segment",
	0xB1: "Procedure", 0xB2: "Line Type", 0xB3: "Port", 0xB4: "Graphic Color",
	0xB6: "Graphic Symbol Sets", 0xA7: "Storage Pools", 0xA0: "Device Characteristics",
}

// Name names the reply.
func (q QueryReply) Name() string {
	if n, ok := queryNames[q.Code]; ok {
		return n
	}
	return fmt.Sprintf("%02X", q.Code)
}

func parseReplies(b []byte) ([]QueryReply, error) {
	var out []QueryReply
	for len(b) > 0 {
		if len(b) < 4 {
			return out, fmt.Errorf("short structured field")
		}
		n := int(binary.BigEndian.Uint16(b))
		if n == 0 {
			n = len(b) // 0: to the end of the record
		}
		if n < 4 || n > len(b) {
			return out, fmt.Errorf("structured field length %d", n)
		}
		if b[2] == 0x81 {
			out = append(out, QueryReply{Code: b[3], Data: b[4:n]})
		}
		b = b[n:]
	}
	return out, nil
}

// Caps is what the Query Replies say about the terminal.
type Caps struct {
	Replies   []string
	Color     bool
	Highlight bool
	// Default and alternate screen sizes (Implicit Partition), or the
	// usable area (Usable Area), 0 when not said.
	Rows, Cols       int
	AltRows, AltCols int
	// DFTBuffer is the file transfer buffer (DDM reply's INLIM), 0 when
	// not said.
	DFTBuffer int
}

// CapsOf reads the replies.
func CapsOf(rs []QueryReply) Caps {
	var c Caps
	for _, r := range rs {
		c.Replies = append(c.Replies, r.Name())
		switch r.Code {
		case 0x86:
			c.Color = true
		case 0x87:
			c.Highlight = true
		case 0x81:
			// Flags(2), width(2), height(2).
			if len(r.Data) >= 6 && c.Cols == 0 {
				c.Cols = int(binary.BigEndian.Uint16(r.Data[2:]))
				c.Rows = int(binary.BigEndian.Uint16(r.Data[4:]))
			}
		case 0x95:
			// DDM: flags(2), INLIM(2), OUTLIM(2)...
			if len(r.Data) >= 4 {
				c.DFTBuffer = int(binary.BigEndian.Uint16(r.Data[2:]))
			}
		case 0xA6:
			// Reserved(2), then a self-defining parameter: length 0B,
			// id 01, flags, default width, height, alternate width, height.
			d := r.Data
			if len(d) >= 13 && d[3] == 0x01 {
				c.Cols = int(binary.BigEndian.Uint16(d[5:]))
				c.Rows = int(binary.BigEndian.Uint16(d[7:]))
				c.AltCols = int(binary.BigEndian.Uint16(d[9:]))
				c.AltRows = int(binary.BigEndian.Uint16(d[11:]))
			}
		}
	}
	return c
}

func (c Caps) String() string { return strings.Join(c.Replies, ", ") }
