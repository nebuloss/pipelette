package opts

import (
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/proto/telnet"
)

// ENCRYPT (RFC 2946) is refused: no home-made cryptography. Telnet over
// TLS is a transport, not an option. Registered so the refusal is logged
// by name and `pipelette list` shows it.
func init() {
	telnet.Register(plugin.Info{
		Name:     "encrypt",
		Summary:  "refused (DONT/WONT), logged",
		Specs:    []plugin.Spec{{ID: "RFC 2946", Title: "Telnet Data Encryption Option"}},
		Maturity: plugin.Experimental,
	}, telnet.Option{
		Code:    telnet.OptEncrypt,
		Refused: "no telnet encryption; use telnet over TLS or SSH",
	})
}
