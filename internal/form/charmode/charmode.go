// Package charmode is a form terminal (form.Terminal) on a character
// terminal: any stream session with a terminal profile. The server does
// what a block-mode terminal does itself: it draws the panel with the
// profile's control sequences (term/screen), edits the input fields
// (form/fieldedit), and sends the fields back when a key that a 3270
// would send an AID for is pressed. The keys come from res/keys.json:
// the profile's function keys, and fallbacks any keyboard can type
// (ESC then a digit, Ctrl-F then two digits, Ctrl-P then a digit,
// Ctrl-L for CLEAR).
package charmode

import (
	"context"
	"embed"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nebuloss/pipelette/internal/catalog"
	"github.com/nebuloss/pipelette/internal/form"
	"github.com/nebuloss/pipelette/internal/form/fieldedit"
	"github.com/nebuloss/pipelette/internal/ldisc"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/term"
	"github.com/nebuloss/pipelette/internal/term/screen"
)

//go:embed res/keys.json res/text
var res embed.FS

var (
	cat = catalog.MustLoad(res, "res/text/*.txt")
	// DefaultKeymap is res/keys.json.
	DefaultKeymap = func() *Keymap {
		b, err := res.ReadFile("res/keys.json")
		if err != nil {
			panic(err)
		}
		m, err := ParseKeymap(b)
		if err != nil {
			panic("charmode: res/keys.json: " + err.Error())
		}
		return m
	}()
)

func msg(key string, args ...string) string { return cat.Msg(key, args...) }

// Family is the panel family of character terminals.
const Family = "char"

// Options set up a terminal.
type Options struct {
	// Match says how the profile was found: "exact", "fallback" or
	// "unknown" (the Terminal panel shows it).
	Match string
	// EscTimeout is how long a lone ESC waits for the rest of a sequence.
	EscTimeout time.Duration
	// Keymap; nil is DefaultKeymap.
	Keymap *Keymap
}

// Terminal is a form terminal on a stream session.
type Terminal struct {
	s       *session.Session
	p       term.Profile
	o       Options
	w       screen.Writer
	dec     *term.Decoder
	mt      matcher
	caps    form.Caps
	input   chan []byte
	saved   ldisc.Modes
	pend    []term.Key
	results []result // decoded, not yet acted on
	form    *fieldedit.Form
	attrs   map[string]*form.Attr // the input fields' attributes, by name
	afterCR bool
}

// ErrGone is Read's error once the session has ended.
var ErrGone = errors.New("charmode: session ended")

// New takes s over: raw input, the screen drawn with p. Close gives it
// back.
func New(s *session.Session, p term.Profile, o Options) *Terminal {
	if o.Keymap == nil {
		o.Keymap = DefaultKeymap
	}
	if o.EscTimeout <= 0 {
		o.EscTimeout = 50 * time.Millisecond
	}
	t := &Terminal{s: s, p: p, o: o, dec: p.NewDecoder(), input: make(chan []byte, 16)}
	t.mt.m = o.Keymap
	ld := s.LD()
	t.saved = ld.Modes()
	ld.SetModes(ldisc.MakeRaw(t.saved))
	z := s.Size()
	if z.Cols <= 0 || z.Rows <= 0 {
		z.Cols, z.Rows = 80, 24
	}
	t.w = p.NewWriter(s, z.Cols, z.Rows)
	t.caps = form.Caps{
		Family:    Family,
		Name:      strings.ToUpper(p.Info().Name),
		Rows:      z.Rows,
		Cols:      z.Cols,
		Color:     p.Has(screen.FeatureColor8),
		Highlight: p.Has(screen.FeatureUnderline) || p.Has(screen.FeatureReverse),
		Labels:    o.Keymap.Labels(p),
	}
	// Keypad transmit mode, as curses' keypad() sets it: the profile's
	// key strings are those the terminal sends in it, and some terminals
	// (HP 2392A) send no cursor or editing key at all without it.
	t.keypad("smkx")
	go t.readLoop()
	return t
}

// keypad sends smkx or rmkx, if the profile has it.
func (t *Terminal) keypad(capName string) {
	if v, ok := t.p.Capability(capName); ok && v != "" {
		t.s.Write([]byte(v))
	}
}

// Close clears the screen, ends keypad transmit mode and restores the
// session's modes.
func (t *Terminal) Close() {
	t.w.ResetAttr()
	t.w.Clear()
	t.w.Flush()
	t.keypad("rmkx")
	t.s.LD().SetModes(t.saved)
}

func (t *Terminal) readLoop() {
	buf := make([]byte, 1024)
	for {
		n, err := t.s.Read(buf)
		if n > 0 {
			select {
			case t.input <- append([]byte(nil), buf[:n]...):
			case <-t.s.Done():
				return
			}
		}
		if err != nil && !errors.Is(err, ldisc.ErrInterrupted) {
			close(t.input)
			return
		}
	}
}

// Caps implements form.Terminal.
func (t *Terminal) Caps() form.Caps { return t.caps }

// ignore drops ErrUnsupported: a terminal draws what it can.
func ignore(err error) error {
	if errors.Is(err, screen.ErrUnsupported) {
		return nil
	}
	return err
}

var colorIndex = map[string]int{"red": 1, "green": 2, "yellow": 3, "blue": 4, "pink": 5, "turquoise": 6, "white": 7}

// attr is the rendition of a panel attribute on this terminal.
func (t *Terminal) attr(a *form.Attr) screen.Attr {
	var r screen.Attr
	if a == nil {
		return r
	}
	r.Bold = a.High
	if i, ok := colorIndex[a.Color]; ok && t.caps.Color {
		r.Fg = screen.Indexed(i)
	}
	switch a.Highlight {
	case "reverse":
		r.Reverse = true
	case "underline":
		r.Underline = true
	case "blink":
		r.Blink = true
	}
	if a.Input && t.p.Has(screen.FeatureUnderline) {
		r.Underline = true
	}
	return r
}

// pad fills the empty cells of an input field: blanks where fields are
// underlined, else underscores.
func (t *Terminal) pad() rune {
	if t.p.Has(screen.FeatureUnderline) {
		return ' '
	}
	return '_'
}

// text writes s at row, col in a, never in the screen's last cell (a
// terminal with automatic margins would scroll).
func (t *Terminal) text(row, col int, s string, a screen.Attr) error {
	if row == t.caps.Rows-1 {
		if room := t.caps.Cols - 1 - col; utf8.RuneCountInString(s) > room {
			if room <= 0 {
				return nil
			}
			s = string([]rune(s)[:room])
		}
	}
	if s == "" {
		return nil
	}
	if err := ignore(t.w.Move(row, col)); err != nil {
		return err
	}
	plain := a == screen.Attr{}
	if !plain {
		if err := ignore(t.w.SetAttr(a)); err != nil {
			return err
		}
	}
	if err := t.w.Text(s); err != nil {
		return err
	}
	if !plain {
		return ignore(t.w.ResetAttr())
	}
	return nil
}

// Show implements form.Terminal: the whole screen drawn again, the
// fields made editable.
func (t *Terminal) Show(sc *form.Screen) error {
	if err := ignore(t.w.ResetAttr()); err != nil {
		return err
	}
	if err := ignore(t.w.Clear()); err != nil {
		return err
	}
	var fields []fieldedit.Field
	values := map[string]string{}
	for _, x := range sc.Pieces {
		col := x.Col
		if x.Attr != nil {
			col++ // the attribute's cell stays blank
		}
		if x.Attr != nil && x.Attr.Input {
			fields = append(fields, fieldedit.Field{Name: x.Field, Row: x.Row, Col: col, Len: x.Len,
				Hidden: x.Attr.Hidden, Numeric: x.Attr.Numeric, MDT: x.Attr.MDT})
			values[x.Field] = x.Text
			continue
		}
		if x.Attr != nil && x.Attr.Hidden {
			continue
		}
		if err := t.text(x.Row, col, x.Text, t.attr(x.Attr)); err != nil {
			return err
		}
	}
	t.form = fieldedit.New(fields, values, sc.Cursor)
	t.attrs = map[string]*form.Attr{}
	for _, x := range sc.Inputs() {
		t.attrs[x.Field] = x.Attr
	}
	for _, f := range t.form.Fields() {
		if err := t.drawField(f, t.attrs[f.Name]); err != nil {
			return err
		}
	}
	return t.placeCursor()
}

func (t *Terminal) drawField(f *fieldedit.Field, a *form.Attr) error {
	return t.text(f.Row, f.Col, f.Text(t.pad()), t.attr(a))
}

func (t *Terminal) placeCursor() error {
	if row, col, ok := t.form.Cursor(); ok {
		if err := ignore(t.w.Move(row, col)); err != nil {
			return err
		}
	} else if err := ignore(t.w.Move(t.caps.Rows-1, 0)); err != nil {
		return err
	}
	return t.w.Flush()
}

// next waits for a decoded key.
func (t *Terminal) next(ctx context.Context) (term.Key, error) {
	for len(t.pend) == 0 {
		var esc <-chan time.Time
		if t.dec.Pending() {
			esc = time.After(t.o.EscTimeout)
		}
		select {
		case b, ok := <-t.input:
			if !ok {
				return term.Key{}, ErrGone
			}
			t.pend = append(t.pend, t.dec.Feed(b)...)
		case <-esc:
			t.pend = append(t.pend, t.dec.Flush()...)
		case <-t.s.Events():
		case <-t.s.Done():
			return term.Key{}, ErrGone
		case <-ctx.Done():
			return term.Key{}, ctx.Err()
		}
	}
	k := t.pend[0]
	t.pend = t.pend[1:]
	return k, nil
}

// Read implements form.Terminal: keys edit the fields until one sends
// them.
func (t *Terminal) Read(ctx context.Context) (form.Reply, error) {
	if t.form == nil {
		t.form = fieldedit.New(nil, nil, "")
	}
	for {
		for len(t.results) > 0 {
			r := t.results[0]
			t.results = t.results[1:]
			switch {
			case r.plain:
				if err := t.typed(r.key); err != nil {
					return form.Reply{}, err
				}
			case r.act.op != "":
				if err := t.edit(r.act.op); err != nil {
					return form.Reply{}, err
				}
			default:
				return t.reply(r), nil
			}
		}
		k, err := t.next(ctx)
		if err != nil {
			return form.Reply{}, err
		}
		// Return sends CR LF or CR NUL on a telnet connection: one key.
		cr := len(k.Seq) == 1 && k.Seq[0] == '\r'
		if t.afterCR && len(k.Seq) == 1 && (k.Seq[0] == '\n' || k.Seq[0] == 0) {
			t.afterCR = false
			continue
		}
		t.afterCR = cr
		t.results = t.mt.feed(k)
	}
}

func (t *Terminal) current() (*fieldedit.Field, *form.Attr) {
	f := t.form.Current()
	if f == nil {
		return nil, nil
	}
	return f, t.attrs[f.Name]
}

// typed handles a key that is no action: a character for the field, or
// nothing (the bell).
func (t *Terminal) typed(k term.Key) error {
	f, a := t.current()
	if k.Rune == 0 || f == nil || !t.form.Type(k.Rune) {
		if err := ignore(t.w.Bell()); err != nil {
			return err
		}
		return t.w.Flush()
	}
	if err := t.drawField(f, a); err != nil {
		return err
	}
	return t.placeCursor()
}

func (t *Terminal) edit(op fieldedit.Op) error {
	f, a := t.current()
	if f == nil {
		return nil
	}
	t.form.Do(op)
	if err := t.drawField(f, a); err != nil {
		return err
	}
	return t.placeCursor()
}

func (t *Terminal) reply(r result) form.Reply {
	rep := form.Reply{Key: r.act.key, Cursor: form.NoPos, Data: r.seq,
		Raw: rawName(r), Extra: map[string]string{"AIDHEX": term.Escape(r.seq)}}
	if row, col, ok := t.form.Cursor(); ok {
		rep.Cursor = form.Pos{Row: row, Col: col}
	}
	// As a 3270's short read: CLEAR and the PA keys send no field.
	switch rep.Key {
	case form.Clear, form.PA1, form.PA2, form.PA3:
	default:
		rep.Fields = t.form.Values()
	}
	return rep
}

// rawName names the key as typed: the profile's name for it, or the
// sequence.
func rawName(r result) string {
	switch {
	case r.key.Cap != "":
		return term.KeyName(r.key.Cap)
	case len(r.seq) == 1:
		return r.key.Name()
	case r.seq[0] == 0x1b:
		return "Esc " + term.Escape(r.seq[1:])
	}
	return term.Escape(r.seq)
}

// Facts implements form.Terminal.
func (t *Terminal) Facts() []form.Fact {
	yesNo := func(b bool) string {
		if b {
			return msg("yes")
		}
		return msg("no")
	}
	prof := msg("profile-exact", "name", t.p.Info().Name)
	switch t.o.Match {
	case "fallback":
		prof = msg("profile-fallback", "name", t.p.Info().Name)
	case "unknown":
		prof = msg("profile-unknown", "name", t.p.Info().Name)
	}
	ttype := t.s.Term()
	if ttype == "" {
		ttype = "-"
	}
	return []form.Fact{
		{Var: "TTYPE", Label: msg("fact-term"), Value: ttype},
		{Var: "PROFILE", Label: msg("fact-profile"), Value: prof},
		{Var: "SIZE", Label: msg("fact-size"), Value: msg("size", "rows", strconv.Itoa(t.caps.Rows), "cols", strconv.Itoa(t.caps.Cols))},
		{Var: "COLOR", Label: msg("fact-color"), Value: yesNo(t.caps.Color)},
		{Var: "HILITE", Label: msg("fact-highlight"), Value: yesNo(t.caps.Highlight)},
		{Var: "PROTO", Label: msg("fact-protocol"), Value: t.s.Protocol()},
		{Var: "KEYSPF", Label: msg("fact-pf"), Value: msg("keys-pf")},
		{Var: "KEYSOTHER", Label: msg("fact-other"), Value: msg("keys-other")},
		{Var: "KEYSEDIT", Label: msg("fact-edit"), Value: msg("keys-edit")},
	}
}
