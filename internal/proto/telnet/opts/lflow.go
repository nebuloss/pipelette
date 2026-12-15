package opts

import (
	"github.com/nebuloss/pipelette/internal/ldisc"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/proto/telnet"
)

// TOGGLE-FLOW-CONTROL (RFC 1372), mapped to the line discipline's IXON
// (flow control on or off) and IXANY (restart on any character or only
// on XON):
//
//   - client side enabled (the server sent DO): the client does flow
//     control locally, so the server tells it the line discipline's
//     state, at once and whenever a program changes it (checked when the
//     program waits for input, as telnetd notices pty mode changes);
//   - server side enabled (the client sent DO): the client's ON, OFF,
//     RESTART-ANY and RESTART-XON set IXON and IXANY.
func init() {
	telnet.Register(plugin.Info{
		Name:     "toggle-flow-control",
		Summary:  "XON/XOFF flow control state, mapped to the line discipline's ixon/ixany",
		Specs:    []plugin.Spec{{ID: "RFC 1372", Title: "Telnet Remote Flow Control Option"}},
		Maturity: plugin.Experimental,
	}, telnet.Option{
		Code:      telnet.OptLFlow,
		Aliases:   []string{"lflow", "remote-flow-control"},
		OfferHim:  true,
		AcceptUs:  true,
		AcceptHim: true,
		New:       func(c *telnet.Conn) telnet.Handler { return &lflow{c: c} },
	})
}

// Subnegotiation commands (RFC 1372).
const (
	lflowOff        byte = 0
	lflowOn         byte = 1
	lflowRestartAny byte = 2
	lflowRestartXON byte = 3
)

type lflow struct {
	c          *telnet.Conn
	sent       bool
	on, anyKey bool
}

func (l *lflow) Changed(side telnet.Side, on bool) {
	if side == telnet.Him {
		l.sent = false
		if on {
			l.Idle()
		}
	}
}

// Idle tells the client about changes of IXON / IXANY.
func (l *lflow) Idle() {
	if !l.c.Enabled(telnet.Him, telnet.OptLFlow) {
		return
	}
	m := l.c.Session().LD().Modes()
	on, anyKey := m.Has(ldisc.IXON), m.Has(ldisc.IXANY)
	if !l.sent || on != l.on {
		cmd := lflowOff
		if on {
			cmd = lflowOn
		}
		l.c.SendSub(telnet.OptLFlow, cmd)
	}
	// RFC 1372: the DO side "should send either RESTART-ANY or
	// RESTART-XON" to put the client in a known state.
	if !l.sent || anyKey != l.anyKey {
		cmd := lflowRestartXON
		if anyKey {
			cmd = lflowRestartAny
		}
		l.c.SendSub(telnet.OptLFlow, cmd)
	}
	l.sent, l.on, l.anyKey = true, on, anyKey
	l.c.SetFact("toggle-flow-control.state", flowState(on, anyKey))
}

func (l *lflow) Sub(data []byte) {
	if len(data) == 0 || !l.c.Enabled(telnet.Us, telnet.OptLFlow) {
		return
	}
	ld := l.c.Session().LD()
	m := ld.Modes()
	switch data[0] {
	case lflowOff:
		m.Set(ldisc.IXON, false)
	case lflowOn:
		m.Set(ldisc.IXON, true)
	case lflowRestartAny:
		m.Set(ldisc.IXANY, true)
	case lflowRestartXON:
		m.Set(ldisc.IXANY, false)
	default:
		l.c.Log().Debug("Received an unknown telnet flow control command", "command", data[0])
		return
	}
	ld.SetModes(m)
	l.c.SetFact("toggle-flow-control.state", flowState(m.Has(ldisc.IXON), m.Has(ldisc.IXANY)))
}

func flowState(on, anyKey bool) string {
	s := "off"
	if on {
		s = "on"
	}
	if anyKey {
		return s + ",restart-any"
	}
	return s + ",restart-xon"
}
