// Package hpblock is a form terminal (form.Terminal) on an HP block-mode
// terminal, the HP 2392A or 700/92 in format mode, driven as VPLUS/V
// drives it (docs/ARCHITECTURE.md, "The form terminal"; CONFORMANCE.md).
//
// Show draws the panel in format mode: protected text, an unprotected
// field for each input field, the panel's key lines as the labels of
// soft keys f1 to f8, the keyboard unlocked in page block mode. Read is
// one block read (termio.ReadOpts.Block): natively on NS/VT, the
// DC1/DC2/DC1 handshake on any other stream. Enter sends the fields,
// separated by GS (US on a 2392A configured as shipped) and ended by RS;
// a function key sends its string (ESC p to ESC w) and RS, and no field.
//
// A terminal that refuses block reads makes Read return
// termio.ErrBlockRefused: the caller goes on in character mode
// (form/charmode).
package hpblock

import (
	"context"
	"embed"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/nebuloss/pipelette/internal/catalog"
	"github.com/nebuloss/pipelette/internal/form"
	"github.com/nebuloss/pipelette/internal/hp"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/termio"
)

//go:embed res/text
var res embed.FS

var cat = catalog.MustLoad(res, "res/text/*.txt")

func msg(key string, args ...string) string { return cat.Msg(key, args...) }

// Family is the panel family of HP block-mode terminals.
const Family = "hp"

// Options set up a terminal.
type Options struct {
	// Profile names the session's terminal profile, for the facts.
	Profile string
	// IDTimeout is how long New waits for the terminal ID (ESC * s ^);
	// 0 is DefaultIDTimeout, a negative value does not ask.
	IDTimeout time.Duration
}

// DefaultIDTimeout is how long the terminal ID request waits.
const DefaultIDTimeout = 2 * time.Second

// maxBlock is the longest block read: a 24 x 80 screen of fields with
// their separators fits in it many times over.
const maxBlock = 4000

// Terminal is a form terminal on an HP block-mode terminal.
type Terminal struct {
	s      *session.Session
	o      Options
	caps   form.Caps
	id     string // the terminal ID, "" when it did not answer
	edits  bool   // the terminal has the 2394A's field types
	inputs []form.Piece
}

// New readies s for forms: it asks the terminal for its ID first,
// which tells whether it has field types (2394A, 700/94).
func New(ctx context.Context, s *session.Session, o Options) *Terminal {
	t := &Terminal{s: s, o: o}
	if o.IDTimeout >= 0 {
		t.id = terminalID(ctx, s, o.IDTimeout)
	}
	t.edits = t.id == "2394A" || t.id == "70094"
	z := s.Size()
	if z.Cols <= 0 || z.Rows <= 0 {
		z.Cols, z.Rows = 80, 24
	}
	// A model number names the terminal on panels (HP 2392A); another
	// reply (xhpterm's "X-hpterm") is only a fact.
	name := strings.ToUpper(o.Profile)
	if len(t.id) == 5 {
		name = "HP " + t.id
	}
	labels := map[form.Key]string{form.Enter: "Enter", form.Attn: "Break"}
	for n := 1; n <= hp.Keys; n++ {
		labels[form.PF(n)] = "f" + strconv.Itoa(n)
	}
	t.caps = form.Caps{Family: Family, Name: name, Rows: z.Rows, Cols: z.Cols, Highlight: true, Labels: labels}
	return t
}

// terminalID asks ESC * s ^ (7-2): a short block transfer, which the
// terminal sends after a DC1 (table 6-3), ended by CR in character mode.
// A terminal ID is one to sixteen printable characters (xhpterm answers
// "X-hpterm"); anything else, or no reply in time, is "".
func terminalID(ctx context.Context, s *session.Session, wait time.Duration) string {
	if wait == 0 {
		wait = DefaultIDTimeout
	}
	if _, err := s.Write([]byte(hp.TerminalIDRequest + "\x11")); err != nil {
		return ""
	}
	rec, err := s.ReadRecord(ctx, termio.ReadOpts{Max: 32, Terminator: '\r', Timeout: wait})
	if err != nil {
		return ""
	}
	id := strings.TrimRight(strings.TrimLeft(string(rec.Data), "\x11\x12"), "\r\n\x1e")
	if id == "" || len(id) > 16 {
		return ""
	}
	for i := 0; i < len(id); i++ {
		if id[i] < ' ' || id[i] > '~' {
			return ""
		}
	}
	return id
}

// Caps implements form.Terminal.
func (t *Terminal) Caps() form.Caps { return t.caps }

// ID is the terminal ID, "" when the terminal did not answer.
func (t *Terminal) ID() string { return t.id }

// enhancement is the HP rendition of a panel attribute (table 4-1).
// The 2392A is monochrome and has no bold: colours and "high" do not
// show. Input fields are half-bright inverse, VPLUS's default field
// enhancement (FORMSPEC, "HI"), with the panel's highlight; a hidden
// field is security (invisible) in that enhancement.
func enhancement(a *form.Attr) hp.Enhancement {
	var e hp.Enhancement
	if a == nil {
		return 0
	}
	switch a.Highlight {
	case "reverse":
		e |= hp.Inverse
	case "underline":
		e |= hp.Underline
	case "blink":
		e |= hp.Blink
	}
	if a.Input {
		e |= hp.HalfBright | hp.Inverse
		if a.Hidden {
			e |= hp.Security
		}
	}
	return e
}

// field is an input field's definition.
func (t *Terminal) field(a *form.Attr) hp.Field {
	f := hp.Field{Kind: hp.Unprotected, Enhancement: enhancement(a)}
	if t.edits {
		if a.Numeric {
			f.Type = hp.Numeric
		}
		f.PermanentMDT = a.MDT
	}
	return f
}

// label fits a key line to a soft key label: two lines of eight, cut at
// a space when it is longer than one (3-12).
func label(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= hp.LabelLineWidth {
		return s
	}
	cut := strings.LastIndexByte(s[:min(len(s), hp.LabelLineWidth+1)], ' ')
	if cut <= 0 {
		cut = hp.LabelLineWidth
	}
	first, rest := s[:cut], strings.TrimSpace(s[cut:])
	if len(rest) > hp.LabelLineWidth {
		rest = rest[:hp.LabelLineWidth]
	}
	return fmt.Sprintf("%-*s%s", hp.LabelLineWidth, first, rest)
}

// Show implements form.Terminal, as VPLUS's VSHOWFORM: the keyboard
// locked while the form is drawn, block page mode with the DC1/DC2/DC1
// handshake, the form drawn with format mode off (so that clearing the
// display clears it all, 4-23), format mode on, the soft keys, the
// cursor in its field, the keyboard unlocked.
func (t *Terminal) Show(sc *form.Screen) error {
	var b strings.Builder
	b.WriteString(hp.KeyboardLock)
	b.WriteString(hp.BlockSetup)
	b.WriteString(hp.FormatOff + hp.HomeUp + hp.ClearDisplay)
	for _, x := range sc.Pieces {
		col := x.Col
		if x.Attr != nil {
			col++ // the attribute's cell stays blank
		}
		if x.Attr != nil && x.Attr.Input {
			b.WriteString(hp.CursorScreen(x.Row, col))
			b.WriteString(t.field(x.Attr).Draw(x.Text, x.Len))
			continue
		}
		// The display is clear: blanks around the text need not be
		// written (nor enhanced).
		text := strings.TrimRight(x.Text, " ")
		lead := len(text) - len(strings.TrimLeft(text, " "))
		text, col = text[lead:], col+lead
		if text == "" || (x.Attr != nil && x.Attr.Hidden) {
			continue
		}
		if x.Row == sc.Rows-1 && col+len(text) >= sc.Cols {
			// Never the last cell of the screen: it would scroll.
			text = text[:max(0, sc.Cols-1-col)]
		}
		b.WriteString(hp.CursorScreen(x.Row, col))
		if e := enhancement(x.Attr); e != 0 {
			b.WriteString(e.Sequence() + text + hp.EndEnhancement)
		} else {
			b.WriteString(text)
		}
	}
	b.WriteString(hp.FormatOn)
	for n := 1; n <= hp.Keys; n++ {
		k := hp.DefaultSoftKey(n)
		k.Label = label(sc.Keys[form.PF(n)])
		b.WriteString(k.Sequence())
	}
	b.WriteString(hp.LabelsUser)
	t.inputs = sc.Inputs()
	if i := sc.CursorField(); i >= 0 {
		b.WriteString(hp.CursorScreen(t.inputs[i].Row, t.inputs[i].Col+1))
	}
	b.WriteString(hp.KeyboardUnlock)
	_, err := t.s.Write([]byte(b.String()))
	return err
}

// Read implements form.Terminal: one block read. The keyboard stays
// locked after it (the answer to DC2 locks it) until the next Show.
func (t *Terminal) Read(ctx context.Context) (form.Reply, error) {
	rec, err := t.s.ReadRecord(ctx, termio.ReadOpts{Block: true, Max: maxBlock, Terminator: hp.RS})
	if err != nil {
		return form.Reply{}, err
	}
	if rec.Reason == termio.ReasonBreak {
		return form.Reply{Key: form.Attn, Raw: "Break", Cursor: form.NoPos, Extra: map[string]string{"AIDHEX": "break"}}, nil
	}
	return t.parse(rec.Data), nil
}

// parse turns a block into a reply: a cursor position first if the
// terminal sends one (Send Cursor Position mode, 3-9), then a function
// key's string, or the fields.
func (t *Terminal) parse(data []byte) form.Reply {
	r := form.Reply{Cursor: form.NoPos, Data: data, Extra: map[string]string{}}
	body := strings.TrimRight(string(data), "\r\n")
	if strings.HasPrefix(body, "\x1b&a") {
		if end := strings.IndexAny(body, "RY"); end > 0 {
			if a, err := hp.ParseAddress(body[:end+1]); err == nil && a.Row.Set && a.Col.Set && !a.Row.Rel {
				r.Cursor = form.Pos{Row: a.Row.N, Col: a.Col.N}
				body = body[end+1:]
			}
		}
	}
	key := strings.TrimSuffix(body, string(rune(hp.RS)))
	if strings.HasPrefix(key, "\x1b") {
		r.Extra["AIDHEX"] = escape(key)
		if n := hp.KeyOfString(key); n > 0 {
			r.Key, r.Raw = form.PF(n), "f"+strconv.Itoa(n)
			return r
		}
		r.Key, r.Raw = form.Other, escape(key)
		return r
	}
	r.Key, r.Raw = form.Enter, "Enter"
	r.Extra["AIDHEX"] = "RS"
	b := hp.ParseBlock(body, hp.SeparatorOf(body), hp.RS)
	r.Fields = map[string]string{}
	for i, f := range b.Fields {
		if i >= len(t.inputs) {
			break
		}
		r.Fields[t.inputs[i].Field] = strings.TrimRight(f, " \x00")
	}
	return r
}

// escape shows control characters as ESC or ^X.
func escape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == 0x1b:
			b.WriteString("Esc ")
		case c < ' ':
			b.WriteString("^" + string(rune(c+'@')))
		case c == 0x7f:
			b.WriteString("^?")
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// Facts implements form.Terminal.
func (t *Terminal) Facts() []form.Fact {
	id := t.id
	if id == "" {
		id = msg("id-none")
	}
	mode := msg("mode-stream")
	if t.s.RecordDriver() {
		mode = msg("mode-native")
	}
	edits := msg("edits-none")
	if t.edits {
		edits = msg("edits-terminal")
	}
	ttype := t.s.Term()
	if ttype == "" {
		ttype = "-"
	}
	prof := t.o.Profile
	if prof == "" {
		prof = "-"
	}
	return []form.Fact{
		{Var: "TTYPE", Label: msg("fact-term"), Value: ttype},
		{Var: "TERMID", Label: msg("fact-id"), Value: id},
		{Var: "PROFILE", Label: msg("fact-profile"), Value: prof},
		{Var: "SIZE", Label: msg("fact-size"), Value: msg("size", "rows", strconv.Itoa(t.caps.Rows), "cols", strconv.Itoa(t.caps.Cols))},
		{Var: "BLOCKMODE", Label: msg("fact-mode"), Value: mode},
		{Var: "EDITS", Label: msg("fact-edits"), Value: edits},
		{Var: "PROTO", Label: msg("fact-protocol"), Value: t.s.Protocol()},
		{Var: "KEYS", Label: msg("fact-keys"), Value: msg("keys")},
	}
}

// Close gives the terminal back in character mode, as VPLUS's
// VCLOSETERM: format and block mode off, the screen cleared, the
// keyboard unlocked.
func (t *Terminal) Close() {
	t.s.Write([]byte(hp.FormatOff + hp.Character + hp.HomeUp + hp.ClearDisplay + hp.KeyboardUnlock))
}
