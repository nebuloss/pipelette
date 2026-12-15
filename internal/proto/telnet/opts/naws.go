package opts

import (
	"encoding/binary"
	"fmt"

	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/proto/telnet"
	"github.com/nebuloss/pipelette/internal/session"
)

// NAWS (RFC 1073): the client sends its window size, 16-bit width then
// height, whenever it changes. A byte 255 arrives doubled; the parser
// has undone that. Zero means "unknown" (RFC 1073), so that dimension
// keeps its value.
func init() {
	telnet.Register(plugin.Info{
		Name:     "naws",
		Summary:  "window size from the client",
		Specs:    []plugin.Spec{{ID: "RFC 1073", Title: "Telnet Window Size Option"}},
		Maturity: plugin.Experimental,
	}, telnet.Option{
		Code:      telnet.OptNAWS,
		Aliases:   []string{"window-size"},
		OfferHim:  true,
		AcceptHim: true,
		Default:   true,
		New:       func(c *telnet.Conn) telnet.Handler { return &naws{c: c} },
	})
}

type naws struct {
	c   *telnet.Conn
	got bool
}

func (n *naws) Changed(side telnet.Side, on bool) {
	if side == telnet.Him && on {
		n.got = false
	}
}

func (n *naws) Busy() bool { return n.c.Enabled(telnet.Him, telnet.OptNAWS) && !n.got }

func (n *naws) Sub(data []byte) {
	if !n.c.Enabled(telnet.Him, telnet.OptNAWS) {
		return
	}
	if len(data) != 4 {
		n.c.Log().Warn("Received a malformed telnet window size (NAWS)", "length", len(data))
		return
	}
	n.got = true
	s := n.c.Session()
	size := s.Size()
	if w := int(binary.BigEndian.Uint16(data[0:2])); w > 0 {
		size.Cols = w
	}
	if h := int(binary.BigEndian.Uint16(data[2:4])); h > 0 {
		size.Rows = h
	}
	s.SetSize(session.Size{Cols: size.Cols, Rows: size.Rows, XPixels: size.XPixels, YPixels: size.YPixels})
	n.c.SetFact("naws.size", fmt.Sprintf("%dx%d", size.Cols, size.Rows))
}
