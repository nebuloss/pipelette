package term

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/nebuloss/pipelette/internal/term/screen"
)

// capWriter draws through a profile's capabilities.
type capWriter struct {
	p          *capProfile
	w          io.Writer
	cols, rows int
	buf        bytes.Buffer
	statics    [26]any
	charset    screen.Charset
	acs        map[rune]byte
	enacsSent  bool
}

func (p *capProfile) NewWriter(w io.Writer, cols, rows int) screen.Writer {
	cw := &capWriter{p: p, w: w, cols: cols, rows: rows}
	if acsc, ok := p.strs["acsc"]; ok {
		cw.acs = map[rune]byte{}
		for i := 0; i+1 < len(acsc); i += 2 {
			cw.acs[rune(acsc[i])] = acsc[i+1]
		}
	}
	return cw
}

func (c *capWriter) Name() string              { return c.p.info.Name }
func (c *capWriter) Size() (int, int)          { return c.cols, c.rows }
func (c *capWriter) Has(f screen.Feature) bool { return c.p.Has(f) }
func (c *capWriter) Flush() error {
	if c.buf.Len() == 0 {
		return nil
	}
	_, err := c.w.Write(c.buf.Bytes())
	c.buf.Reset()
	return err
}

// put emits a capability, parameterized, without padding.
func (c *capWriter) put(name string, params ...any) error {
	s, ok := c.p.strs[name]
	if !ok {
		return fmt.Errorf("%s: %w", name, screen.ErrUnsupported)
	}
	if strings.IndexByte(s, '%') >= 0 {
		var err error
		if s, err = Tparm(s, &c.statics, params...); err != nil {
			return err
		}
	}
	c.buf.WriteString(StripPadding(s))
	if c.buf.Len() > 32<<10 {
		return c.Flush()
	}
	return nil
}

// first emits the first capability the terminal has.
func (c *capWriter) first(names ...string) error {
	for _, n := range names {
		if _, ok := c.p.strs[n]; ok {
			return c.put(n)
		}
	}
	return fmt.Errorf("%s: %w", strings.Join(names, "/"), screen.ErrUnsupported)
}

func (c *capWriter) Clear() error      { return c.put("clear") }
func (c *capWriter) ClearToEOL() error { return c.put("el") }
func (c *capWriter) ClearToEOS() error { return c.put("ed") }

func (c *capWriter) Move(row, col int) error {
	if _, ok := c.p.strs["cup"]; ok {
		return c.put("cup", row, col)
	}
	if row == 0 && col == 0 {
		return c.put("home")
	}
	return fmt.Errorf("cup: %w", screen.ErrUnsupported)
}

func (c *capWriter) Text(s string) error {
	switch {
	case c.charset == screen.LineDrawing && c.acs != nil:
		for _, r := range s {
			if b, ok := c.acs[r]; ok {
				c.buf.WriteByte(b)
			} else {
				c.buf.WriteByte('?')
			}
		}
	case !c.p.utf8:
		// No UTF-8: ASCII only, anything else shows as '?'.
		for _, r := range s {
			if r < 0x80 && r != utf8.RuneError {
				c.buf.WriteByte(byte(r))
			} else {
				c.buf.WriteByte('?')
			}
		}
	default:
		c.buf.WriteString(s)
	}
	return nil
}

func (c *capWriter) ResetAttr() error {
	if err := c.put("sgr0"); err != nil {
		return err
	}
	// sgr0 may also switch the character set back (xterm's does).
	if c.charset == screen.LineDrawing {
		c.charset = screen.ASCII
		return c.SetCharset(screen.LineDrawing)
	}
	return nil
}

func (c *capWriter) SetAttr(a screen.Attr) error {
	if err := c.ResetAttr(); err != nil {
		return err
	}
	var unsupported []string
	for _, x := range []struct {
		on  bool
		cap string
	}{
		{a.Bold, "bold"}, {a.Dim, "dim"}, {a.Italic, "sitm"}, {a.Underline, "smul"},
		{a.Blink, "blink"}, {a.Reverse, "rev"}, {a.Invisible, "invis"}, {a.Strike, "smxx"},
	} {
		if !x.on {
			continue
		}
		if err := c.put(x.cap); err != nil {
			unsupported = append(unsupported, x.cap)
		}
	}
	if err := c.color(a.Fg, "setaf", "setf", "setrgbf"); err != nil {
		unsupported = append(unsupported, "foreground colour")
	}
	if err := c.color(a.Bg, "setab", "setb", "setrgbb"); err != nil {
		unsupported = append(unsupported, "background colour")
	}
	if len(unsupported) > 0 {
		return fmt.Errorf("%s: %w", strings.Join(unsupported, ", "), screen.ErrUnsupported)
	}
	return nil
}

func (c *capWriter) color(col screen.Color, ansi, legacy, rgb string) error {
	switch col.Kind {
	case screen.ColorDefault:
		return nil
	case screen.ColorRGB:
		if _, ok := c.p.strs[rgb]; ok {
			return c.put(rgb, int(col.R), int(col.G), int(col.B))
		}
		return screen.ErrUnsupported
	}
	if col.Index < 0 || col.Index >= c.p.entry.Number("colors") {
		return screen.ErrUnsupported
	}
	if _, ok := c.p.strs[ansi]; ok {
		return c.put(ansi, col.Index)
	}
	return c.put(legacy, col.Index)
}

func (c *capWriter) SetCharset(cs screen.Charset) error {
	var err error
	switch cs {
	case screen.LineDrawing:
		if c.acs == nil {
			return fmt.Errorf("line drawing: %w", screen.ErrUnsupported)
		}
		if !c.enacsSent {
			if _, ok := c.p.strs["enacs"]; ok {
				if err = c.put("enacs"); err != nil {
					return err
				}
			}
			c.enacsSent = true
		}
		err = c.put("smacs")
	case screen.UK:
		err = c.put("XG0UK")
	default:
		if c.charset == screen.LineDrawing {
			err = c.put("rmacs")
		}
		if c.charset == screen.UK {
			err = c.put("XG0US")
		}
	}
	if err == nil {
		c.charset = cs
	}
	return err
}

func (c *capWriter) SetLineSize(s screen.LineSize) error {
	return c.put([...]string{"XSWL", "XDWL", "XDHLT", "XDHLB"}[s])
}

func (c *capWriter) ScrollRegion(top, bottom int) error { return c.put("csr", top, bottom) }
func (c *capWriter) ResetScrollRegion() error           { return c.put("csr", 0, c.rows-1) }
func (c *capWriter) ScrollUp() error                    { return c.put("ind") }
func (c *capWriter) ScrollDown() error                  { return c.put("ri") }
func (c *capWriter) InsertLine() error                  { return c.put("il1") }
func (c *capWriter) DeleteLine() error                  { return c.put("dl1") }
func (c *capWriter) InsertChar() error                  { return c.put("ich1") }
func (c *capWriter) DeleteChar() error                  { return c.put("dch1") }
func (c *capWriter) SaveCursor() error                  { return c.put("sc") }
func (c *capWriter) RestoreCursor() error               { return c.put("rc") }
func (c *capWriter) Bell() error                        { return c.put("bel") }
func (c *capWriter) Fill() error                        { return c.put("XALN") }

func (c *capWriter) ShowCursor(visible bool) error {
	if visible {
		return c.first("cnorm", "cvvis")
	}
	return c.put("civis")
}

func (c *capWriter) Raw(name string, params ...any) error { return c.put(name, params...) }
