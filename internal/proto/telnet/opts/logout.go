package opts

import (
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/proto/telnet"
)

// LOGOUT (RFC 727): DO LOGOUT is answered WILL LOGOUT, then the session
// ends and the connection closes. The server does not use the
// auto-logout warning (WILL LOGOUT from the server), so a client's WILL
// is refused.
func init() {
	telnet.Register(plugin.Info{
		Name:     "logout",
		Summary:  "the client can force a logout",
		Specs:    []plugin.Spec{{ID: "RFC 727", Title: "Telnet Logout Option"}},
		Maturity: plugin.Experimental,
	}, telnet.Option{
		Code:     telnet.OptLogout,
		AcceptUs: true,
		New:      func(c *telnet.Conn) telnet.Handler { return logout{c} },
	})
}

type logout struct{ c *telnet.Conn }

func (l logout) Changed(side telnet.Side, on bool) {
	if side == telnet.Us && on {
		l.c.Logout("logout requested by the client (RFC 727)")
	}
}

func (logout) Sub([]byte) {}
