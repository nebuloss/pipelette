package opts

import (
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/proto/telnet"
)

// TRANSMIT-BINARY (RFC 856) is accepted in both directions. Its effect,
// switching off the NVT CR rules in the enabled direction, belongs to the
// core (RFC 854), which watches this option's state.
func init() {
	telnet.Register(plugin.Info{
		Name:     "transmit-binary",
		Summary:  "8-bit data without NVT CR translation, each direction separately",
		Specs:    []plugin.Spec{{ID: "RFC 856", Title: "Telnet Binary Transmission"}},
		Maturity: plugin.Experimental,
	}, telnet.Option{
		Code:    telnet.OptBinary,
		Aliases: []string{"binary"},
		OfferUs: true, OfferHim: true,
		AcceptUs: true, AcceptHim: true,
	})
}
