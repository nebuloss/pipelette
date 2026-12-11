package opts

import (
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/proto/telnet"
)

// END-OF-RECORD (RFC 885): off unless offered by the listener (it is
// then accepted both ways). With the server side enabled, the core sends
// IAC EOR each time the program waits for input; a received IAC EOR is
// a no-op, as the line discipline has no record boundaries.
func init() {
	telnet.Register(plugin.Info{
		Name:     "end-of-record",
		Summary:  "IAC EOR marks the end of each record (off unless offered)",
		Specs:    []plugin.Spec{{ID: "RFC 885", Title: "Telnet End of Record Option"}},
		Maturity: plugin.Experimental,
	}, telnet.Option{
		Code:    telnet.OptEOR,
		Aliases: []string{"eor"},
		OfferUs: true, OfferHim: true,
	})
}
