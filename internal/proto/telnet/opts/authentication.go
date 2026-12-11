package opts

import (
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/proto/telnet"
)

// AUTHENTICATION (RFC 2941) is refused: pipelette has no telnet
// authentication of its own (and no home-made cryptography); the login
// prompt is used instead. It is registered so the refusal is logged by
// name and `pipelette list` shows it.
func init() {
	telnet.Register(plugin.Info{
		Name:     "authentication",
		Summary:  "refused (DONT/WONT), logged",
		Specs:    []plugin.Spec{{ID: "RFC 2941", Title: "Telnet Authentication Option"}},
		Maturity: plugin.Experimental,
	}, telnet.Option{
		Code:    telnet.OptAuth,
		Aliases: []string{"auth"},
		Refused: "no telnet authentication; the login prompt is used instead",
	})
}
