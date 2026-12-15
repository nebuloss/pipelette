// Package raw is the raw TCP protocol: bytes in, bytes out, no
// negotiation (PuTTY's "Raw" connection type). There is no specification;
// TERM, size and speed come from the listener's configuration.
//
// Raw clients usually echo and edit lines locally, so the server does not
// echo by default. In canonical (line) mode, CR LF and a bare CR both end
// a line, as for a telnet NVT; in raw mode the program sees the exact
// bytes.
package raw

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"

	"github.com/nebuloss/pipelette/internal/auth"
	"github.com/nebuloss/pipelette/internal/ldisc"
	"github.com/nebuloss/pipelette/internal/login"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/session"
)

// Options are the listener's "options".
type Options struct {
	// Login asks for a name and password (default true).
	Login *bool `json:"login,omitempty"`
	// User is the name sessions run as when Login is false (default
	// DefaultUser); no account is needed.
	User string `json:"user,omitempty"`
	// Echo makes the server echo (default false: the client echoes).
	Echo bool `json:"echo,omitempty"`
	// Banner is sent first.
	Banner string `json:"banner,omitempty"`
}

// optionsJSON describes the options for the admin UI.
//
//go:embed res/options.json
var optionsJSON []byte

func init() {
	plugin.Protocols.Register(plugin.Info{
		Name:      "raw",
		Summary:   "plain bytes both ways, no negotiation",
		Reference: "none exists; PuTTY's \"Raw\" connection type",
		Maturity:  plugin.Stable,
		Options:   plugin.MustFields(optionsJSON),
		Auth:      []plugin.AuthMethod{plugin.AuthPassword},
		Server:    &plugin.ServerMeta{Title: "Raw TCP", Group: plugin.ServeTerminal, Port: 9000, Emulation: true},
	}, New)
}

// DefaultUser is the session name when there is no login.
const DefaultUser = "guest"

type handler struct {
	o   Options
	env plugin.Env
}

// New builds a raw handler.
func New(raw json.RawMessage, env plugin.Env) (plugin.Handler, error) {
	o := Options{}
	if err := plugin.DecodeOptions(raw, &o); err != nil {
		return nil, err
	}
	if o.Login != nil && !*o.Login {
		if o.User == "" {
			o.User = DefaultUser
		}
	} else if o.User != "" {
		return nil, errors.New(`"user" is only used with "login": false`)
	}
	return &handler{o: o, env: env}, nil
}

func (h *handler) Serve(ctx context.Context, conn net.Conn) error {
	s := h.env.NewSession(session.Params{
		Protocol: "raw",
		Local:    conn.LocalAddr(),
		Remote:   conn.RemoteAddr(),
		Output:   conn,
	})
	defer s.Close("backend ended")
	s.LD().SetServerEcho(h.o.Echo)
	s.SetFact("raw.server-echo", fmt.Sprint(h.o.Echo))
	go h.read(conn, s)

	var u auth.User
	if h.o.Login == nil || *h.o.Login {
		var err error
		u, err = h.env.Logon(ctx, s, login.Options{Banner: h.o.Banner})
		if err != nil {
			return err
		}
	} else {
		// No login: no account either. The session runs as this name and
		// lands where the server says (its backend, else the default).
		u = auth.User{Name: h.o.User}
		s.SetUser(u.Name)
		if h.o.Banner != "" {
			fmt.Fprint(s, h.o.Banner)
		}
	}
	return h.env.RunBackend(ctx, s, u)
}

// read feeds the session until the client goes away.
func (h *handler) read(conn net.Conn, s *session.Session) {
	defer s.Close("client closed")
	buf := make([]byte, 4096)
	var nl newline
	for {
		n, err := conn.Read(buf)
		if n > 0 {
			if s.LD().Modes().Has(ldisc.ICANON) {
				s.Input(nl.fold(buf[:n]))
			} else {
				nl = newline{}
				s.Input(buf[:n])
			}
		}
		if err != nil {
			return
		}
	}
}

// newline turns CR LF into CR (the line discipline then maps CR to NL),
// across reads.
type newline struct{ lastCR bool }

func (n *newline) fold(p []byte) []byte {
	out := p[:0:0]
	for _, c := range p {
		if n.lastCR && c == '\n' {
			n.lastCR = false
			continue
		}
		n.lastCR = c == '\r'
		out = append(out, c)
	}
	return out
}
