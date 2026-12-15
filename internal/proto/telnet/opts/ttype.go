package opts

import (
	"strings"

	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/proto/telnet"
)

// TERMINAL-TYPE (RFC 1091). The server asks for the whole list: it sends
// SEND until the client repeats a name (the end of its list) or comes
// back to the first one (clients that wrap around). If the list ended by
// a repeat and had several names, one more SEND brings the client back to
// the top of its list, the name TERM is set from (RFC 1091 section 6: an
// additional request "wishes to return to the top of the list").
//
// TERM is the first name received, in lower case (names are case
// insensitive, terminfo names are lower case). The whole list is the fact
// telnet.terminal-type.names.
func init() {
	telnet.Register(plugin.Info{
		Name:     "terminal-type",
		Summary:  "terminal type list (cycled to the end); TERM is the first name",
		Specs:    []plugin.Spec{{ID: "RFC 1091", Title: "Telnet Terminal-Type Option"}},
		Maturity: plugin.Experimental,
	}, telnet.Option{
		Code:      telnet.OptTType,
		Aliases:   []string{"ttype"},
		OfferHim:  true,
		AcceptHim: true,
		Default:   true,
		New:       func(c *telnet.Conn) telnet.Handler { return &ttype{c: c} },
	})
}

// Limits: RFC 1091 names are at most 40 characters; a client cycling
// for ever stops being asked after maxTypes names.
const (
	maxTypeName = 40
	maxTypes    = 16
)

type ttype struct {
	c       *telnet.Conn
	names   []string
	pending bool // a SEND is waiting for its IS
	done    bool
}

func (t *ttype) send() {
	t.pending = true
	t.c.SendSub(telnet.OptTType, telnet.SubSEND)
}

func (t *ttype) Changed(side telnet.Side, on bool) {
	if side != telnet.Him {
		return
	}
	t.names, t.pending, t.done = nil, false, !on
	if on {
		t.send()
	}
}

func (t *ttype) Busy() bool { return t.c.Enabled(telnet.Him, telnet.OptTType) && !t.done }

func (t *ttype) Sub(data []byte) {
	if len(data) == 0 || data[0] != telnet.SubIS || !t.c.Enabled(telnet.Him, telnet.OptTType) {
		return
	}
	name, ok := nvtName(data[1:], maxTypeName)
	if !ok {
		t.c.Log().Warn("Received a malformed telnet terminal type", "data", string(data[1:]))
	}
	if !t.pending {
		// RFC 1091: types are only sent on request; this is the answer
		// to the extra SEND that returned the client to the top.
		t.c.Log().Debug("Received the telnet terminal type", "name", name, "note", "after the end of the list")
		return
	}
	t.pending = false
	t.c.Log().Info("Received the telnet terminal type", "name", name)
	switch {
	case len(t.names) == 0:
		t.names = []string{name}
		t.c.Session().SetTerm(strings.ToLower(name))
	case strings.EqualFold(name, t.names[len(t.names)-1]):
		t.done = true
		if len(t.names) > 1 {
			t.send()
			t.pending = false
		}
	case strings.EqualFold(name, t.names[0]):
		t.done = true
	default:
		t.names = append(t.names, name)
		if len(t.names) >= maxTypes {
			t.done = true
		}
	}
	t.c.SetFact("terminal-type.names", strings.Join(t.names, ","))
	if !t.done {
		t.send()
	}
}

// nvtName keeps the printable ASCII of a name (RFC 1091: an NVT ASCII
// string), at most max characters; ok is false when anything was
// removed.
func nvtName(b []byte, max int) (string, bool) {
	var sb strings.Builder
	ok := true
	for _, c := range b {
		if c <= ' ' || c > '~' || sb.Len() >= max {
			ok = false
			continue
		}
		sb.WriteByte(c)
	}
	return sb.String(), ok
}
