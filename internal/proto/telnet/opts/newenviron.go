package opts

import (
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/proto/telnet"
)

// NEW-ENVIRON (RFC 1572). Once the client agrees, the server sends
// SEND VAR "USER" VAR USERVAR (USER explicitly, then every well known and
// every user variable) and records the IS answer, and later INFO
// updates, in the session environment. USER pre-fills the login name.
func init() {
	telnet.Register(plugin.Info{
		Name:     "new-environ",
		Summary:  "environment variables from the client; USER pre-fills the login",
		Specs:    []plugin.Spec{{ID: "RFC 1572", Title: "Telnet Environment Option"}},
		Maturity: plugin.Experimental,
	}, telnet.Option{
		Code:      telnet.OptNewEnviron,
		OfferHim:  true,
		AcceptHim: true,
		Default:   true,
		New:       func(c *telnet.Conn) telnet.Handler { return &newEnviron{c: c} },
	})
}

type newEnviron struct {
	c       *telnet.Conn
	pending bool
}

func (n *newEnviron) Changed(side telnet.Side, on bool) {
	if side != telnet.Him {
		return
	}
	n.pending = on
	if on {
		n.c.SendSub(telnet.OptNewEnviron, telnet.SubSEND, envVar, 'U', 'S', 'E', 'R', envVar, envUserVar)
	}
}

func (n *newEnviron) Busy() bool {
	return n.pending && n.c.Enabled(telnet.Him, telnet.OptNewEnviron)
}

// Ask sends SEND with a list chosen by a block mode (telnet.EnvAsker).
func (n *newEnviron) Ask(list []byte) bool {
	if !n.c.Enabled(telnet.Him, telnet.OptNewEnviron) {
		return false
	}
	n.pending = true
	n.c.SendSub(telnet.OptNewEnviron, append([]byte{telnet.SubSEND}, list...)...)
	return true
}

func (n *newEnviron) Sub(data []byte) {
	// RFC 1572: only the WILL side sends IS and INFO.
	if len(data) == 0 || !n.c.Enabled(telnet.Him, telnet.OptNewEnviron) {
		return
	}
	switch data[0] {
	case telnet.SubIS, telnet.SubINFO:
		n.pending = false
		envApply(n.c, "new-environ.vars", envParse(data[1:], envVar, envValue))
	}
}
