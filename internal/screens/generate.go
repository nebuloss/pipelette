package screens

import (
	"encoding/json"
	"fmt"
	"io/fs"

	cset "github.com/nebuloss/pipelette/internal/charset"
	"github.com/nebuloss/pipelette/internal/pattern"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/term/screen"
)

// genCtx is what a generator gets: where to start and its arguments.
type genCtx struct {
	w        screen.Writer
	row, col int
	args     json.RawMessage
	s        *Screen
	note     func(string, error) error
	// cs is the host's character set.
	cs *cset.Set
}

type generator struct {
	check func(args json.RawMessage) error
	run   func(g *genCtx) error
}

// decodeArgs decodes arguments strictly into v (which holds defaults).
func decodeArgs(raw json.RawMessage, v any) error { return plugin.DecodeOptions(raw, v) }

func checker[T any](defaults func() T) func(json.RawMessage) error {
	return func(raw json.RawMessage) error {
		v := defaults()
		return decodeArgs(raw, &v)
	}
}

// Generators produce content that would be tedious as data: palettes,
// gradients, tables. They take their labels from text resources.
var generators = map[string]generator{
	"palette": {check: checker(paletteDefaults), run: genPalette},
	"cube256": {run: genCube},
	"ramp":    {check: checker(rampDefaults), run: genRamp},
	"acs":     {run: genACS},
	"box":     {run: genBox},
	"ruler":   {run: genRuler},
	"chargen": {run: genChargen},
	"labels":  {check: checker(labelsDefaults), run: genLabels},
	// The character set screen (charset.go).
	"charset_table":  {run: genCharsetTable},
	"charset_sample": {run: genCharsetSample},
	"line_modes":     {run: genLineModes},
}

type labelsArgs struct {
	// Labels are the texts of the soft keys, f1 first.
	Labels []string `json:"labels"`
}

func labelsDefaults() labelsArgs { return labelsArgs{} }

// genLabels programs the soft key labels (terminfo pln) and shows them
// (smln).
func genLabels(g *genCtx) error {
	a := labelsDefaults()
	_ = decodeArgs(g.args, &a)
	for i, l := range a.Labels {
		if err := g.note("soft key labels", g.w.Raw("pln", i+1, l)); err != nil {
			return err
		}
	}
	return g.note("soft key labels", g.w.Raw("smln"))
}

type paletteArgs struct {
	From       int  `json:"from"`
	Count      int  `json:"count"`
	PerRow     int  `json:"per_row"`
	Background bool `json:"background"`
}

func paletteDefaults() paletteArgs { return paletteArgs{From: 0, Count: 16, PerRow: 8} }

func (g *genCtx) move(r, c int) error { return g.note("cursor movement", g.w.Move(r, c)) }

func genPalette(g *genCtx) error {
	a := paletteDefaults()
	_ = decodeArgs(g.args, &a)
	for i := 0; i < a.Count; i++ {
		idx := a.From + i
		if i%a.PerRow == 0 {
			if err := g.move(g.row+i/a.PerRow, g.col); err != nil {
				return err
			}
		}
		attr := screen.Attr{Fg: screen.Indexed(idx)}
		if a.Background {
			attr = screen.Attr{Bg: screen.Indexed(idx)}
		}
		if err := g.note(fmt.Sprintf("colour %d", idx), g.w.SetAttr(attr)); err != nil {
			return err
		}
		if err := g.w.Text(fmt.Sprintf(" %3d ", idx)); err != nil {
			return err
		}
		if err := g.note("attribute reset", g.w.ResetAttr()); err != nil {
			return err
		}
	}
	return nil
}

// genCube draws the 6x6x6 colour cube (16-231) and the grey ramp
// (232-255) of the xterm 256-colour palette, two columns per colour.
func genCube(g *genCtx) error {
	for r := 0; r < 6; r++ {
		if err := g.move(g.row+r, g.col); err != nil {
			return err
		}
		for c := 0; c < 36; c++ {
			idx := 16 + r*36 + c
			if err := g.note("256 colours", g.w.SetAttr(screen.Attr{Bg: screen.Indexed(idx)})); err != nil {
				return err
			}
			if err := g.w.Text("  "); err != nil {
				return err
			}
		}
		if err := g.note("attribute reset", g.w.ResetAttr()); err != nil {
			return err
		}
	}
	if err := g.move(g.row+7, g.col); err != nil {
		return err
	}
	for idx := 232; idx < 256; idx++ {
		if err := g.note("256 colours", g.w.SetAttr(screen.Attr{Bg: screen.Indexed(idx)})); err != nil {
			return err
		}
		if err := g.w.Text("   "); err != nil {
			return err
		}
	}
	return g.note("attribute reset", g.w.ResetAttr())
}

type rampArgs struct {
	Width int `json:"width"`
}

func rampDefaults() rampArgs { return rampArgs{Width: 64} }

// genRamp draws red, green, blue and grey gradients in direct colour.
func genRamp(g *genCtx) error {
	a := rampDefaults()
	_ = decodeArgs(g.args, &a)
	cols, _ := g.w.Size()
	width := min(a.Width, cols-g.col)
	for line, mask := range [][3]bool{{true, false, false}, {false, true, false}, {false, false, true}, {true, true, true}} {
		if err := g.move(g.row+line, g.col); err != nil {
			return err
		}
		for x := 0; x < width; x++ {
			v := uint8(x * 255 / max(1, width-1))
			c := screen.RGB(pick(mask[0], v), pick(mask[1], v), pick(mask[2], v))
			if err := g.note("direct colour", g.w.SetAttr(screen.Attr{Bg: c})); err != nil {
				return err
			}
			if err := g.w.Text(" "); err != nil {
				return err
			}
		}
		if err := g.note("attribute reset", g.w.ResetAttr()); err != nil {
			return err
		}
	}
	return nil
}

func pick(on bool, v uint8) uint8 {
	if on {
		return v
	}
	return 0
}

// acsNames are the VT100 Special Graphics characters with their names,
// from text/acs.json.
type acsEntry struct {
	Char string `json:"char"`
	Name string `json:"name"`
}

func loadACS(s *Screen) ([]acsEntry, error) {
	raw, err := fs.ReadFile(s.texts, "acs.json")
	if err != nil {
		return nil, err
	}
	var list []acsEntry
	return list, json.Unmarshal(raw, &list)
}

// genACS lists the line-drawing characters: the letter sent, the glyph
// drawn in the line-drawing set, and its name.
func genACS(g *genCtx) error {
	list, err := loadACS(g.s)
	if err != nil {
		return err
	}
	_, rows := g.w.Size()
	perCol := max(1, rows-g.row-2)
	for i, e := range list {
		r, c := g.row+i%perCol, g.col+(i/perCol)*40
		if err := g.move(r, c); err != nil {
			return err
		}
		if err := g.w.Text(e.Char + "  "); err != nil {
			return err
		}
		if err := g.note("line drawing", g.w.SetCharset(screen.LineDrawing)); err != nil {
			return err
		}
		if err := g.w.Text(e.Char); err != nil {
			return err
		}
		if err := g.note("line drawing", g.w.SetCharset(screen.ASCII)); err != nil {
			return err
		}
		if err := g.w.Text("  " + e.Name); err != nil {
			return err
		}
	}
	return nil
}

// genBox draws a frame around the whole screen with line drawing.
func genBox(g *genCtx) error {
	cols, rows := g.w.Size()
	if err := g.note("line drawing", g.w.SetCharset(screen.LineDrawing)); err != nil {
		return err
	}
	line := func(r int, left, mid, right string) error {
		if err := g.move(r, 0); err != nil {
			return err
		}
		s := left
		for i := 0; i < cols-2; i++ {
			s += mid
		}
		return g.w.Text(s + right)
	}
	if err := line(0, "l", "q", "k"); err != nil {
		return err
	}
	for r := 1; r < rows-1; r++ {
		if err := g.move(r, 0); err != nil {
			return err
		}
		if err := g.w.Text("x"); err != nil {
			return err
		}
		if err := g.move(r, cols-1); err != nil {
			return err
		}
		if err := g.w.Text("x"); err != nil {
			return err
		}
	}
	// The last cell is left out: writing it would scroll a terminal
	// without the xenl ("eat newline") glitch.
	if err := g.move(rows-1, 0); err != nil {
		return err
	}
	bottom := "m"
	for i := 0; i < cols-2; i++ {
		bottom += "q"
	}
	if err := g.w.Text(bottom); err != nil {
		return err
	}
	return g.note("line drawing", g.w.SetCharset(screen.ASCII))
}

// genRuler numbers columns along the top two rows and rows down the
// left, to check the size the terminal reported.
func genRuler(g *genCtx) error {
	cols, rows := g.w.Size()
	var tens, units []byte
	for c := 1; c <= cols; c++ {
		units = append(units, byte('0'+c%10))
		if c%10 == 0 {
			tens = append(tens, byte('0'+(c/10)%10))
		} else {
			tens = append(tens, ' ')
		}
	}
	if err := g.move(g.row, 0); err != nil {
		return err
	}
	if err := g.w.Text(string(tens)); err != nil {
		return err
	}
	if err := g.move(g.row+1, 0); err != nil {
		return err
	}
	if err := g.w.Text(string(units)); err != nil {
		return err
	}
	for r := g.row + 2; r < rows-1; r++ {
		if err := g.move(r, 0); err != nil {
			return err
		}
		if err := g.w.Text(fmt.Sprintf("%d", r+1)); err != nil {
			return err
		}
	}
	return nil
}

// genChargen fills the rest of the screen with the RFC 864 pattern.
func genChargen(g *genCtx) error {
	cols, rows := g.w.Size()
	for r := g.row; r < rows-1; r++ {
		if err := g.move(r, g.col); err != nil {
			return err
		}
		line := pattern.ChargenLine(nil, r-g.row)
		line = line[:min(len(line)-2, cols-g.col)]
		if err := g.w.Text(string(line)); err != nil {
			return err
		}
	}
	return nil
}
