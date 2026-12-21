// Package canvas keeps a screen in memory and sends a terminal only what
// changed, the way curses does (doupdate: the virtual screen against the
// physical one). A full-screen application draws its whole screen on
// every change; the terminal sees the cells that differ, so nothing it
// already shows is erased and drawn again, and nothing blinks.
package canvas

import (
	"errors"
	"strings"

	"github.com/nebuloss/pipelette/internal/term/screen"
)

// Cell is one character position: a character, its attributes, and
// whether it is a DEC line-drawing letter (q horizontal, x vertical...)
// sent in the line-drawing set.
type Cell struct {
	R    rune
	A    screen.Attr
	Line bool
}

var blank = Cell{R: ' '}

// Canvas is the screen an application wants (want) and the one the
// terminal shows (have).
type Canvas struct {
	cols, rows int
	want, have []Cell
	known      bool // have is what the terminal shows
}

// New returns a canvas whose terminal contents are unknown: the first
// Flush clears the screen.
func New(cols, rows int) *Canvas {
	c := &Canvas{cols: max(cols, 1), rows: max(rows, 1)}
	c.want = make([]Cell, c.cols*c.rows)
	c.have = make([]Cell, c.cols*c.rows)
	c.Clear()
	return c
}

// Size is the canvas size.
func (c *Canvas) Size() (cols, rows int) { return c.cols, c.rows }

// Clear blanks the wanted screen. Nothing is sent until Flush.
func (c *Canvas) Clear() {
	for i := range c.want {
		c.want[i] = blank
	}
}

// Invalidate forgets what the terminal shows (another writer drew on it):
// the next Flush clears the screen and draws everything.
func (c *Canvas) Invalidate() { c.known = false }

// Put writes text at a position, clipped to the row. The last cell of
// the screen is never written: a character there scrolls some terminals.
func (c *Canvas) Put(row, col int, s string, a screen.Attr) {
	c.put(row, col, s, a, false)
}

// PutLine writes VT100 line-drawing letters, sent in the line-drawing
// set.
func (c *Canvas) PutLine(row, col int, vt string, a screen.Attr) {
	c.put(row, col, vt, a, true)
}

func (c *Canvas) put(row, col int, s string, a screen.Attr, line bool) {
	if row < 0 || row >= c.rows {
		return
	}
	for _, r := range s {
		if col >= c.cols || (row == c.rows-1 && col == c.cols-1) {
			return
		}
		if col >= 0 {
			c.want[row*c.cols+col] = Cell{R: r, A: a, Line: line && r != ' '}
		}
		col++
	}
}

// ClearRow blanks a row from col to its end.
func (c *Canvas) ClearRow(row, col int) {
	if row < 0 || row >= c.rows {
		return
	}
	for x := max(col, 0); x < c.cols; x++ {
		c.want[row*c.cols+x] = blank
	}
}

// At is the wanted cell at a position, for tests.
func (c *Canvas) At(row, col int) Cell { return c.want[row*c.cols+col] }

// Row is the wanted text of a row, for tests.
func (c *Canvas) Row(row int) string {
	var b strings.Builder
	for _, x := range c.want[row*c.cols : (row+1)*c.cols] {
		b.WriteRune(x.R)
	}
	return b.String()
}

// gap is how many unchanged cells a run of changes goes over rather than
// moving the cursor past them: a cursor address is about as long.
const gap = 4

// Flush sends the differences, leaves the cursor at (row, col) and sends
// the writer's buffer. text writes text at the cursor (the application's
// way to send characters in the session's character set); nil is
// w.Text. Errors other than screen.ErrUnsupported stop the flush.
func (c *Canvas) Flush(w screen.Writer, text func(string) error, row, col int) error {
	if text == nil {
		text = w.Text
	}
	f := flusher{w: w, text: text}
	if !c.known || c.changed()*2 > len(c.want) {
		// Unknown, or most of it changes (a new screen): clearing is
		// shorter than overwriting, and the blank cells need nothing.
		if err := f.reset(); err != nil {
			return err
		}
		if err := ignore(w.Clear()); err != nil {
			return err
		}
		for i := range c.have {
			c.have[i] = blank
		}
		c.known = true
	}
	for y := 0; y < c.rows; y++ {
		if err := c.flushRow(&f, y); err != nil {
			return err
		}
	}
	if err := f.reset(); err != nil {
		return err
	}
	if err := ignore(w.Move(row, col)); err != nil {
		return err
	}
	return w.Flush()
}

// changed counts the cells that differ.
func (c *Canvas) changed() int {
	n := 0
	for i := range c.want {
		if c.want[i] != c.have[i] {
			n++
		}
	}
	return n
}

// flushRow sends a row's runs of changed cells, each from a cursor
// address.
func (c *Canvas) flushRow(f *flusher, y int) error {
	want := c.want[y*c.cols : (y+1)*c.cols]
	have := c.have[y*c.cols : (y+1)*c.cols]
	for x := 0; x < c.cols; {
		if want[x] == have[x] {
			x++
			continue
		}
		end := x + 1 // the run is [x, end)
		for i := end; i < c.cols && i-end < gap; i++ {
			if want[i] != have[i] {
				end = i + 1
			}
		}
		if err := f.run(y, x, want[x:end]); err != nil {
			return err
		}
		copy(have[x:end], want[x:end])
		x = end
	}
	return nil
}

// flusher tracks the attributes and character set it has sent.
type flusher struct {
	w     screen.Writer
	text  func(string) error
	attr  screen.Attr
	line  bool
	ascii bool // the terminal refused the line-drawing set
}

// run sends cells from (row, col), in pieces of one attribute and set.
func (f *flusher) run(row, col int, cells []Cell) error {
	if err := ignore(f.w.Move(row, col)); err != nil {
		return err
	}
	var piece strings.Builder
	send := func() error {
		if piece.Len() == 0 {
			return nil
		}
		s := piece.String()
		piece.Reset()
		if f.line {
			return f.w.Text(s)
		}
		return f.text(s)
	}
	for _, x := range cells {
		// A space is the same in both sets (VT100 User Guide, table
		// 3-9): it does not switch.
		line := x.Line || (x.R == ' ' && f.line && x.A == f.attr)
		if x.A != f.attr || line != f.line {
			if err := send(); err != nil {
				return err
			}
			if err := f.set(x.A, line); err != nil {
				return err
			}
		}
		r := x.R
		if line && f.ascii {
			r = asciiBox(r)
		}
		piece.WriteRune(r)
	}
	if err := send(); err != nil {
		return err
	}
	// Each run ends normal, as an application's own write would: on a
	// terminal whose attributes take a cell, the next run starts clean.
	return f.reset()
}

// set selects attributes and the character set.
func (f *flusher) set(a screen.Attr, line bool) error {
	if a != f.attr {
		var err error
		if a == (screen.Attr{}) {
			err = f.w.ResetAttr()
		} else {
			err = f.w.SetAttr(a)
		}
		if err := ignore(err); err != nil {
			return err
		}
		f.attr = a
	}
	if line != f.line {
		cs := screen.ASCII
		if line {
			cs = screen.LineDrawing
		}
		err := f.w.SetCharset(cs)
		switch {
		case errors.Is(err, screen.ErrUnsupported):
			f.ascii = line
		case err != nil:
			return err
		}
		f.line = line
	}
	return nil
}

// reset goes back to normal attributes and the normal set.
func (f *flusher) reset() error {
	if f.line {
		if err := ignore(f.w.SetCharset(screen.ASCII)); err != nil {
			return err
		}
		f.line, f.ascii = false, false
	}
	if f.attr != (screen.Attr{}) {
		if err := ignore(f.w.ResetAttr()); err != nil {
			return err
		}
		f.attr = screen.Attr{}
	}
	return nil
}

// asciiBox is a line-drawing letter in ASCII, for a terminal without the
// set.
func asciiBox(r rune) rune {
	switch r {
	case 'q':
		return '-'
	case 'x':
		return '|'
	case 'l', 'k', 'm', 'j', 't', 'u', 'w', 'v', 'n':
		return '+'
	}
	return r
}

func ignore(err error) error {
	if errors.Is(err, screen.ErrUnsupported) {
		return nil
	}
	return err
}
