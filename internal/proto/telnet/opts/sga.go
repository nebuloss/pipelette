package opts

import (
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/proto/telnet"
)

// SUPPRESS-GO-AHEAD (RFC 858), both directions. The core sends GA when
// the program waits for input while the server side is not suppressed.
func init() {
	telnet.Register(plugin.Info{
		Name:     "suppress-go-ahead",
		Summary:  "no GA after each transmission (full duplex)",
		Specs:    []plugin.Spec{{ID: "RFC 858", Title: "Telnet Suppress Go Ahead Option"}},
		Maturity: plugin.Experimental,
	}, telnet.Option{
		Code:    telnet.OptSGA,
		Aliases: []string{"sga"},
		OfferUs: true, OfferHim: true,
		AcceptUs: true, AcceptHim: true,
		Default: true,
	})
}
