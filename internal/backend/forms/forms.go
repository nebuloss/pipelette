// Package forms is the forms test application, written once against
// form.Terminal (docs/ARCHITECTURE.md): a sign-on panel (unless the user
// is known already), then a menu of test panels: fields, colours, keys,
// terminal, the whole screen. As the backend "forms" it runs on the form
// terminal form.Open binds to the session: a 3270 or 5250 display, an HP
// block-mode terminal, character mode on any other stream. As a
// plugin.Greeter its sign-on panel is the logon of protocols without
// authentication of their own; registered with form.RegisterSignOn, it
// is the sign-on of block terminals, which their protocol shows before
// the backend runs.
//
// Its panels are in res/panels, with a family's own versions in
// res/panels/<family>; its messages in res/text/forms.txt, a family's
// own prefixed with the family's name.
package forms

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/nebuloss/pipelette/internal/auth"
	"github.com/nebuloss/pipelette/internal/catalog"
	"github.com/nebuloss/pipelette/internal/form"
	"github.com/nebuloss/pipelette/internal/form/charmode"
	"github.com/nebuloss/pipelette/internal/login"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/term"
)

//go:embed res/panels res/text res/options.json
var res embed.FS

var (
	// Panels are the application's panels.
	Panels = form.MustLoad(res, "res/panels")
	cat    = catalog.MustLoad(res, "res/text/*.txt")
)

// Name is the backend's name.
const Name = "forms"

// Hooks are form.Hooks: what a terminal adds (3270's IND$FILE).
type Hooks = form.Hooks

// Options are "backend_options".
type Options struct {
	// FallbackTerm is used when the session's TERM matches no profile.
	FallbackTerm string `json:"fallback_term,omitempty"`
	// EscTimeoutMs is how long a lone ESC waits for the rest of a sequence.
	EscTimeoutMs int `json:"esc_timeout_ms,omitempty"`
}

func init() {
	form.RegisterSignOn(SignOn)
	opts, err := res.ReadFile("res/options.json")
	if err != nil {
		panic(err)
	}
	plugin.Backends.Register(plugin.Info{
		Name:      Name,
		Summary:   "forms test application: sign-on, fields, colours, keys, as a 3270 or 5250 shows them; HP block mode (format mode, VPLUS-style) on an hp2392, character mode elsewhere",
		Reference: "built-in; the panels of the tn3270 and tn5250 block modes; HP 2392A format and block mode (form/hpblock); fields edited on the server in character mode",
		Maturity:  plugin.Experimental,
		Options:   plugin.MustFields(opts),
		Landing: &plugin.Landing{Title: "Forms test application", Phrase: "the forms application",
			Group: plugin.GroupForms, Device: plugin.DeviceForm, Logon: "sign-on panel"},
	}, func(raw json.RawMessage) (plugin.Backend, error) {
		o := Options{FallbackTerm: "vt100", EscTimeoutMs: 50}
		if err := plugin.DecodeOptions(raw, &o); err != nil {
			return nil, err
		}
		if p, _ := term.LookupStream(o.FallbackTerm); p == nil {
			return nil, fmt.Errorf("fallback_term %q: no such terminal profile", o.FallbackTerm)
		}
		if o.EscTimeoutMs <= 0 {
			return nil, errors.New("esc_timeout_ms must be positive")
		}
		return &Backend{o: o}, nil
	})
}

// Backend runs the application on the session's form terminal.
type Backend struct{ o Options }

// terminal is the session's form terminal (form.Open: the one Logon
// opened, or a new one).
func (b *Backend) terminal(ctx context.Context, s *session.Session) (form.Terminal, error) {
	return form.Open(ctx, s, form.Options{FallbackTerm: b.o.FallbackTerm, EscTimeout: time.Duration(b.o.EscTimeoutMs) * time.Millisecond})
}

// Logon implements plugin.Greeter: on a protocol without authentication
// of its own, the sign-on panel is the logon. The terminal opened for it
// is the session's, which Run takes over signed on.
func (b *Backend) Logon(ctx context.Context, s *session.Session, users *auth.Users) (auth.User, error) {
	t, err := b.terminal(ctx, s)
	if err != nil {
		return auth.User{}, err
	}
	name, err := SignOn(ctx, t, form.Session{S: s, Users: users, SignOn: true,
		UserHint: strings.TrimSpace(s.Env()["USER"]), Log: s.Log()})
	if err == nil && name == "" {
		err = errLeft
	}
	if err != nil {
		form.Close(s)
		return auth.User{}, err
	}
	u, ok := users.Lookup(name)
	if !ok {
		form.Close(s)
		return auth.User{}, login.ErrFailed
	}
	return u, nil
}

// errLeft: the user left the sign-on panel.
var errLeft = errors.New("forms: the user left the sign-on panel")

// Run implements plugin.Backend: the session's user is signed on
// already (by Logon, a block terminal's sign-on, another dialog, or the
// listener runs without login).
func (b *Backend) Run(ctx context.Context, s *session.Session) error {
	t, err := b.terminal(ctx, s)
	if err != nil {
		return err
	}
	defer form.Close(s)
	err = Run(ctx, t, form.Session{S: s, User: s.User(), Log: s.Log()})
	if errors.Is(err, charmode.ErrGone) || errors.Is(err, context.Canceled) || errors.Is(err, io.EOF) {
		return nil
	}
	return err
}
