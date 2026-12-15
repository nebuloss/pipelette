package forms

import (
	"context"
	"errors"
	"time"

	"github.com/nebuloss/pipelette/internal/form"
	"github.com/nebuloss/pipelette/internal/form/charmode"
	"github.com/nebuloss/pipelette/internal/form/hpblock"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/term"
	"github.com/nebuloss/pipelette/internal/termio"
)

// BlockCapability is the profile capability (profiles.json "extra")
// that marks an HP terminal with format mode and page block mode: the
// forms run on it in block mode (form/hpblock).
const BlockCapability = "XHPBLOCK"

// terminal is the form terminal of a stream session, chosen here and
// nowhere else: hpblock when the session's profile has BlockCapability,
// else charmode. When the terminal refuses the first block read, it goes
// on in charmode for the rest of the session: Read returns
// form.ErrChanged once, and the facts say so.
type terminal struct {
	s        *session.Session
	b        *Backend
	p        term.Profile
	match    string
	cur      form.Terminal
	hp       *hpblock.Terminal
	cm       *charmode.Terminal
	fellBack bool
}

// profile is the session's terminal profile and how it was found.
func (b *Backend) profile(s *session.Session) (term.Profile, string) {
	p, exact := term.Lookup(s.Term())
	switch {
	case p == nil:
		p, _ = term.Lookup(b.o.FallbackTerm)
		return p, "unknown"
	case !exact:
		return p, "fallback"
	}
	return p, "exact"
}

func (b *Backend) terminal(ctx context.Context, s *session.Session) *terminal {
	p, match := b.profile(s)
	s.SetFact("forms.profile", p.Info().Name)
	t := &terminal{s: s, b: b, p: p, match: match}
	if _, ok := p.Capability(BlockCapability); ok {
		t.hp = hpblock.New(ctx, s, hpblock.Options{Profile: p.Info().Name})
		t.cur = t.hp
		s.SetFact("forms.terminal", "hpblock")
		if id := t.hp.ID(); id != "" {
			s.SetFact("forms.terminal_id", id)
		}
		return t
	}
	t.charmode()
	return t
}

func (t *terminal) charmode() {
	t.cm = charmode.New(t.s, t.p, charmode.Options{Match: t.match, EscTimeout: time.Duration(t.b.o.EscTimeoutMs) * time.Millisecond})
	t.cur = t.cm
	t.s.SetFact("forms.terminal", "charmode")
}

func (t *terminal) Caps() form.Caps            { return t.cur.Caps() }
func (t *terminal) Show(sc *form.Screen) error { return t.cur.Show(sc) }

// Read implements form.Terminal; a refused block read switches to
// character mode.
func (t *terminal) Read(ctx context.Context) (form.Reply, error) {
	r, err := t.cur.Read(ctx)
	if errors.Is(err, termio.ErrBlockRefused) && t.cm == nil {
		t.s.Log().Info("The terminal refused block mode: forms go on in character mode", "profile", t.p.Info().Name)
		t.hp.Close()
		t.fellBack = true
		t.s.SetFact("forms.blockmode", "refused")
		t.charmode()
		return form.Reply{}, form.ErrChanged
	}
	return r, err
}

// Facts implements form.Terminal: the terminal's, and the fallback.
func (t *terminal) Facts() []form.Fact {
	f := t.cur.Facts()
	if t.fellBack {
		f = append(f, form.Fact{Var: "FALLBACK", Label: msg("fact-fallback"), Value: msg("fallback")})
	}
	return f
}

// Close gives the session back: character mode, a clear screen.
func (t *terminal) Close() {
	if t.cm != nil {
		t.cm.Close()
		return
	}
	t.hp.Close()
}

func msg(key string, args ...string) string { return cat.Msg(key, args...) }
