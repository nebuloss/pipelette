// Package form is the form terminal device (docs/ARCHITECTURE.md): a
// block-mode terminal that shows a whole screen of fields and sends them
// back with one key. The 3270 and the 5250 (form/ibm3270,
// form/ibm5250), HP block mode (form/hpblock) and character-mode forms
// (form/charmode) implement Terminal; Open binds a session to the one
// its terminal type and channels call for (open.go). Form applications
// (backend/forms) use only this package's types, so one application
// runs on all of them.
//
// Screens are panels: files with attribute characters (panel.go) whose
// abstract attributes (protected, high, hidden, numeric, colour,
// highlight) each terminal maps to what it has. Variables fill the
// panel's &NAME, key labels among them: &PF3 is "PF3" on a 3270, "F3"
// on a 5250, what the keyboard has on a character terminal.
package form

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/nebuloss/pipelette/internal/catalog"
)

// Key is a key normalised across terminals: the 3270's AIDs, the 5250's
// and the keys a character terminal maps to them.
type Key string

// The keys.
const (
	Enter    Key = "ENTER"
	Clear    Key = "CLEAR"
	PA1      Key = "PA1"
	PA2      Key = "PA2"
	PA3      Key = "PA3"
	SysReq   Key = "SYSREQ"
	Attn     Key = "ATTN"
	Help     Key = "HELP"
	Print    Key = "PRINT"
	RollUp   Key = "ROLLUP"
	RollDown Key = "ROLLDOWN"
	// RecordBackspace is the 5250's Record Backspace.
	RecordBackspace Key = "RECBS"
	// Other is a key the terminal sent that is none of these (a light
	// pen, a magnetic reader); Reply.Raw names it.
	Other Key = "OTHER"
)

// PF is function key n, 1 to 24.
func PF(n int) Key { return Key(fmt.Sprintf("PF%d", n)) }

// Keys lists every key, in keyboard order.
func Keys() []Key {
	out := []Key{Enter, Clear, PA1, PA2, PA3, SysReq, Attn, Help, Print, RollUp, RollDown, RecordBackspace}
	for i := 1; i <= 24; i++ {
		out = append(out, PF(i))
	}
	return out
}

// Pos is a screen position, from 0; Row -1 when the terminal did not say
// (the 3270's short reads).
type Pos struct{ Row, Col int }

// NoPos is an unknown position.
var NoPos = Pos{-1, -1}

// Reply is what the terminal sent with one key.
type Reply struct {
	Key    Key
	Cursor Pos
	// Fields are by field name; only those the terminal sent.
	Fields map[string]string
	// Raw is the key as the terminal names it, for the "Keys" panel:
	// "ENTER", "F7", "Attention", "Return".
	Raw string
	// Data is what came in, for the "Keys" panel's dump: the inbound
	// record, or the bytes of the key.
	Data []byte
	// Extra are terminal-specific variables for the "Keys" panel
	// (AIDHEX, FLAGS).
	Extra map[string]string
}

// Caps is what an application may rely on.
type Caps struct {
	// Family chooses panel overrides: "3270", "5250", "char".
	Family string
	// Name is the terminal as panels name it ("3270", "VT100").
	Name       string
	Rows, Cols int
	Color      bool // colours are shown
	Highlight  bool // reverse, underline or blink are shown
	// Labels are the keys as the keyboard labels them; a key not listed
	// is labelled with its name.
	Labels map[Key]string
}

// Label is how the terminal's keyboard labels k.
func (c Caps) Label(k Key) string {
	if l, ok := c.Labels[k]; ok {
		return l
	}
	return string(k)
}

// Fact is one line of the "Terminal" panel: Var is the variable panels
// use (DEVICE), Label the line's title for a panel that lists them all
// (empty: not listed).
type Fact struct {
	Var, Label, Value string
}

// ErrChanged is what Read returns when the terminal is no longer what it
// was: a block-mode terminal that refused block reads and goes on in
// character mode. Caps may have changed; the application lays the
// screen out again, shows it, and reads again.
var ErrChanged = errors.New("form: the terminal changed; show the screen again")

// Terminal is a form terminal.
type Terminal interface {
	Caps() Caps
	// Show displays a laid out screen and unlocks the keyboard.
	Show(s *Screen) error
	// Read waits for the next key.
	Read(ctx context.Context) (Reply, error)
	// Facts are what the "Terminal" and sign-on panels show.
	Facts() []Fact
}

// Screen is a laid out panel.
type Screen struct {
	Name       string
	Rows, Cols int
	Pieces     []Piece
	// Cursor is the field the cursor starts in ("" the first input field).
	Cursor string
	// Message is the panel's &MSG, already laid out; a terminal with a
	// message line of its own may show it there too.
	Message string
	// Keys are the panel's key lines (Panel.Keys), for a terminal with
	// labelled soft keys.
	Keys map[Key]string
}

// Lay lays p out for a terminal with caps: vars, the key labels (&PF3,
// &ENTER) and &MSG from message.
func Lay(p *Panel, c Caps, vars map[string]string, message string) (*Screen, error) {
	all := map[string]string{}
	for _, k := range Keys() {
		all[string(k)] = c.Label(k)
	}
	for k, v := range vars {
		all[k] = v
	}
	if message != "" {
		all["MSG"] = message
	}
	pieces, err := p.Layout(c.Rows, c.Cols, all)
	if err != nil {
		return nil, err
	}
	return &Screen{Name: p.Name, Rows: c.Rows, Cols: c.Cols, Pieces: pieces, Cursor: p.Cursor, Message: all["MSG"], Keys: p.Keys}, nil
}

// Inputs are the screen's input fields, in screen order.
func (s *Screen) Inputs() []Piece {
	var out []Piece
	for _, p := range s.Pieces {
		if p.Attr != nil && p.Attr.Input {
			out = append(out, p)
		}
	}
	return out
}

// CursorField is the input field the cursor starts in: the one named
// Cursor, else the first; -1 when there is none. The index is into
// Inputs.
func (s *Screen) CursorField() int {
	in := s.Inputs()
	for i, p := range in {
		if p.Field == s.Cursor {
			return i
		}
	}
	if len(in) > 0 {
		return 0
	}
	return -1
}

// Msg is c's message key for a terminal of family: the family's own
// ("5250.signon-refused") when the catalog has it, else the shared one.
func Msg(c *catalog.Catalog, family, key string, args ...string) string {
	if family != "" && c.Has(family+"."+key) {
		return c.Msg(family+"."+key, args...)
	}
	return c.Msg(key, args...)
}

// FamilyKeys are the keys of c that are a family's version of another
// key: for catalog.Check, which cannot see them used.
func FamilyKeys(c *catalog.Catalog, families ...string) []string {
	var out []string
	for _, k := range c.Keys() {
		for _, f := range families {
			if strings.HasPrefix(k, f+".") {
				out = append(out, k)
			}
		}
	}
	return out
}
