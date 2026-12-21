package term

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/nebuloss/pipelette/internal/charset"
	"github.com/nebuloss/pipelette/internal/term/screen"
)

// charsetWriter is a writer whose text is translated below into a
// character set of the host's (a session: package charset). A terminal
// type without UTF-8 then gets the characters of that set, not only
// ASCII.
type charsetWriter interface{ Charset() *charset.Set }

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
	// cookie is set for a terminal whose attributes take a screen cell
	// (terminfo xmc, "magic cookie"); attrOn tells whether a cookie
	// other than "normal" is in force, so a reset with nothing to
	// reset does not cost a cell.
	cookie bool
	attrOn bool
}

func (p *capProfile) NewWriter(w io.Writer, cols, rows int) screen.Writer {
	cw := &capWriter{p: p, w: w, cols: cols, rows: rows, cookie: p.entry.Number("xmc") > 0}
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

// Flush sends what was drawn, followed by the profile's XEOM string when
// it has one: block-mode terminals keep their keyboard locked until the
// host ends its message.
func (c *capWriter) Flush() error {
	if c.buf.Len() == 0 {
		return nil
	}
	if eom, ok := c.p.strs["XEOM"]; ok {
		c.buf.WriteString(eom)
	}
	return c.flush()
}

func (c *capWriter) flush() error {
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
		return c.flush()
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

func (c *capWriter) Clear() error {
	if c.cookie {
		// The cookies went with the screen.
		c.attrOn = false
	}
	return c.put("clear")
}
func (c *capWriter) ClearToEOL() error { return c.put("el") }
func (c *capWriter) ClearToEOS() error { return c.put("ed") }

func (c *capWriter) Move(row, col int) error {
	var err error
	switch _, ok := c.p.strs["cup"]; {
	case ok:
		err = c.put("cup", row, col)
	case row == 0 && col == 0:
		err = c.put("home")
	default:
		return fmt.Errorf("cup: %w", screen.ErrUnsupported)
	}
	if err != nil {
		return err
	}
	return c.reshift()
}

// reshift selects the line-drawing set again on a terminal where it
// lasts only to the end of the line or the next attribute change (the
// XACSL extra: HP 2392A Reference Manual, 4-24 and B-1).
func (c *capWriter) reshift() error {
	if _, ok := c.p.strs["XACSL"]; ok && c.charset == screen.LineDrawing {
		return c.put("smacs")
	}
	return nil
}

func (c *capWriter) Text(s string) error {
	switch {
	case c.charset == screen.LineDrawing && c.acs != nil:
		for _, r := range s {
			if b, ok := c.acs[r]; ok {
				c.buf.WriteByte(b)
			} else if r == ' ' {
				// The DEC Special Graphics set leaves the space a
				// space (VT100 User Guide, table 3-9): a frame's
				// inside is blank, not unknown.
				c.buf.WriteByte(' ')
			} else {
				c.buf.WriteByte('?')
			}
		}
	case !c.p.utf8 && c.eightBit():
		// The session sends a single-byte set: it turns the characters
		// it lacks into '?'.
		c.buf.WriteString(s)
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

// eightBit reports whether the writer's text goes out in a single-byte
// character set.
func (c *capWriter) eightBit() bool {
	cw, ok := c.w.(charsetWriter)
	return ok && cw.Charset() != nil && !cw.Charset().UTF8()
}

func (c *capWriter) ResetAttr() error {
	if c.cookie && !c.attrOn {
		// Nothing to end, and a "normal" cookie would take a cell.
		return nil
	}
	if err := c.put("sgr0"); err != nil {
		return err
	}
	c.attrOn = false
	return c.keepCharset()
}

// keepCharset sends smacs again after a capability that may have switched
// the character set back (xterm's sgr0 does).
func (c *capWriter) keepCharset() error {
	if c.charset == screen.LineDrawing {
		c.charset = screen.ASCII
		return c.SetCharset(screen.LineDrawing)
	}
	return nil
}

// sgrParams are the attributes in the order of the sgr capability's
// parameters (terminfo(5), "Highlighting, Underlining, and Visible
// Bells"): standout, underline, reverse, blink, dim, bold, invisible.
var sgrParams = []struct {
	cap   string
	param int
	on    func(screen.Attr) bool
}{
	{"smul", 2, func(a screen.Attr) bool { return a.Underline }},
	{"rev", 3, func(a screen.Attr) bool { return a.Reverse }},
	{"blink", 4, func(a screen.Attr) bool { return a.Blink }},
	{"dim", 5, func(a screen.Attr) bool { return a.Dim }},
	{"bold", 6, func(a screen.Attr) bool { return a.Bold }},
	{"invis", 7, func(a screen.Attr) bool { return a.Invisible }},
}

// SetAttr sets the attributes. One attribute goes out as sgr0 and its own
// capability. Several go out as one sgr when the terminal has it, since
// separate capabilities need not combine (a TeleVideo-style ESC G n
// replaces the previous one). On a terminal whose attributes take a cell
// (xmc), sgr is always used, without a reset first, so a change costs one
// cell; the text after it shifts right by that cell, as on the terminal.
func (c *capWriter) SetAttr(a screen.Attr) error {
	var params [9]any
	for i := range params {
		params[i] = 0
	}
	var unsupported []string
	n := 0
	for _, x := range sgrParams {
		if !x.on(a) {
			continue
		}
		if !c.p.has(x.cap) {
			unsupported = append(unsupported, x.cap)
			continue
		}
		params[x.param-1] = 1
		n++
	}
	_, hasSGR := c.p.strs["sgr"]
	switch {
	case n == 0 && c.cookie:
		if err := c.ResetAttr(); err != nil {
			return err
		}
	case hasSGR && (n > 1 || c.cookie):
		if c.charset == screen.LineDrawing {
			params[8] = 1
		}
		if err := c.put("sgr", params[:]...); err != nil {
			return err
		}
		c.attrOn = true
		if err := c.keepCharset(); err != nil {
			return err
		}
	default:
		if err := c.ResetAttr(); err != nil {
			return err
		}
		for _, x := range sgrParams {
			if params[x.param-1] == 1 {
				if err := c.put(x.cap); err != nil {
					return err
				}
				c.attrOn = true
			}
		}
		if n > 0 {
			if err := c.reshift(); err != nil {
				return err
			}
		}
	}
	for _, x := range []struct {
		on  bool
		cap string
	}{{a.Italic, "sitm"}, {a.Strike, "smxx"}} {
		if !x.on {
			continue
		}
		if err := c.put(x.cap); err != nil {
			unsupported = append(unsupported, x.cap)
		} else {
			c.attrOn = true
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
