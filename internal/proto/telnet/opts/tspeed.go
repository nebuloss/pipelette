package opts

import (
	"strconv"
	"strings"

	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/proto/telnet"
	"github.com/nebuloss/pipelette/internal/session"
)

// TERMINAL-SPEED (RFC 1079): once the client agrees, the server sends
// SEND and the client answers IS "<transmit>,<receive>" in bits per
// second.
func init() {
	telnet.Register(plugin.Info{
		Name:     "terminal-speed",
		Summary:  "line speed from the client",
		Specs:    []plugin.Spec{{ID: "RFC 1079", Title: "Telnet Terminal Speed Option"}},
		Maturity: plugin.Experimental,
	}, telnet.Option{
		Code:      telnet.OptTSpeed,
		Aliases:   []string{"tspeed"},
		OfferHim:  true,
		AcceptHim: true,
		Default:   true,
		New:       func(c *telnet.Conn) telnet.Handler { return &tspeed{c: c} },
	})
}

type tspeed struct {
	c       *telnet.Conn
	pending bool
}

func (t *tspeed) Changed(side telnet.Side, on bool) {
	if side != telnet.Him {
		return
	}
	t.pending = on
	if on {
		t.c.SendSub(telnet.OptTSpeed, telnet.SubSEND)
	}
}

func (t *tspeed) Busy() bool { return t.pending && t.c.Enabled(telnet.Him, telnet.OptTSpeed) }

func (t *tspeed) Sub(data []byte) {
	if len(data) == 0 || data[0] != telnet.SubIS || !t.c.Enabled(telnet.Him, telnet.OptTSpeed) {
		return
	}
	t.pending = false
	tx, rx, ok := parseSpeed(string(data[1:]))
	if !ok {
		t.c.Log().Warn("Received a malformed telnet terminal speed", "value", string(data[1:]))
		return
	}
	t.c.Session().SetSpeed(session.Speed{Tx: tx, Rx: rx})
	t.c.SetFact("terminal-speed.value", strconv.Itoa(tx)+","+strconv.Itoa(rx))
}

// parseSpeed reads "tx,rx" (RFC 1079: decimal, comma separated).
func parseSpeed(s string) (tx, rx int, ok bool) {
	a, b, found := strings.Cut(s, ",")
	if !found {
		return 0, 0, false
	}
	num := func(x string) (int, bool) {
		if x == "" || len(x) > 10 {
			return 0, false
		}
		for _, c := range x {
			if c < '0' || c > '9' {
				return 0, false
			}
		}
		n, err := strconv.Atoi(x)
		return n, err == nil && n > 0
	}
	tx, ok1 := num(a)
	rx, ok2 := num(b)
	return tx, rx, ok1 && ok2
}
