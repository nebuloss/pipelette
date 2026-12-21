package ibm3270

import (
	"embed"
	"github.com/nebuloss/pipelette/internal/ibm/ebcdic"

	"github.com/nebuloss/pipelette/internal/catalog"
	"github.com/nebuloss/pipelette/internal/form"
)

// The 3270 terminal's messages; the panels are the forms application's.
//
//go:embed res/text
var textFS embed.FS

var cat = catalog.MustLoad(textFS, "res/text/*.txt")

func msg(key string, args ...string) string { return cat.Msg(key, args...) }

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
func basic(a *form.Attr) byte {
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

// render writes a laid out screen in the 3270 data stream.
func render(p *form.Screen, sc Screen, page *ebcdic.Page) ([]byte, []field) {
	cmd := CmdEraseWrite
	if sc.Alt {
		cmd = CmdEraseWriteAlt
	}
	s := NewStream(cmd, WCCReset|WCCRestore|WCCResetMDT, sc.Cols).In(page)
	var fields []field
	cursorAt := -1
	for _, x := range p.Pieces {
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
	if cursorAt < 0 && len(fields) > 0 {
		cursorAt = fields[0].Addr
	}
	if cursorAt >= 0 {
		s.At(cursorAt/sc.Cols, cursorAt%sc.Cols).Cursor()
	}
	return s.Bytes(), fields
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
