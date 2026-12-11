package opts

import (
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/proto/telnet"
)

// TIMING-MARK (RFC 860). DO TIMING-MARK is answered WILL TIMING-MARK: by
// then every byte received before it has been handed to the line
// discipline, which is the "appropriate place". The option then goes
// back to NO silently, so the next DO is answered too. The server never
// asks for timing marks, so an unsolicited WILL is answered DONT ("your
// timing mark was ignored").
func init() {
	telnet.Register(plugin.Info{
		Name:     "timing-mark",
		Summary:  "answers DO TIMING-MARK once everything before it is processed",
		Specs:    []plugin.Spec{{ID: "RFC 860", Title: "Telnet Timing Mark Option"}},
		Maturity: plugin.Experimental,
	}, telnet.Option{
		Code:     telnet.OptTimingMark,
		Aliases:  []string{"tm"},
		AcceptUs: true,
		New:      func(c *telnet.Conn) telnet.Handler { return timingMark{c} },
	})
}

type timingMark struct{ c *telnet.Conn }

func (t timingMark) Changed(side telnet.Side, on bool) {
	if side == telnet.Us && on {
		t.c.Forget(telnet.Us, telnet.OptTimingMark)
	}
}

func (timingMark) Sub([]byte) {}
