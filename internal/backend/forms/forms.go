// Package forms is the forms test application, written once against
// form.Terminal (docs/ARCHITECTURE.md): a sign-on panel (unless the user
// is known already), then a menu of test panels: fields, colours, keys,
// terminal, the whole screen. The 3270 and the 5250 run it through
// form.Run; as the backend "forms" it runs on any stream session in
// character mode (form/charmode).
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
	"time"

	"github.com/nebuloss/pipelette/internal/catalog"
	"github.com/nebuloss/pipelette/internal/form"
	"github.com/nebuloss/pipelette/internal/form/charmode"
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

// Name is the application's name, for form.Run.
const Name = "forms"

// Hooks are form.Hooks: what a protocol adds (3270's IND$FILE).
type Hooks = form.Hooks

// Options are "backend_options".
type Options struct {
	// FallbackTerm is used when the session's TERM matches no profile.
	FallbackTerm string `json:"fallback_term,omitempty"`
	// EscTimeoutMs is how long a lone ESC waits for the rest of a sequence.
	EscTimeoutMs int `json:"esc_timeout_ms,omitempty"`
}

func init() {
	form.RegisterApp(Name, Run)
	opts, err := res.ReadFile("res/options.json")
	if err != nil {
		panic(err)
	}
	plugin.Backends.Register(plugin.Info{
		Name:      Name,
		Summary:   "forms test application in character mode: sign-on, fields, colours, keys, as a 3270 or 5250 shows them",
		Reference: "built-in; the panels of the tn3270 and tn5250 block modes, fields edited on the server",
		Maturity:  plugin.Experimental,
		Options:   plugin.MustFields(opts),
		Landing: &plugin.Landing{Title: "Forms test application", Phrase: "the forms application",
			Group: plugin.GroupForms, Device: plugin.DeviceForm, Logon: "sign-on panel"},
	}, func(raw json.RawMessage) (plugin.Backend, error) {
		o := Options{FallbackTerm: "vt100", EscTimeoutMs: 50}
		if err := plugin.DecodeOptions(raw, &o); err != nil {
			return nil, err
		}
		if p, _ := term.Lookup(o.FallbackTerm); p == nil {
			return nil, fmt.Errorf("fallback_term %q: no such terminal profile", o.FallbackTerm)
		}
		if o.EscTimeoutMs <= 0 {
			return nil, errors.New("esc_timeout_ms must be positive")
		}
		return &Backend{o: o}, nil
	})
}

// Backend runs the application on a stream session.
type Backend struct{ o Options }

// Run implements plugin.Backend: the session's user is signed on
// already (or the listener runs without login).
func (b *Backend) Run(ctx context.Context, s *session.Session) error {
	p, exact := term.Lookup(s.Term())
	match := "exact"
	switch {
	case p == nil:
		p, _ = term.Lookup(b.o.FallbackTerm)
		match = "unknown"
	case !exact:
		match = "fallback"
	}
	s.SetFact("forms.profile", p.Info().Name)
	t := charmode.New(s, p, charmode.Options{Match: match, EscTimeout: time.Duration(b.o.EscTimeoutMs) * time.Millisecond})
	defer t.Close()
	err := Run(ctx, t, form.Session{S: s, User: s.User(), Log: s.Log()})
	if errors.Is(err, charmode.ErrGone) || errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}
