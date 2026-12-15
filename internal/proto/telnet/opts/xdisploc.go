package opts

import (
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/proto/telnet"
)

// X-DISPLAY-LOCATION (RFC 1096): once the client agrees, the server sends
// SEND and records the answer as the environment variable DISPLAY (the
// most recent of this and NEW-ENVIRON DISPLAY wins, RFC 1572 section 5).
// Nothing connects to it: it is only recorded.
func init() {
	telnet.Register(plugin.Info{
		Name:     "x-display-location",
		Summary:  "X display of the client, recorded as DISPLAY",
		Specs:    []plugin.Spec{{ID: "RFC 1096", Title: "Telnet X Display Location Option"}},
		Maturity: plugin.Experimental,
	}, telnet.Option{
		Code:      telnet.OptXDispLoc,
		Aliases:   []string{"xdisploc"},
		OfferHim:  true,
		AcceptHim: true,
		Default:   true,
		New:       func(c *telnet.Conn) telnet.Handler { return &xdisploc{c: c} },
	})
}

type xdisploc struct {
	c       *telnet.Conn
	pending bool
}

func (x *xdisploc) Changed(side telnet.Side, on bool) {
	if side != telnet.Him {
		return
	}
	x.pending = on
	if on {
		x.c.SendSub(telnet.OptXDispLoc, telnet.SubSEND)
	}
}

func (x *xdisploc) Busy() bool { return x.pending && x.c.Enabled(telnet.Him, telnet.OptXDispLoc) }

func (x *xdisploc) Sub(data []byte) {
	if len(data) == 0 || data[0] != telnet.SubIS || !x.c.Enabled(telnet.Him, telnet.OptXDispLoc) {
		return
	}
	x.pending = false
	v, ok := nvtName(data[1:], 256)
	if !ok || v == "" {
		x.c.Log().Warn("Received a malformed telnet X display location", "value", string(data[1:]))
		return
	}
	x.c.Session().SetEnv("DISPLAY", v)
	x.c.SetFact("x-display-location.value", v)
}
