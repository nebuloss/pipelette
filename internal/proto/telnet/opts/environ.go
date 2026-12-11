package opts

import (
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/proto/telnet"
)

// ENVIRON (RFC 1408), the old environment option. NEW-ENVIRON is
// preferred: ENVIRON is not offered by default, and when the client
// agrees to it the server only asks for variables (SEND with no list,
// which needs no VAR/VALUE codes) if NEW-ENVIRON is not enabled or being
// negotiated; if NEW-ENVIRON is refused later, it asks then.
//
// Clients disagree on the codes of VAR and VALUE (the BSD ones are the
// reverse of the RFC's text); the first IS or INFO is classified with
// the heuristics of RFC 1571 section 3, and that choice is kept for the
// connection ("from that point on").
func init() {
	telnet.Register(plugin.Info{
		Name:    "environ",
		Summary: "old environment option, with RFC 1571 VAR/VALUE detection; NEW-ENVIRON preferred",
		Specs: []plugin.Spec{
			{ID: "RFC 1408", Title: "Telnet Environment Option"},
			{ID: "RFC 1571", Title: "Telnet Environment Option Interoperability Issues"},
		},
		Maturity: plugin.Experimental,
	}, telnet.Option{
		Code:      telnet.OptEnviron,
		Aliases:   []string{"old-environ"},
		OfferHim:  true,
		AcceptHim: true,
		New:       func(c *telnet.Conn) telnet.Handler { return &environ{c: c} },
	})
}

type environ struct {
	c        *telnet.Conn
	asked    bool
	pending  bool
	decided  bool
	reversed bool
}

func (e *environ) newPreferred() bool {
	switch e.c.State(telnet.Him, telnet.OptNewEnviron) {
	case telnet.QYes, telnet.QWantYes:
		return true
	}
	return false
}

func (e *environ) ask() {
	if e.asked || !e.c.Enabled(telnet.Him, telnet.OptEnviron) || e.newPreferred() {
		return
	}
	e.asked, e.pending = true, true
	e.c.SendSub(telnet.OptEnviron, telnet.SubSEND)
}

func (e *environ) Changed(side telnet.Side, on bool) {
	if side != telnet.Him {
		return
	}
	e.asked, e.pending = false, false
	if on {
		e.ask()
	}
}

// Observe asks through ENVIRON once NEW-ENVIRON turns out refused.
func (e *environ) Observe(code byte, side telnet.Side, _ telnet.QState) {
	if code == telnet.OptNewEnviron && side == telnet.Him {
		e.ask()
	}
}

func (e *environ) Busy() bool { return e.pending && e.c.Enabled(telnet.Him, telnet.OptEnviron) }

func (e *environ) Sub(data []byte) {
	if len(data) == 0 || !e.c.Enabled(telnet.Him, telnet.OptEnviron) {
		return
	}
	switch data[0] {
	case telnet.SubIS, telnet.SubINFO:
	default:
		return
	}
	e.pending = false
	if !e.decided {
		e.decided, e.reversed = true, envReversed(data[1:])
		e.c.SetFact("environ.codes", map[bool]string{false: "rfc1408", true: "reversed (bsd)"}[e.reversed])
	}
	varCode, valueCode := envVar, envValue
	if e.reversed {
		varCode, valueCode = envValue, envVar
	}
	envApply(e.c, "environ.vars", envParse(data[1:], varCode, valueCode))
}
