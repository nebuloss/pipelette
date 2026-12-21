// Package vtscreen is a small terminal for tests: it applies what a
// server sends to a grid of characters, so a test checks what the user
// would see rather than the bytes that drew it. It knows the ECMA-48
// subset pipelette's ANSI profiles use (cursor position, erase in
// display and line, SGR reverse, underline and faint), the DEC line-drawing set
// (ESC ( 0, ESC ( B, SO and SI), and, for telnet, strips IAC commands.
// Other sequences are cut by vtparse and ignored.
package vtscreen

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/nebuloss/pipelette/internal/charset"
	"github.com/nebuloss/pipelette/internal/term/vtparse"
)

// Options sets up a screen.
type Options struct {
	Cols, Rows int // 80x24 when zero
	// Telnet strips telnet commands (RFC 854: IAC and its option
	// negotiation) and turns IAC IAC into the byte 0xff.
	Telnet bool
	// Charset is the session's character set by name (internal/charset);
	// empty is UTF-8.
	Charset string
}

// Cell is one position on the screen.
type Cell struct {
	R         rune
	Reverse   bool
	Underline bool
	// Faint: SGR 2, which the web terminal's own notes use (an SSH host
	// key, an exit status), so a test tells them from the host's text.
	Faint bool
	// Gen is the write that last changed the cell (see Screen.Gen).
	Gen int
}

// Screen is the terminal's state.
type Screen struct {
	cols, rows int
	cells      []Cell
	row, col   int
	reverse    bool
	underline  bool
	faint      bool
	line       bool // the DEC line-drawing set is in use
	g0line     bool // G0 is the line-drawing set (ESC ( 0)
	shifted    bool // SO: G1, which is the line-drawing set
	set        *charset.Set
	telnet     bool
	pending    []byte
	gen        int
	bells      int
}

// New returns a blank screen.
func New(o Options) *Screen {
	s := &Screen{cols: o.Cols, rows: o.Rows, telnet: o.Telnet}
	if s.cols <= 0 {
		s.cols = 80
	}
	if s.rows <= 0 {
		s.rows = 24
	}
	if o.Charset != "" {
		if set, ok := charset.Lookup(o.Charset); ok && !set.UTF8() {
			s.set = set
		}
	}
	s.cells = make([]Cell, s.cols*s.rows)
	s.erase(0, len(s.cells))
	return s
}

// Gen counts the writes so far: a cell whose Gen is above an earlier
// value was written since.
func (s *Screen) Gen() int { return s.gen }

// Bells counts BEL characters received.
func (s *Screen) Bells() int { return s.bells }

// Cursor is the cursor position.
func (s *Screen) Cursor() (row, col int) { return s.row, s.col }

// At is the cell at a position.
func (s *Screen) At(row, col int) Cell { return s.cells[row*s.cols+col] }

// Row is a row's text.
func (s *Screen) Row(row int) string {
	var b strings.Builder
	for _, c := range s.cells[row*s.cols : (row+1)*s.cols] {
		b.WriteRune(c.R)
	}
	return b.String()
}

// String is the whole screen, one line per row.
func (s *Screen) String() string {
	rows := make([]string, s.rows)
	for r := range rows {
		rows[r] = strings.TrimRight(s.Row(r), " ")
	}
	return strings.Join(rows, "\n")
}

// Find looks for text on one row, written after gen: at least one of
// its cells has a later Gen. It returns where, and the latest Gen of the
// match, the point a following Find starts from (so texts are found in
// the order they were written, as in a byte stream).
func (s *Screen) Find(text string, gen int) (row, col, last int, ok bool) {
	n := utf8.RuneCountInString(text)
	for r := 0; r < s.rows; r++ {
		line := []rune(s.Row(r))
		for c := 0; c+n <= len(line); c++ {
			if string(line[c:c+n]) != text {
				continue
			}
			last := 0
			for i := c; i < c+n; i++ {
				last = max(last, s.cells[r*s.cols+i].Gen)
			}
			if last > gen {
				return r, c, last, true
			}
		}
	}
	return -1, -1, 0, false
}

// Write applies bytes. It never fails.
func (s *Screen) Write(p []byte) (int, error) {
	b := append(s.pending, p...)
	s.pending = nil
	for len(b) > 0 {
		n := s.step(b)
		if n == 0 {
			s.pending = append([]byte(nil), b...)
			break
		}
		b = b[n:]
	}
	return len(p), nil
}

// step applies one unit at the start of b: a telnet command, a control
// sequence, a control character or a character. 0 means b is incomplete.
func (s *Screen) step(b []byte) int {
	c := b[0]
	switch {
	case s.telnet && c == 0xff:
		return s.iac(b)
	case c == 0x1b:
		n, kind := vtparse.Split(b)
		if kind == vtparse.Incomplete {
			return 0
		}
		s.sequence(b[:n], kind)
		return n
	case c < 0x20 || c == 0x7f:
		s.control(c)
		return 1
	}
	if s.set != nil {
		r, ok := s.set.Rune(c)
		if !ok {
			r = '?'
		}
		s.print(r)
		return 1
	}
	if !utf8.FullRune(b) {
		return 0
	}
	r, n := utf8.DecodeRune(b)
	s.print(r)
	return n
}

// iac strips a telnet command (RFC 854, RFC 855 for SB ... IAC SE).
func (s *Screen) iac(b []byte) int {
	if len(b) < 2 {
		return 0
	}
	switch b[1] {
	case 0xff: // IAC IAC: the data byte 255
		if s.set != nil {
			if r, ok := s.set.Rune(0xff); ok {
				s.print(r)
			}
		}
		return 2
	case 0xfb, 0xfc, 0xfd, 0xfe: // WILL WONT DO DONT option
		if len(b) < 3 {
			return 0
		}
		return 3
	case 0xfa: // SB ... IAC SE
		for i := 2; i+1 < len(b); i++ {
			if b[i] == 0xff && b[i+1] == 0xf0 {
				return i + 2
			}
		}
		return 0
	}
	return 2
}

func (s *Screen) control(c byte) {
	switch c {
	case '\r':
		s.col = 0
	case '\n':
		s.lineFeed()
	case '\b':
		if s.col > 0 {
			s.col--
		}
	case '\a':
		s.bells++
	case 0x0e: // SO
		s.shifted = true
	case 0x0f: // SI
		s.shifted = false
	}
	s.line = s.shifted || s.g0line // SO selects G1, the line-drawing set
}

func (s *Screen) lineFeed() {
	if s.row < s.rows-1 {
		s.row++
		return
	}
	copy(s.cells, s.cells[s.cols:])
	s.erase((s.rows-1)*s.cols, len(s.cells))
}

func (s *Screen) sequence(seq []byte, kind vtparse.Kind) {
	switch kind {
	case vtparse.Escape:
		switch string(seq) {
		case "\x1b(0":
			s.g0line = true
		case "\x1b(B", "\x1b(A":
			s.g0line = false
		case "\x1bc":
			set, gen, bells := s.set, s.gen, s.bells
			*s = *New(Options{Cols: s.cols, Rows: s.rows, Telnet: s.telnet})
			s.set, s.gen, s.bells = set, gen+1, bells
			s.erase(0, len(s.cells))
		}
		s.line = s.shifted || s.g0line // SO selects G1, the line-drawing set
	case vtparse.CSI:
		s.csi(seq[2:len(seq)-1], seq[len(seq)-1])
	}
}

func (s *Screen) csi(params []byte, final byte) {
	if len(params) > 0 && (params[0] == '?' || params[0] == '>' || params[0] == '=') {
		return // private modes
	}
	var ps []int
	for _, f := range strings.Split(string(params), ";") {
		n, _ := strconv.Atoi(f)
		ps = append(ps, n)
	}
	arg := func(i, def int) int {
		if i < len(ps) && ps[i] > 0 {
			return ps[i]
		}
		return def
	}
	switch final {
	case 'H', 'f':
		s.row = min(max(arg(0, 1)-1, 0), s.rows-1)
		s.col = min(max(arg(1, 1)-1, 0), s.cols-1)
	case 'A':
		s.row = max(s.row-arg(0, 1), 0)
	case 'B':
		s.row = min(s.row+arg(0, 1), s.rows-1)
	case 'C':
		s.col = min(s.col+arg(0, 1), s.cols-1)
	case 'D':
		s.col = max(s.col-arg(0, 1), 0)
	case 'G':
		s.col = min(max(arg(0, 1)-1, 0), s.cols-1)
	case 'd':
		s.row = min(max(arg(0, 1)-1, 0), s.rows-1)
	case 'J':
		here := s.row*s.cols + s.col
		switch ps[0] {
		case 0:
			s.erase(here, len(s.cells))
		case 1:
			s.erase(0, here+1)
		default:
			s.erase(0, len(s.cells))
		}
	case 'K':
		start := s.row * s.cols
		switch ps[0] {
		case 0:
			s.erase(start+s.col, start+s.cols)
		case 1:
			s.erase(start, start+s.col+1)
		default:
			s.erase(start, start+s.cols)
		}
	case 'm':
		for _, p := range ps {
			switch p {
			case 0:
				s.reverse, s.underline, s.faint = false, false, false
			case 2:
				s.faint = true
			case 22:
				s.faint = false
			case 4:
				s.underline = true
			case 7:
				s.reverse = true
			case 24:
				s.underline = false
			case 27:
				s.reverse = false
			}
		}
	}
}

func (s *Screen) erase(from, to int) {
	s.gen++
	for i := from; i < to && i < len(s.cells); i++ {
		s.cells[i] = Cell{R: ' ', Gen: s.gen}
	}
}

// decLine is the DEC Special Graphics set in Unicode (VT100 User Guide,
// table 3-9).
var decLine = map[rune]rune{
	'q': '─', 'x': '│', 'l': '┌', 'k': '┐', 'm': '└', 'j': '┘',
	't': '├', 'u': '┤', 'w': '┬', 'v': '┴', 'n': '┼', 'a': '▒', '`': '◆',
}

func (s *Screen) print(r rune) {
	if s.line {
		if g, ok := decLine[r]; ok {
			r = g
		}
	}
	if s.col >= s.cols {
		// Autowrap (xterm's am).
		s.col = 0
		s.lineFeed()
	}
	s.gen++
	s.cells[s.row*s.cols+s.col] = Cell{R: r, Reverse: s.reverse, Underline: s.underline, Faint: s.faint, Gen: s.gen}
	s.col++
}
