package ibm5250

import (
	"embed"
	"github.com/nebuloss/pipelette/internal/ibm/ebcdic"

	"github.com/nebuloss/pipelette/internal/catalog"
	"github.com/nebuloss/pipelette/internal/form"
)

// The 5250 display's messages; the panels are the forms application's.
//
//go:embed res/text
var textFS embed.FS

var cat = catalog.MustLoad(textFS, "res/text/*.txt")

func msg(key string, args ...string) string { return cat.Msg(key, args...) }

type field struct {
	Name     string
	Row, Col int // first data cell
	Len      int
}

var colours = map[string]byte{
	"green": AttrGreen, "white": AttrWhite, "red": AttrRed, "turquoise": AttrTurquoise,
	"yellow": AttrYellow, "pink": AttrPink, "blue": AttrBlue,
}

// attr is the 5250 display attribute of a panel attribute.
func attr(a *form.Attr) byte {
	if a.Hidden {
		return AttrHidden
	}
	b := AttrGreen
	if c, ok := colours[a.Color]; ok {
		b = c
	} else if a.High {
		b = AttrWhite
	}
	switch a.Highlight {
	case "reverse":
		b |= AttrReverse
	case "underline":
		b |= AttrUnderline
	case "blink":
		// Only red blinks on a 5250.
		b = AttrRedBlink
	}
	return b
}

func ffw(a *form.Attr) uint16 {
	w := FFWInput
	if a.Numeric {
		w |= FFWNumeric
	}
	if a.MDT {
		w |= FFWMDT
	}
	return w
}

// render writes a laid out screen as a Put/Get record's data: clear,
// write, read.
func render(p *form.Screen, rows, cols int, page *ebcdic.Page) ([]byte, []field) {
	s := (&Stream{}).In(page).Clear(cols > 80).Write(0x00, 0x00, rows)
	var fields []field
	cur := -1
	for _, x := range p.Pieces {
		s.At(x.Row, x.Col)
		if a := x.Attr; a != nil {
			if a.Input {
				s.Field(ffw(a), attr(a), x.Len)
				f := field{Name: x.Field, Row: x.Row, Col: x.Col + 1, Len: x.Len}
				fields = append(fields, f)
				if f.Name == p.Cursor || (p.Cursor == "" && cur < 0) {
					cur = len(fields) - 1
				}
			} else {
				s.Attr(attr(a))
			}
		}
		if x.Text != "" {
			s.Text(x.Text)
		}
	}
	if cur < 0 && len(fields) > 0 {
		cur = 0
	}
	if cur >= 0 {
		s.Cursor(fields[cur].Row, fields[cur].Col)
	}
	return s.ReadMDT().Bytes(), fields
}

func values(in Input, fields []field) map[string]string {
	out := map[string]string{}
	for _, d := range in.Fields {
		for _, f := range fields {
			if d.Row == f.Row && d.Col == f.Col {
				out[f.Name] = d.Text
			}
		}
	}
	return out
}
