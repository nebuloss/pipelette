package forms

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/nebuloss/pipelette/internal/form"
)

// maxTries is how many wrong sign-ons end the connection.
const maxTries = 3

type app struct {
	t     form.Terminal
	s     form.Session
	caps  form.Caps
	user  string
	shown *form.Screen
	// redraw shows the last panel again, laid out for the terminal's
	// caps of the moment (form.ErrChanged).
	redraw func() error
}

// newApp readies the application on t: the terminal's hooks (a
// form.Hooker's) when the session brings none.
func newApp(t form.Terminal, s form.Session) *app {
	if s.Log == nil {
		s.Log = slog.New(slog.DiscardHandler)
	}
	if h, ok := t.(form.Hooker); ok && s.Hooks.Command == nil && s.Hooks.Vars == nil {
		s.Hooks = h.Hooks()
	}
	return &app{t: t, s: s, caps: t.Caps(), user: s.User}
}

// Run is the application.
func Run(ctx context.Context, t form.Terminal, s form.Session) error {
	a := newApp(t, s)
	if a.user == "" && s.SignOn {
		if err := a.signOn(ctx); err != nil {
			return err
		}
	}
	if a.user == "" {
		return nil
	}
	return a.menu(ctx)
}

// SignOn runs the sign-on panel alone: the backend's logon
// (plugin.Greeter), a block terminal's (form.SignOn). It returns the
// user signed on, "" when the user left the panel.
func SignOn(ctx context.Context, t form.Terminal, s form.Session) (string, error) {
	s.User = ""
	a := newApp(t, s)
	err := a.signOn(ctx)
	return a.user, err
}

// read waits for the terminal's next key. When the terminal changed
// (form.ErrChanged: a block-mode terminal went on in character mode),
// the panel is shown again, laid out for it, and read again.
func (a *app) read(ctx context.Context) (form.Reply, error) {
	for {
		r, err := a.t.Read(ctx)
		if !errors.Is(err, form.ErrChanged) {
			return r, err
		}
		a.caps = a.t.Caps()
		a.s.Log.Info("The form terminal changed", "family", a.caps.Family)
		if a.redraw == nil {
			continue
		}
		if err := a.redraw(); err != nil {
			return form.Reply{}, err
		}
	}
}

// msg is a message in the terminal family's version.
func (a *app) msg(key string, args ...string) string {
	return form.Msg(cat, a.caps.Family, key, args...)
}

// show lays a panel out with vars and shows it.
func (a *app) show(name string, vars map[string]string) error {
	p, ok := Panels.Panel(a.caps.Family, name)
	if !ok {
		return fmt.Errorf("forms: no panel %s", name)
	}
	if err := a.showPanel(p, vars); err != nil {
		return err
	}
	a.redraw = func() error { return a.show(name, vars) }
	return nil
}

func (a *app) showPanel(p *form.Panel, vars map[string]string) error {
	a.redraw = func() error { return a.showPanel(p, vars) }
	all := map[string]string{"USER": a.user, "TERMNAME": a.caps.Name}
	for k, v := range a.s.Hooks.Vars {
		all[k] = v
	}
	for k, v := range vars {
		all[k] = v
	}
	sc, err := form.Lay(p, a.caps, all, "")
	if err != nil {
		return err
	}
	a.shown = sc
	return a.t.Show(sc)
}

// facts are the terminal's facts as variables, and as T1, T2... lines
// for a panel that lists those with a label.
func (a *app) facts() map[string]string {
	v := map[string]string{}
	i := 1
	for _, f := range a.t.Facts() {
		v[f.Var] = f.Value
		if f.Label != "" {
			v["T"+strconv.Itoa(i)] = fmt.Sprintf("%-15s %s", f.Label, f.Value)
			i++
		}
	}
	return v
}

func (a *app) signedOn(name string) {
	a.user = name
	if a.s.S != nil {
		a.s.S.SetUser(name)
	}
}

func (a *app) signOn(ctx context.Context) error {
	v := a.facts()
	v["USERID"] = a.s.UserHint
	if a.s.Message != "" {
		v["MSG"] = a.s.Message
	}
	for tries := 0; ; {
		if err := a.show("signon", v); err != nil {
			return err
		}
		r, err := a.read(ctx)
		if err != nil {
			return err
		}
		switch r.Key {
		case form.PF(3):
			a.s.Log.Info("The forms user left the sign-on panel", "terminal", a.caps.Family)
			return nil
		case form.Enter:
		default:
			continue
		}
		// A field left as shown is not sent back: the name shown stands.
		name, ok := r.Fields["USERID"]
		if !ok {
			name = v["USERID"]
		}
		name, pass := strings.TrimSpace(name), strings.TrimSpace(r.Fields["PASSWORD"])
		if name == "" {
			v["MSG"] = a.msg("signon-empty")
			continue
		}
		v["USERID"] = name
		if a.s.Users != nil {
			// IBM i names are upper case; the accounts here need not be.
			for _, n := range []string{name, strings.ToLower(name)} {
				if u, ok := a.s.Users.Password(n, pass); ok {
					a.signedOn(u.Name)
					return nil
				}
			}
		}
		tries++
		a.s.Log.Warn("Refused a forms sign-on", "terminal", a.caps.Family, "user", name)
		if tries >= maxTries {
			v["MSG"] = a.msg("signon-locked")
			a.show("signon", v)
			return fmt.Errorf("forms: %d wrong sign-ons", tries)
		}
		v["MSG"] = a.msg("signon-refused")
	}
}

// back: the keys that leave a panel, PF3 (Exit) and PF12 (Cancel).
func back(r form.Reply) bool { return r.Key == form.PF(3) || r.Key == form.PF(12) }

func (a *app) menu(ctx context.Context) error {
	v := map[string]string{}
	for {
		if err := a.show("menu", v); err != nil {
			return err
		}
		v = map[string]string{}
		r, err := a.read(ctx)
		if err != nil {
			return err
		}
		switch r.Key {
		case form.PF(3):
			a.s.Log.Info("The forms user signed off", "terminal", a.caps.Family)
			return nil
		case form.Enter:
		default:
			continue
		}
		cmd := strings.TrimSpace(r.Fields["OPT"])
		if h := a.s.Hooks.Command; h != nil && cmd != "" {
			if m, ok := h(ctx, cmd); ok {
				v["MSG"] = m
				continue
			}
		}
		opt := strings.ToUpper(cmd)
		var err2 error
		switch opt {
		case "":
		case "1":
			err2 = a.fieldsPanel(ctx)
		case "2":
			err2 = a.coloursPanel(ctx)
		case "3":
			err2 = a.keysPanel(ctx)
		case "4":
			err2 = a.terminalPanel(ctx)
		case "5":
			err2 = a.screenPanel(ctx)
		case "X", "90":
			a.s.Log.Info("The forms user signed off", "terminal", a.caps.Family)
			return nil
		default:
			v["MSG"] = a.msg("option-unknown", "opt", opt)
		}
		if err2 != nil {
			return err2
		}
	}
}

// loop shows a panel until PF3 or PF12; each other key goes to on,
// which may change vars.
func (a *app) loop(ctx context.Context, name string, vars map[string]string, on func(form.Reply)) error {
	for {
		if err := a.show(name, vars); err != nil {
			return err
		}
		r, err := a.read(ctx)
		if err != nil {
			return err
		}
		if back(r) {
			return nil
		}
		if on != nil {
			on(r)
		}
	}
}

func (a *app) cursorText(p form.Pos) string {
	if p.Row < 0 {
		return a.msg("none")
	}
	return a.msg("cursor", "row", strconv.Itoa(p.Row+1), "col", strconv.Itoa(p.Col+1), "addr", strconv.Itoa(p.Row*a.caps.Cols+p.Col))
}

func (a *app) fieldsPanel(ctx context.Context) error {
	v := map[string]string{}
	return a.loop(ctx, "fields", v, func(r form.Reply) {
		for k := range v {
			delete(v, k)
		}
		v["AID"], v["CURSOR"] = r.Raw, a.cursorText(r.Cursor)
		i := 1
		for _, f := range a.shown.Inputs() {
			if t, ok := r.Fields[f.Field]; ok && i <= 6 {
				v["R"+strconv.Itoa(i)] = a.msg("received-field", "name", f.Field, "text", t)
				i++
			}
		}
		if i == 1 {
			v["R1"] = a.msg("received-none")
		}
	})
}

func (a *app) coloursPanel(ctx context.Context) error {
	note := a.msg("colours-basic")
	if a.caps.Color {
		note = a.msg("colours-ext")
	}
	return a.loop(ctx, "colours", map[string]string{"NOTE": note}, nil)
}

// keysPanel shows each key as it comes; PF3 twice in a row goes back.
func (a *app) keysPanel(ctx context.Context) error {
	v := map[string]string{}
	var keys []string
	last := false
	for {
		if err := a.show("keys", v); err != nil {
			return err
		}
		r, err := a.read(ctx)
		if err != nil {
			return err
		}
		if r.Key == form.PF(3) && last {
			return nil
		}
		last = r.Key == form.PF(3)
		keys = append(keys, r.Raw)
		if len(keys) > 8 {
			keys = keys[len(keys)-8:]
		}
		hex := fmt.Sprintf("% X", r.Data)
		v = map[string]string{
			"AID": r.Raw, "AIDHEX": a.msg("none"), "CURSOR": a.cursorText(r.Cursor),
			"COUNT": strconv.Itoa(len(r.Fields)), "COUNTS": strings.Join(keys, " "),
			"K1": r.Fields["K1"], "K2": r.Fields["K2"],
		}
		for k, x := range r.Extra {
			v[k] = x
		}
		v["HEX1"], v["HEX2"] = cut(hex, 60), cut(strings.TrimPrefix(hex, cut(hex, 60)), 60)
	}
}

func cut(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func (a *app) terminalPanel(ctx context.Context) error {
	v := a.facts()
	v["REMOTE"] = "-"
	if a.s.S != nil && a.s.S.Remote() != nil {
		v["REMOTE"] = a.s.S.Remote().String()
	}
	return a.loop(ctx, "terminal", v, nil)
}

// screenPanel fills the whole screen: a column ruler on top, the row
// numbers down both sides, the size in the middle. Made here, not read
// from a file: its size is the terminal's.
func (a *app) screenPanel(ctx context.Context) error {
	for {
		p := wholeScreen(a.caps.Rows, a.caps.Cols,
			a.msg("screen-size", "rows", strconv.Itoa(a.caps.Rows), "cols", strconv.Itoa(a.caps.Cols)),
			a.msg("screen-back", "row", fmt.Sprintf("%02d", a.caps.Rows), "key", a.caps.Label(form.PF(3))))
		if err := a.showPanel(p, nil); err != nil {
			return err
		}
		r, err := a.read(ctx)
		if err != nil || back(r) {
			return err
		}
	}
}

// The whole screen's attribute characters: control characters, which
// no text has.
const (
	attrHigh  = '\x01'
	attrPlain = '\x02'
)

func wholeScreen(rows, cols int, mid, last string) *form.Panel {
	p := &form.Panel{Name: "screen", Attrs: map[rune]form.Attr{attrHigh: {High: true}, attrPlain: {}}}
	line := func(attr rune) []rune {
		r := make([]rune, cols)
		for i := range r {
			r[i] = ' '
		}
		r[0] = attr
		return r
	}
	put := func(r []rune, col int, s string) {
		for i, c := range []rune(s) {
			if col+i < len(r) {
				r[col+i] = c
			}
		}
	}
	for row := 0; row < rows; row++ {
		var r []rune
		switch row {
		case 0:
			r = line(attrHigh)
			for c := 1; c < cols; c++ {
				ch := rune('0' + c%10)
				if c%10 == 0 {
					ch = rune('0' + (c/10)%10)
				}
				r[c] = ch
			}
		case rows - 1:
			r = line(attrHigh)
			put(r, 1, last)
			for c := 1 + len([]rune(last)); c < cols-1; c++ {
				r[c] = '-'
			}
			r[cols-1] = '+'
		default:
			r = line(attrPlain)
			n := fmt.Sprintf("%02d", row+1)
			put(r, 1, n)
			put(r, cols-3, n)
			if row == rows/2 {
				put(r, (cols-len([]rune(mid)))/2, mid)
			}
		}
		p.Rows = append(p.Rows, string(r))
	}
	return p
}
