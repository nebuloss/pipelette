package progress

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nebuloss/pipelette/internal/ldisc"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/term"
	"github.com/nebuloss/pipelette/internal/term/screen"
)

// errGone: the session ended. errStop: the STOP key function, which
// returns to the startup procedure (the main menu).
var (
	errGone = errors.New("session ended")
	errStop = errors.New("STOP")
	errQuit = errors.New("quit")
)

// The colours of PROTERMCAP (docs.progress.com, "Functional listing of
// terminal capabilities"): COLOR 0 NORMAL is the 'is' state, COLOR 1
// INPUT is us/ue (underline), COLOR 2 MESSAGES is so/se (reverse).
var (
	colorNormal   = screen.Attr{}
	colorMessages = screen.Attr{Reverse: true}
)

// ui is the character client's screen and keyboard.
type ui struct {
	ctx   context.Context
	s     *session.Session
	o     Options
	prof  term.Profile
	match string // how the profile was found: exact, fallback, unknown
	w     screen.Writer
	keys  *keyTable
	m     *matcher
	dec   *term.Decoder
	input chan []byte
	cols  int
	rows  int

	msgs       [2]string // the message area, oldest first
	status     string
	insert     bool
	showInsert bool
	ascii      bool // boxes in ASCII
	unicode    bool // boxes in Unicode box drawing characters
}

func (u *ui) colorInput() screen.Attr {
	if u.w.Has(screen.FeatureUnderline) {
		return screen.Attr{Underline: true}
	}
	return screen.Attr{Reverse: true}
}

func (u *ui) newWriter() {
	z := u.s.Size()
	u.cols, u.rows = z.Cols, z.Rows
	if u.cols < 20 {
		u.cols = 20
	}
	if u.rows < 8 {
		u.rows = 8
	}
	u.w = u.prof.NewWriter(u.s, u.cols, u.rows)
	u.ascii = u.o.LineDrawing == "ascii" || (u.o.LineDrawing == "line-drawing" && !u.w.Has(screen.FeatureLineDrawing))
	u.unicode = u.o.LineDrawing == "unicode"
}

// readLoop is the only reader of the session.
func (u *ui) readLoop() {
	buf := make([]byte, 1024)
	for {
		n, err := u.s.Read(buf)
		if n > 0 {
			select {
			case u.input <- append([]byte(nil), buf[:n]...):
			case <-u.s.Done():
				return
			}
		}
		if err != nil && !errors.Is(err, ldisc.ErrInterrupted) {
			close(u.input)
			return
		}
	}
}

// event is a key, a resize, or the start of a key sequence that waits
// for its next key.
type event struct {
	key     *keyEvent
	resize  bool
	waiting bool
}

// next waits for an event.
func (u *ui) next() (event, error) {
	wasWaiting := u.m.Waiting()
	for {
		if k, ok := u.m.take(); ok {
			if k.Fn == "STOP" {
				return event{key: &k}, errStop
			}
			return event{key: &k}, nil
		}
		if u.m.Waiting() && !wasWaiting {
			return event{waiting: true}, nil
		}
		var escTimer <-chan time.Time
		if u.dec.Pending() {
			escTimer = time.After(time.Duration(u.o.EscTimeoutMs) * time.Millisecond)
		}
		select {
		case b, ok := <-u.input:
			if !ok {
				return event{}, errGone
			}
			for _, k := range u.dec.Feed(b) {
				u.m.push(k)
			}
		case <-escTimer:
			for _, k := range u.dec.Flush() {
				u.m.push(k)
			}
		case e := <-u.s.Events():
			if e.Kind == session.EventResize {
				u.newWriter()
				return event{resize: true}, nil
			}
		case <-u.s.Done():
			return event{}, errGone
		case <-u.ctx.Done():
			return event{}, errGone
		}
	}
}

// ignore drops ErrUnsupported: the client draws what the terminal can.
func ignore(err error) error {
	if errors.Is(err, screen.ErrUnsupported) {
		return nil
	}
	return err
}

// text writes s at the cursor; the session sends it in its character
// set (Progress's -cpstream is the server's character set).
func (u *ui) text(s string) error {
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return u.w.Text(s)
	}
	// The terminal profile's writer sends only ASCII to a terminal it
	// does not know as UTF-8 in a UTF-8 session; the character set
	// decides here, as -cpstream does.
	if err := u.w.Flush(); err != nil {
		return err
	}
	_, err := u.s.Write([]byte(s))
	return err
}

// put writes text at a position with an attribute, clipped to the
// screen.
func (u *ui) put(row, col int, s string, a screen.Attr) error {
	if row < 0 || row >= u.rows || col >= u.cols {
		return nil
	}
	s = clip(s, u.cols-col)
	if row == u.rows-1 {
		// Never the last cell: a write there scrolls some terminals.
		s = clip(s, u.cols-1-col)
	}
	if err := ignore(u.w.Move(row, col)); err != nil {
		return err
	}
	if a != colorNormal {
		if err := ignore(u.w.SetAttr(a)); err != nil {
			return err
		}
	}
	if err := u.text(s); err != nil {
		return err
	}
	if a != colorNormal {
		return ignore(u.w.ResetAttr())
	}
	return nil
}

// clip cuts s to n characters.
func clip(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// pad fills s with spaces to n characters (and clips it).
func pad(s string, n int) string {
	s = clip(s, n)
	if l := utf8.RuneCountInString(s); l < n {
		s += strings.Repeat(" ", n-l)
	}
	return s
}

func width(s string) int { return utf8.RuneCountInString(s) }

// center places s in the middle of n columns.
func center(s string, n int) string {
	l := width(s)
	if l >= n {
		return clip(s, n)
	}
	left := (n - l) / 2
	return strings.Repeat(" ", left) + s + strings.Repeat(" ", n-l-left)
}

// clearRow clears a row.
func (u *ui) clearRow(row int) error {
	if err := ignore(u.w.Move(row, 0)); err != nil {
		return err
	}
	return ignore(u.w.ClearToEOL())
}

// The bottom of a Progress character screen (the message area, two
// lines, above the status line that shares the last row with the insert
// indicator).
func (u *ui) msgRow() int    { return u.rows - 3 }
func (u *ui) statusRow() int { return u.rows - 1 }

// frameBottom is the last row a frame may use.
func (u *ui) frameBottom() int { return u.rows - 4 }

// clear starts a new screen: blank, the header, the message area and
// the status line.
func (u *ui) clear(title string) error {
	if err := ignore(u.w.ResetAttr()); err != nil {
		return err
	}
	if err := ignore(u.w.Clear()); err != nil {
		return err
	}
	left := msg("app.header")
	right := title
	head := " " + left
	if home := msg("menu.title"); title != home {
		// Where the screen is: the main menu, then the screen, when
		// the row has room for both.
		if t := msg("header.trail", "menu", home, "screen", title); u.cols-width(head)-width(t)-2 > 0 {
			right = t
		}
	}
	if room := u.cols - width(head) - width(right) - 2; room > 0 {
		head += strings.Repeat(" ", room) + right + " "
	}
	if err := u.put(0, 0, pad(head, u.cols), colorMessages); err != nil {
		return err
	}
	if err := u.drawMessages(); err != nil {
		return err
	}
	return u.drawStatus()
}

// message adds a message to the message area: the older one moves up
// (the MESSAGE statement).
func (u *ui) message(text string) error {
	for _, line := range strings.Split(text, "\n") {
		u.msgs[0], u.msgs[1] = u.msgs[1], line
	}
	return u.drawMessages()
}

// clearMessages empties the message area (the client does it after
// input in a frame field).
func (u *ui) clearMessages() error {
	if u.msgs == [2]string{} {
		return nil
	}
	u.msgs = [2]string{}
	return u.drawMessages()
}

func (u *ui) drawMessages() error {
	for i, m := range u.msgs {
		row := u.msgRow() + i
		if err := u.clearRow(row); err != nil {
			return err
		}
		if m != "" {
			if err := u.put(row, 0, m, colorMessages); err != nil {
				return err
			}
		}
	}
	return nil
}

// setStatus shows a status line text.
func (u *ui) setStatus(text string) error {
	u.status = text
	return u.drawStatus()
}

func (u *ui) drawStatus() error {
	row := u.statusRow()
	if err := u.clearRow(row); err != nil {
		return err
	}
	ind := msg("status.insert")
	room := u.cols - 1 - width(ind) - 1
	if err := u.put(row, 0, clip(u.status, room), colorNormal); err != nil {
		return err
	}
	if u.showInsert && u.insert {
		return u.put(row, u.cols-1-width(ind), ind, colorNormal)
	}
	return nil
}

// inputStatus is the default status while a frame field waits for
// input: "Enter data or press F4 to end.", with KBLABEL("END-ERROR").
func (u *ui) inputStatus() string {
	return msg("status.input", "key", u.keys.Label("END-ERROR"))
}

// box draws a frame border with a title in its top line.
func (u *ui) box(top, left, height, wid int, title string) error {
	if height < 2 || wid < 2 {
		return nil
	}
	bottom, right := top+height-1, left+wid-1
	hl := func(row int, l, r string) error {
		return u.line(row, left, l+strings.Repeat("q", wid-2)+r)
	}
	if err := hl(top, "l", "k"); err != nil {
		return err
	}
	for row := top + 1; row < bottom; row++ {
		if err := u.line(row, left, "x"); err != nil {
			return err
		}
		if err := u.line(row, right, "x"); err != nil {
			return err
		}
	}
	if err := hl(bottom, "m", "j"); err != nil {
		return err
	}
	if title != "" {
		t := " " + clip(title, wid-4) + " "
		return u.put(top, left+(wid-width(t))/2, t, colorMessages)
	}
	return nil
}

// line draws line-drawing characters given as the VT100 letters (q
// horizontal, x vertical, l k m j corners, t u w v n tees and cross):
// in the terminal's alternate character set (PROTERMCAP's GS ... GE),
// in ASCII, or in Unicode box drawing characters.
func (u *ui) line(row, col int, vt string) error {
	if row < 0 || row >= u.rows || col >= u.cols {
		return nil
	}
	vt = clip(vt, u.cols-col)
	if row == u.rows-1 {
		vt = clip(vt, u.cols-1-col)
	}
	if err := ignore(u.w.Move(row, col)); err != nil {
		return err
	}
	switch {
	case u.ascii:
		return u.w.Text(boxASCII.Replace(vt))
	case u.unicode:
		return u.text(boxUnicode.Replace(vt))
	}
	if err := u.w.SetCharset(screen.LineDrawing); err != nil {
		if errors.Is(err, screen.ErrUnsupported) {
			return u.w.Text(boxASCII.Replace(vt))
		}
		return err
	}
	if err := u.w.Text(vt); err != nil {
		return err
	}
	return ignore(u.w.SetCharset(screen.ASCII))
}

var (
	boxASCII   = strings.NewReplacer("q", "-", "x", "|", "l", "+", "k", "+", "m", "+", "j", "+", "t", "+", "u", "+", "w", "+", "v", "+", "n", "+")
	boxUnicode = strings.NewReplacer("q", "─", "x", "│", "l", "┌", "k", "┐", "m", "└", "j", "┘", "t", "├", "u", "┤", "w", "┬", "v", "┴", "n", "┼")
)

// fill blanks a rectangle (inside a frame).
func (u *ui) fill(top, left, height, wid int) error {
	blank := strings.Repeat(" ", max(0, wid))
	for r := top; r < top+height; r++ {
		if err := u.put(r, left, blank, colorNormal); err != nil {
			return err
		}
	}
	return nil
}

// cursor places the cursor and sends everything.
func (u *ui) cursor(row, col int) error {
	if err := ignore(u.w.Move(row, col)); err != nil {
		return err
	}
	return u.w.Flush()
}

// park puts the cursor at the end of the status line and flushes: no
// field has it.
func (u *ui) park() error { return u.cursor(u.statusRow(), 0) }

func (u *ui) bell() error { return ignore(u.w.Bell()) }
