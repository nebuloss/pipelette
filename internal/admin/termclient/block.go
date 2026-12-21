package termclient

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nebuloss/pipelette/internal/form"
	"github.com/nebuloss/pipelette/internal/form/charmode"
	"github.com/nebuloss/pipelette/internal/form/fieldedit"
	"github.com/nebuloss/pipelette/internal/ibm/ebcdic"
	"github.com/nebuloss/pipelette/internal/term"
	"github.com/nebuloss/pipelette/internal/term/canvas"
	"github.com/nebuloss/pipelette/internal/term/screen"
)

// oia is the operator information line's texts (res/oia.json).
var oia struct {
	System    string `json:"system"`
	Insert    string `json:"insert"`
	Locked    string `json:"locked"`
	NoField   string `json:"no_field"`
	NotInPage string `json:"not_in_page"`
	Protected string `json:"protected"`
	NoKey     string `json:"no_key"`
	Startup   string `json:"startup"`
}

//go:embed res/oia.json
var oiaJSON []byte

func init() {
	if err := json.Unmarshal(oiaJSON, &oia); err != nil || oia.Locked == "" || oia.Startup == "" {
		panic(fmt.Sprintf("termclient: res/oia.json: %v", err))
	}
}

// The admin terminal as an IBM 3270 or 5250 display: the browser's
// xterm.js is a character terminal, so the client keeps the block-mode
// screen itself (characters, the host's fields), edits the input fields
// locally as the real terminal does (fieldedit), and draws the screen on
// xterm.js through a canvas, which sends only what changed. A key that
// is an AID (ENTER, PF, PA, CLEAR...) goes to the host with the
// modified fields, in the data stream of the terminal's family
// (tn3270.go, tn5250.go); the keyboard is then locked until the host
// writes again.

// IBM terminal families.
const (
	family3270 = "3270"
	family5250 = "5250"
)

var (
	re3270 = regexp.MustCompile(`^IBM-(327[89]-[2-5](-E)?|DYNAMIC)$`)
	re5250 = regexp.MustCompile(`^IBM-(5555-[BC]01|5555-G0[12]|3477-F[CG]|3486-BA|3487-H[ACG]|3180-2|3179-2|3196-A1|5292-2|5291-1|5251-11)$`)
)

// IBMFamily is the block-mode family a terminal type belongs to: "3270",
// "5250", or "" for a character terminal.
func IBMFamily(termType string) string {
	t := strings.ToUpper(strings.TrimSpace(termType))
	switch {
	case re3270.MatchString(t):
		return family3270
	case re5250.MatchString(t):
		return family5250
	}
	return ""
}

// The colours of the 3270 (GA23-0059, colour identifications F1 to F7),
// which the 5250's map onto; 0 is the field's default.
const (
	colDefault = iota
	colBlue
	colRed
	colPink
	colGreen
	colTurquoise
	colYellow
	colWhite
)

// xterm 256-colour indexes for them, bright enough on a dark
// background (as x3270's defaults are).
var colIndex = [...]int{colBlue: 75, colRed: 203, colPink: 213, colGreen: 83, colTurquoise: 87, colYellow: 227, colWhite: 231}

// Highlighting bits.
const (
	hlReverse uint8 = 1 << iota
	hlUnderline
	hlBlink
)

// bcell is a character position.
type bcell struct {
	r     rune  // 0 is a null: shown blank, not sent
	fa    bool  // a field attribute: shown blank
	color uint8 // the character's own colour (3270 SA order), 0 none
	hl    uint8 // its own highlighting
}

// bfield is a field of the host's screen.
type bfield struct {
	attr       int // the attribute's cell; -1 for a field without one
	start, len int // the first data cell, the length (it may wrap)
	prot       bool
	numeric    bool
	hidden     bool
	bright     bool
	mdt        bool // modified data tag, as the host set it
	color      uint8
	hl         uint8
}

// blockScreen is the terminal's screen.
type blockScreen struct {
	rows, cols int
	cells      []bcell
	fields     []bfield // in address order
	cursor     int
	form       *fieldedit.Form
	locked     bool   // the keyboard waits for the host
	msg        string // the operator information line's message
	name       string // the terminal, shown on the information line
}

func newBlockScreen(rows, cols int, name string) *blockScreen {
	s := &blockScreen{rows: rows, cols: cols, name: name, locked: true}
	s.cells = make([]bcell, rows*cols)
	return s
}

// size is the number of cells.
func (s *blockScreen) size() int { return s.rows * s.cols }

// resize changes the screen size (an Erase/Write Alternate, a 5250 Clear
// Unit Alternate) and clears it.
func (s *blockScreen) resize(rows, cols int) {
	if rows != s.rows || cols != s.cols {
		s.rows, s.cols = rows, cols
		s.cells = make([]bcell, rows*cols)
	}
	s.clear()
}

// clear blanks the screen: nulls, no fields, the cursor home.
func (s *blockScreen) clear() {
	for i := range s.cells {
		s.cells[i] = bcell{}
	}
	s.fields, s.cursor, s.form = nil, 0, nil
}

// fieldAt is the field holding address a, or nil.
func (s *blockScreen) fieldAt(a int) *bfield {
	for i := range s.fields {
		f := &s.fields[i]
		if f.len > 0 && (a-f.start+s.size())%s.size() < f.len {
			return f
		}
	}
	return nil
}

func (s *blockScreen) name4(f *bfield) string { return strconv.Itoa(f.start) }

// edit starts local editing after the host wrote: the unprotected
// fields, with what they hold, the cursor in the field it is in (or the
// first one).
func (s *blockScreen) edit() {
	var fields []fieldedit.Field
	values := map[string]string{}
	cursor, off := "", 0
	for i := range s.fields {
		f := &s.fields[i]
		if f.prot || f.len <= 0 {
			continue
		}
		name := s.name4(f)
		fields = append(fields, fieldedit.Field{Name: name, Row: f.start / s.cols, Col: f.start % s.cols,
			Len: f.len, Hidden: f.hidden, Numeric: f.numeric, MDT: f.mdt})
		var v []rune
		for j := 0; j < f.len; j++ {
			v = append(v, s.cells[(f.start+j)%s.size()].r)
		}
		// Nulls are not data: those at the end go, inner ones become
		// blanks (fieldedit holds text).
		end := len(v)
		for end > 0 && v[end-1] == 0 {
			end--
		}
		for j := range v[:end] {
			if v[j] == 0 {
				v[j] = ' '
			}
		}
		values[name] = string(v[:end])
		if d := (s.cursor - f.start + s.size()) % s.size(); cursor == "" && d < f.len {
			cursor, off = name, d
		}
	}
	if len(fields) == 0 {
		s.form = nil
		return
	}
	s.form = fieldedit.New(fields, values, cursor)
	// The cursor where the host left it in its field.
	for ; off > 0; off-- {
		s.form.Do(fieldedit.Right)
	}
}

// commit writes the edited fields back into the cells, so a host write
// that keeps the screen (a Write, a Write To Display) finds them.
func (s *blockScreen) commit() {
	if s.form == nil {
		return
	}
	for _, x := range s.form.Fields() {
		start := x.Row*s.cols + x.Col
		v := []rune(x.Value())
		for j := 0; j < x.Len; j++ {
			c := &s.cells[(start+j)%s.size()]
			c.r = 0
			if j < len(v) {
				c.r = v[j]
			}
		}
	}
}

// cursorAddr is the cursor's address: in the field edited, or where the
// host put it.
func (s *blockScreen) cursorAddr() int {
	if s.form != nil {
		if r, c, ok := s.form.Cursor(); ok {
			return (r*s.cols + c) % s.size()
		}
	}
	return s.cursor
}

// modified are the fields a read sends: changed by the operator or
// tagged by the host, with their text (nulls dropped).
type modField struct {
	start int
	text  string
}

func (s *blockScreen) modified() []modField {
	if s.form == nil {
		return nil
	}
	var out []modField
	for _, x := range s.form.Fields() {
		if x.Modified || x.MDT {
			out = append(out, modField{start: x.Row*s.cols + x.Col, text: x.Value()})
		}
	}
	return out
}

// draw puts the screen on the canvas and returns where the cursor goes.
func (s *blockScreen) draw(cv *canvas.Canvas) (row, col int) {
	cv.Clear()
	cols, rows := cv.Size()
	for a := 0; a < s.size(); a++ {
		r, c := a/s.cols, a%s.cols
		if r >= rows || c >= cols {
			continue
		}
		cell := s.cells[a]
		f := s.fieldAt(a)
		attr := screen.Attr{}
		color, hl := uint8(0), uint8(0)
		hidden := false
		if f != nil {
			color, hl, hidden = f.color, f.hl, f.hidden
			if f.bright {
				attr.Bold = true
			}
			if color == colDefault {
				// The 3279's base colours (GA23-0059, "Base color").
				switch {
				case f.prot && f.bright:
					color = colWhite
				case f.prot:
					color = colBlue
				case f.bright:
					color = colRed
				default:
					color = colGreen
				}
			}
		} else if color == colDefault {
			color = colGreen
		}
		if cell.color != 0 {
			color = cell.color
		}
		if cell.hl != 0 {
			hl = cell.hl
		}
		ch := cell.r
		if ch == 0 || cell.fa || hidden || ch < ' ' {
			ch = ' '
		}
		attr.Fg = screen.Indexed(colIndex[color])
		attr.Reverse = hl&hlReverse != 0
		attr.Underline = hl&hlUnderline != 0
		attr.Blink = hl&hlBlink != 0
		if cell.fa {
			attr = screen.Attr{}
		}
		cv.Put(r, c, string(ch), attr)
	}
	// The fields being edited show their text.
	if s.form != nil {
		for _, x := range s.form.Fields() {
			start := x.Row*s.cols + x.Col
			text := []rune(x.Text(' '))
			for j, ch := range text {
				a := (start + j) % s.size()
				r, c := a/s.cols, a%s.cols
				if r >= rows || c >= cols {
					continue
				}
				attr := cv.At(r, c).A
				cv.Put(r, c, string(ch), attr)
			}
		}
	}
	// The operator information line, under the screen when it fits.
	if s.rows < rows {
		info := " " + s.name
		if s.locked {
			info += "   " + oia.System
		}
		if s.form != nil && s.form.Inserting() {
			info += "   " + oia.Insert
		}
		if s.msg != "" {
			info += "   " + s.msg
		}
		a := s.cursorAddr()
		pos := fmt.Sprintf("%03d/%03d ", a/s.cols+1, a%s.cols+1)
		info = pad(info, max(cols-len(pos), 0)) + pos
		cv.Put(s.rows, 0, info, screen.Attr{Reverse: true})
	} else if s.msg != "" {
		cv.Put(rows-1, 0, s.msg, screen.Attr{Reverse: true})
	}
	a := s.cursorAddr()
	return min(a/s.cols, rows-1), min(a%s.cols, cols-1)
}

func pad(s string, n int) string {
	r := []rune(s)
	if len(r) >= n {
		return string(r[:n])
	}
	return s + strings.Repeat(" ", n-len(r))
}

// blockHost is a family's data stream.
type blockHost interface {
	// record handles one record from the host: it changes the screen.
	record(rec []byte) error
	// aid is the record a key sends, built from the screen; nil when the
	// key sends nothing (a key the family lacks).
	aid(k form.Key) []byte
}

// telnetRecords is the telnet client of a block-mode terminal: BINARY
// and EOR both ways (RFC 856, RFC 885), the terminal type (RFC 1091),
// records ended by IAC EOR with IAC doubled; a family adds options
// (TN3270E, NEW-ENVIRON) through will and sub.
type telnetRecords struct {
	conn     net.Conn
	termType string
	mu       sync.Mutex
	us, them map[byte]bool
	// will says whether the client agrees to do an option the server
	// asks for besides BINARY, EOR, TTYPE and SGA.
	will func(opt byte) bool
	// sub handles a subnegotiation other than TTYPE.
	sub func(opt byte, data []byte) error
	// records, and text sent before record mode (a host that refused
	// the terminal), go to the caller.
	recs chan []byte
	text chan []byte
}

const (
	optBinary = 0
	optEOR    = 25
	tEOR      = 239
)

func newTelnetRecords(conn net.Conn, termType string) *telnetRecords {
	return &telnetRecords{conn: conn, termType: termType, us: map[byte]bool{}, them: map[byte]bool{},
		recs: make(chan []byte, 16), text: make(chan []byte, 16)}
}

func (c *telnetRecords) write(b []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err := c.conn.Write(b)
	return err
}

// sendRecord sends a record: IAC doubled, IAC EOR at the end.
func (c *telnetRecords) sendRecord(rec []byte) error {
	out := make([]byte, 0, len(rec)+8)
	for _, x := range rec {
		out = append(out, x)
		if x == tIAC {
			out = append(out, tIAC)
		}
	}
	return c.write(append(out, tIAC, tEOR))
}

// sendSub sends IAC SB opt data IAC SE, IAC doubled.
func (c *telnetRecords) sendSub(opt byte, data []byte) error {
	out := []byte{tIAC, tSB, opt}
	for _, x := range data {
		out = append(out, x)
		if x == tIAC {
			out = append(out, tIAC)
		}
	}
	return c.write(append(out, tIAC, tSE))
}

// recordMode reports whether records are on: EOR both ways.
func (c *telnetRecords) recordMode() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.us[optEOR] && c.them[optEOR]
}

// read parses the server's stream until it ends; it closes recs.
func (c *telnetRecords) read() error {
	defer close(c.recs)
	defer close(c.text)
	r := bufio.NewReader(c.conn)
	var data []byte
	for {
		b, err := r.ReadByte()
		if err != nil {
			return err
		}
		if b != tIAC {
			data = append(data, b)
			if !c.recordMode() && r.Buffered() == 0 {
				c.text <- data
				data = nil
			}
			continue
		}
		cmd, err := r.ReadByte()
		if err != nil {
			return err
		}
		switch cmd {
		case tIAC:
			data = append(data, tIAC)
		case tEOR:
			c.recs <- data
			data = nil
		case tDO, tDONT, tWILL, tWONT:
			opt, err := r.ReadByte()
			if err != nil {
				return err
			}
			if err := c.negotiate(cmd, opt); err != nil {
				return err
			}
		case tSB:
			sub, err := readSub(r)
			if err != nil {
				return err
			}
			if len(sub) == 0 {
				continue
			}
			if sub[0] == optTType && len(sub) >= 2 && sub[1] == ttypeSEND {
				if err := c.sendSub(optTType, append([]byte{ttypeIS}, c.termType...)); err != nil {
					return err
				}
				continue
			}
			if c.sub != nil {
				if err := c.sub(sub[0], sub[1:]); err != nil {
					return err
				}
			}
		}
	}
}

func (c *telnetRecords) negotiate(cmd, opt byte) error {
	c.mu.Lock()
	var reply []byte
	switch cmd {
	case tDO:
		want := opt == optBinary || opt == optEOR || opt == optTType || opt == optSGA || (c.will != nil && c.will(opt))
		if want != c.us[opt] || !want {
			c.us[opt] = want
			if want {
				reply = []byte{tIAC, tWILL, opt}
			} else {
				reply = []byte{tIAC, tWONT, opt}
			}
		}
	case tDONT:
		if c.us[opt] {
			c.us[opt] = false
			reply = []byte{tIAC, tWONT, opt}
		}
	case tWILL:
		want := opt == optBinary || opt == optEOR || opt == optSGA
		if want != c.them[opt] || !want {
			c.them[opt] = want
			if want {
				reply = []byte{tIAC, tDO, opt}
			} else {
				reply = []byte{tIAC, tDONT, opt}
			}
		}
	case tWONT:
		if c.them[opt] {
			c.them[opt] = false
			reply = []byte{tIAC, tDONT, opt}
		}
	}
	c.mu.Unlock()
	if reply == nil {
		return nil
	}
	return c.write(reply)
}

// blockTerm runs a block-mode screen on the browser's terminal.
type blockTerm struct {
	t    Term
	s    *blockScreen
	page *ebcdic.Page
	cv   *canvas.Canvas
	buf  bytes.Buffer
	w    screen.Writer
	keys *charmode.Reader
	prof term.Profile
}

func newBlockTerm(t Term, s *blockScreen, page *ebcdic.Page) *blockTerm {
	p, _ := term.Lookup(TermType)
	b := &blockTerm{t: t, s: s, page: page, prof: p, keys: charmode.DefaultKeymap.NewReader(p)}
	b.setSize(t.Size)
	return b
}

func (b *blockTerm) setSize(z Size) {
	if z.Cols <= 0 || z.Rows <= 0 {
		z = Size{Cols: 80, Rows: 25}
	}
	b.w = b.prof.NewWriter(&b.buf, z.Cols, z.Rows)
	b.cv = canvas.New(z.Cols, z.Rows)
}

// show draws the screen and sends what changed.
func (b *blockTerm) show() error {
	r, c := b.s.draw(b.cv)
	if err := b.cv.Flush(b.w, nil, r, c); err != nil {
		return err
	}
	if b.buf.Len() == 0 {
		return nil
	}
	out := append([]byte(nil), b.buf.Bytes()...)
	b.buf.Reset()
	return b.t.Output(out)
}

// runBlock runs a block-mode terminal: records from the host to host,
// keys from the browser to the fields or, for an AID, to the host.
func runBlock(ctx context.Context, tr *telnetRecords, b *blockTerm, host blockHost) error {
	errc := make(chan error, 1)
	go func() { errc <- tr.read() }()
	if err := b.show(); err != nil {
		return err
	}
	var escTimer <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-errc:
			return err
		case rec, ok := <-tr.recs:
			if !ok {
				return <-errc
			}
			b.s.commit()
			if err := host.record(rec); err != nil {
				b.s.msg = err.Error()
			}
		case txt, ok := <-tr.text:
			if !ok {
				continue
			}
			// A host that answers in NVT (block mode refused): its last
			// line on the information line.
			lines := strings.Split(strings.TrimRight(strings.ToValidUTF8(string(txt), "?"), "\r\n"), "\n")
			b.s.msg = strings.TrimSpace(lines[len(lines)-1])
		case in, ok := <-b.t.Input:
			if !ok {
				return nil
			}
			if err := b.act(tr, host, b.keys.Feed(in)); err != nil {
				return err
			}
			escTimer = nil
			if b.keys.Pending() {
				escTimer = time.After(50 * time.Millisecond)
			}
		case <-escTimer:
			escTimer = nil
			if err := b.act(tr, host, b.keys.Flush()); err != nil {
				return err
			}
		case z := <-b.t.Resize:
			b.setSize(z)
		}
		if err := b.show(); err != nil {
			return err
		}
	}
}

// act does what keys do.
func (b *blockTerm) act(tr *telnetRecords, host blockHost, acts []charmode.Action) error {
	s := b.s
	for _, a := range acts {
		switch {
		case a.Key != "":
			if s.locked {
				s.msg = oia.Locked
				continue
			}
			s.commit()
			rec := host.aid(a.Key)
			if rec == nil {
				s.msg = strings.ReplaceAll(oia.NoKey, "{key}", string(a.Key))
				continue
			}
			s.msg = ""
			s.locked = true
			if err := tr.sendRecord(rec); err != nil {
				return err
			}
		case a.Op != "":
			if s.form != nil && !s.locked {
				s.form.Do(a.Op)
			}
		case a.Rune != 0:
			switch {
			case s.locked:
				s.msg = oia.Locked
			case s.form == nil:
				s.msg = oia.NoField
			default:
				if _, ok := b.page.Byte(a.Rune); !ok {
					s.msg = strings.NewReplacer("{char}", strconv.Quote(string(a.Rune)), "{page}", b.page.Name).Replace(oia.NotInPage)
				} else if !s.form.Type(a.Rune) {
					s.msg = oia.Protected
				} else {
					s.msg = ""
				}
			}
		}
	}
	return nil
}

// runIBM runs the display of the terminal type's family.
func runIBM(ctx context.Context, conn net.Conn, t Term) error {
	page, ok := ebcdic.Lookup(t.CodePage)
	if !ok {
		page = ebcdic.MustLookup("")
	}
	tt := strings.ToUpper(t.termType())
	switch IBMFamily(tt) {
	case family3270:
		return run3270(ctx, conn, t, tt, page)
	default:
		return run5250(ctx, conn, t, tt, page)
	}
}
