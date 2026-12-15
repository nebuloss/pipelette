package opts

import (
	"bytes"
	"strings"

	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/proto/telnet"
)

// CHARSET (RFC 2066): accepted when the client asks (WILL or DO), not
// offered. A client's REQUEST <sep> name <sep> name... is answered
// ACCEPTED with the first name the server knows (UTF-8 preferred), or
// REJECTED; translation tables (TTABLE) are declined. The choice is the
// fact telnet.charset.value; pipelette's text is UTF-8 or ASCII either
// way, so nothing else changes.
func init() {
	telnet.Register(plugin.Info{
		Name:     "charset",
		Summary:  "character set negotiation: the client's request answered (UTF-8 preferred), recorded",
		Specs:    []plugin.Spec{{ID: "RFC 2066", Title: "TELNET CHARSET Option"}},
		Maturity: plugin.Experimental,
	}, telnet.Option{
		Code:      telnet.OptCharset,
		AcceptUs:  true,
		AcceptHim: true,
		New:       func(c *telnet.Conn) telnet.Handler { return &charset{c: c} },
	})
}

// RFC 2066 subnegotiation codes.
const (
	csRequest        = 1
	csAccepted       = 2
	csRejected       = 3
	csTTableRejected = 5
	csTTableIs       = 4
)

// knownCharsets are what the server takes, best first.
var knownCharsets = []string{"UTF-8", "US-ASCII", "ISO-8859-1"}

type charset struct{ c *telnet.Conn }

func (cs *charset) Changed(telnet.Side, bool) {}

func (cs *charset) Sub(data []byte) {
	if len(data) == 0 {
		return
	}
	switch data[0] {
	case csRequest:
		cs.request(data[1:])
	case csTTableIs:
		cs.c.SendSub(telnet.OptCharset, csTTableRejected)
	case csAccepted, csRejected:
		// Answers to a REQUEST the server never sends.
	}
}

func (cs *charset) request(b []byte) {
	// "[TTABLE ]" <version> may come first: tables are not taken, the
	// plain list after it still is (RFC 2066 section 4).
	if bytes.HasPrefix(b, []byte("[TTABLE]")) && len(b) > 9 {
		b = b[9:]
	}
	if len(b) < 2 {
		cs.c.SendSub(telnet.OptCharset, csRejected)
		return
	}
	sep := string(b[:1])
	offered := strings.Split(string(b[1:]), sep)
	cs.c.SetFact("charset.offered", strings.Join(offered, " "))
	for _, k := range knownCharsets {
		for _, o := range offered {
			if strings.EqualFold(strings.TrimSpace(o), k) {
				cs.c.Log().Info("Agreed a telnet character set", "charset", o)
				cs.c.SetFact("charset.value", o)
				cs.c.SendSub(telnet.OptCharset, append([]byte{csAccepted}, o...)...)
				return
			}
		}
	}
	cs.c.Log().Info("Refused the telnet character sets offered", "offered", strings.Join(offered, " "))
	cs.c.SendSub(telnet.OptCharset, csRejected)
}
