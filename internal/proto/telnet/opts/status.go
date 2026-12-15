package opts

import (
	"fmt"

	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/proto/telnet"
)

// STATUS (RFC 859). With the server side enabled (the client sent DO),
// SEND is answered by IS listing every option enabled on either side:
// WILL <option> for the server's, DO <option> for the client's. An IS
// from the client (when it agreed to WILL STATUS) is logged.
func init() {
	telnet.Register(plugin.Info{
		Name:     "status",
		Summary:  "answers SEND with the state of every option",
		Specs:    []plugin.Spec{{ID: "RFC 859", Title: "Telnet Status Option"}},
		Maturity: plugin.Experimental,
	}, telnet.Option{
		Code:     telnet.OptStatus,
		OfferUs:  true,
		AcceptUs: true, AcceptHim: true,
		New: func(c *telnet.Conn) telnet.Handler { return status{c} },
	})
}

type status struct{ c *telnet.Conn }

func (status) Changed(telnet.Side, bool) {}

func (s status) Sub(data []byte) {
	if len(data) == 0 {
		return
	}
	switch data[0] {
	case telnet.SubSEND:
		// RFC 859: only the sender of the DO may ask.
		if !s.c.Enabled(telnet.Us, telnet.OptStatus) {
			return
		}
		s.c.SendSub(telnet.OptStatus, StatusIS(s.c)...)
	case telnet.SubIS:
		if s.c.Enabled(telnet.Him, telnet.OptStatus) {
			s.c.Log().Info("The client asked for the telnet status", "client", fmt.Sprintf("% x", data[1:]))
		}
	}
}

// StatusIS builds the IS payload (after the option code) for the
// current states. SE in the list is doubled (RFC 859); the caller's
// SendSub doubles IAC.
func StatusIS(c *telnet.Conn) []byte {
	out := []byte{telnet.SubIS}
	add := func(b ...byte) {
		for _, x := range b {
			out = append(out, x)
			if x == telnet.SE {
				out = append(out, telnet.SE)
			}
		}
	}
	for code := range 256 {
		if c.Enabled(telnet.Us, byte(code)) {
			add(telnet.WILL, byte(code))
		}
		if c.Enabled(telnet.Him, byte(code)) {
			add(telnet.DO, byte(code))
		}
	}
	return out
}
