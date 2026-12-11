package opts

import (
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/proto/telnet"
)

// ECHO (RFC 857): the server offers to echo. The line discipline echoes
// only while the option is enabled on the server side; otherwise the
// client echoes locally. The client side (DO ECHO from the server, "you
// echo back what I send") is refused: a terminal has nothing to echo.
func init() {
	telnet.Register(plugin.Info{
		Name:     "echo",
		Summary:  "the server echoes what the client types",
		Specs:    []plugin.Spec{{ID: "RFC 857", Title: "Telnet Echo Option"}},
		Maturity: plugin.Experimental,
	}, telnet.Option{
		Code:     telnet.OptEcho,
		OfferUs:  true,
		AcceptUs: true,
		Default:  true,
		New:      func(c *telnet.Conn) telnet.Handler { return echo{c} },
	})
}

type echo struct{ c *telnet.Conn }

func (e echo) Changed(side telnet.Side, on bool) {
	if side == telnet.Us {
		e.c.Session().LD().SetServerEcho(on)
	}
}

func (echo) Sub([]byte) {}
