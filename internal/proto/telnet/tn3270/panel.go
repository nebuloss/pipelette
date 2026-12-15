package tn3270

import (
	"embed"

	"github.com/nebuloss/pipelette/internal/proto/telnet/blockpanel"
)

// The 3270 panels and messages (blockpanel's format).
//
//go:embed res/panels
var panelFS embed.FS

var set = blockpanel.MustLoad(panelFS, "res/panels")

func msg(key string, args ...string) string { return set.Msg(key, args...) }

// field is an input field as rendered: where its data starts, its
// length and name.
type field struct {
	Name string
	Addr int
	Len  int
}

// Screen is what a panel renders on.
type Screen struct {
	Rows, Cols int
	Ext        bool // extended attributes (colour, highlighting) can be used
	Alt        bool // Erase/Write Alternate
}

var highlights = map[string]byte{"blink": HiBlink, "reverse": HiReverse, "underline": HiUnderline}

// basic is the 3270 field attribute of a panel attribute.
func basic(a *blockpanel.Attr) byte {
	var b byte
	switch {
	case a.Hidden:
		b = FAHidden
	case a.High:
		b = FAIntense
	}
	if !a.Input {
		b |= FAProtected
	}
	if a.Numeric {
		b |= FANumeric
	}
	if a.MDT {
		b |= FAMDT
	}
	return b
}

// render lays a panel out in the 3270 data stream.
func render(p *blockpanel.Panel, sc Screen, vars map[string]string) ([]byte, []field, error) {
	pieces, err := p.Layout(sc.Rows, sc.Cols, vars)
	if err != nil {
		return nil, nil, err
	}
	cmd := CmdEraseWrite
	if sc.Alt {
		cmd = CmdEraseWriteAlt
	}
	s := NewStream(cmd, WCCReset|WCCRestore|WCCResetMDT, sc.Cols)
	var fields []field
	cursorAt := -1
	for _, x := range pieces {
		s.At(x.Row, x.Col)
		if a := x.Attr; a != nil {
			if sc.Ext && (a.Color != "" || a.Highlight != "") {
				var pairs []byte
				if a.Color != "" {
					pairs = append(pairs, XColor, Colors[a.Color])
				}
				if a.Highlight != "" {
					pairs = append(pairs, XHighlight, highlights[a.Highlight])
				}
				s.FieldExt(basic(a), pairs...)
			} else {
				s.Field(basic(a))
			}
			if a.Input {
				f := field{Name: x.Field, Addr: x.Row*sc.Cols + x.Col + 1, Len: x.Len}
				fields = append(fields, f)
				if f.Name == p.Cursor || (p.Cursor == "" && cursorAt < 0) {
					cursorAt = f.Addr
				}
			}
		}
		if x.Text != "" {
			s.Text(x.Text)
		}
	}
	if cursorAt >= 0 {
		s.At(cursorAt/sc.Cols, cursorAt%sc.Cols).Cursor()
	}
	return s.Bytes(), fields, nil
}

// values maps what was read back to the field names.
func values(in Input, fields []field) map[string]string {
	out := map[string]string{}
	for _, d := range in.Fields {
		for _, f := range fields {
			if d.Addr == f.Addr {
				out[f.Name] = d.Text
			}
		}
	}
	return out
}
