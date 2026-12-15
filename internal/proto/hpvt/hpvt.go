// Package hpvt is the host side of HP NS/VT, the HP 3000 Network
// Services Virtual Terminal: the host (the "Application Monitor") drives
// a terminal client (the "Terminal Monitor") with write requests to show
// text and read requests to get keys.
//
// No specification is public. The protocol follows two clients that
// agree: freevt3k (GPL source, read as a specification only; its
// layouts follow HP's manual) and TTerm for Linux (a working client).
// CONFORMANCE.md has the details.
//
// Bridge to the session, in two modes (records.go). NS/VT terminals edit
// lines locally and the host reads lines; most of pipelette's backends
// read a character stream through the line discipline. For those, the
// host keeps a read of count 1 pending, with the client's local echo and
// line editing off: each key comes back on its own and is fed to the
// session as typed, and the server's echo is what shows. A bare CR comes
// back as an empty read and becomes CR. The client's Break (and ^Y)
// becomes the session's interrupt. A backend that reads records
// (session.ReadRecord: the MPE interpreter) gets the host's real reads
// instead: the conn is the session's termio.Driver. Block reads (an HP
// form terminal, form/hpblock) put the client's driver in block mode:
// the client's terminal sends the whole screen, ended by RS.
//
// The host's accounting structure is MPE's at its simplest
// (internal/mpe): one account, PIPELINE, whose users are the server's
// accounts, named after the user (res/account.json), group PUB. The
// logon is the host's too: "MPE XL:", HELLO user.PIPELINE and the
// password prompt, whatever the emulation the session lands in.
//
// The wire format is package vtwire, which the admin web terminal's
// NS/VT client shares.
package hpvt

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"

	"github.com/nebuloss/pipelette/internal/auth"
	"github.com/nebuloss/pipelette/internal/ldisc"
	"github.com/nebuloss/pipelette/internal/mpe"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/proto/hpvt/vtwire"
	"github.com/nebuloss/pipelette/internal/session"
)

// Options are the listener's "options".
type Options struct {
	// Login runs MPE's logon, HELLO user.account (default true).
	Login *bool `json:"login,omitempty"`
	// User is the MPE user sessions run as when Login is false (default
	// DefaultUser), of the account PIPELINE; no account is needed.
	User string `json:"user,omitempty"`
	// Echo is "server" (default: the client's local echo is off, the
	// server echoes) or "client" (the client echoes each key itself).
	Echo string `json:"echo,omitempty"`
	// Break enables the client's Break key and ^Y (default true).
	Break *bool `json:"break,omitempty"`
}

//go:embed res/options.json
var optionsJSON []byte

//go:embed res/account.json
var accountJSON []byte

func init() {
	plugin.Protocols.Register(plugin.Info{
		Name:      "hpvt",
		Summary:   "HP NS/VT host (HP 3000 Network Services Virtual Terminal): character at a time, records the terminal edits, or whole screens in block mode",
		Reference: "no public specification: freevt3k's layouts (from HP's manual), checked with freevt3k and TTerm; see CONFORMANCE.md",
		Maturity:  plugin.Experimental,
		Options:   plugin.MustFields(optionsJSON),
		Auth:      []plugin.AuthMethod{plugin.AuthPassword},
		// The accounts are MPE users of PIPELINE: their names are MPE's.
		AccountName: plugin.MustAccountName(accountJSON, mpe.CheckUser),
		// Record reads and writes go through the client's own driver
		// (records.go), and so do the block reads of an HP form
		// terminal (form/hpblock): block driver mode.
		Native: []plugin.Device{plugin.DeviceRecord, plugin.DeviceForm},
		// NS/VT never says what the terminal is: an HP one.
		Server: &plugin.ServerMeta{Title: "HP NS/VT", Group: plugin.ServeTerminal, Port: 1570, Emulation: true, Term: "hp2392"},
	}, New)
}

// DefaultUser is who sessions run as when there is no login.
const DefaultUser = "GUEST"

type handler struct {
	o   Options
	env plugin.Env
}

// New builds an NS/VT handler.
func New(raw json.RawMessage, env plugin.Env) (plugin.Handler, error) {
	o := Options{}
	if err := plugin.DecodeOptions(raw, &o); err != nil {
		return nil, err
	}
	if o.Login != nil && !*o.Login {
		if o.User == "" {
			o.User = DefaultUser
		}
		user, err := mpe.CheckUser(o.User)
		if err != nil {
			return nil, fmt.Errorf("user: %w", err)
		}
		o.User = user
	} else if o.User != "" {
		return nil, errors.New(`"user" is only used with "login": false`)
	}
	switch o.Echo {
	case "":
		o.Echo = "server"
	case "server", "client":
	default:
		return nil, fmt.Errorf("echo %q: server or client", o.Echo)
	}
	return &handler{o: o, env: env}, nil
}

func (h *handler) Serve(ctx context.Context, nc net.Conn) error {
	c := newConn(nc, h.env.Log)
	clientEcho := h.o.Echo == "client"
	breaks := h.o.Break == nil || *h.o.Break
	node, err := c.negotiate(ctx, clientEcho, breaks)
	if errors.Is(err, errLeft) {
		return nil
	}
	if err != nil {
		return err
	}

	c.setupReads(clientEcho)
	s := h.env.NewSession(session.Params{
		Protocol: "hpvt",
		Local:    nc.LocalAddr(),
		Remote:   nc.RemoteAddr(),
		Output:   c.writer(),
		Driver:   c,
		// TERM is not negotiated: the listener's term setting stays.
	})
	defer s.Close("backend ended")
	c.attach(s)
	s.LD().SetServerEcho(!clientEcho)
	// HP terminals send BS for Backspace.
	m := s.LD().Modes()
	m.CC[ldisc.VERASE] = 0x08
	s.LD().SetModes(m)
	s.SetFact("hpvt.node", node)
	s.SetFact("hpvt.echo", h.o.Echo)
	s.SetFact("hpvt.break", fmt.Sprint(breaks))
	c.log.Info("Negotiated an NS/VT session", "node", node, "echo", h.o.Echo, "break", breaks)

	// The first read is asked for by the first reader: the line
	// discipline's (character mode) or ReadRecord's.
	go c.read()

	var u auth.User
	if h.o.Login == nil || *h.o.Login {
		u, err = h.logon(ctx, s)
		if err != nil {
			// Wrong passwords, or the login timeout: VT 32 names both
			// ("the logon timed out"). A host stopping: a control request.
			reason := uint16(vtwire.TerminateLogonFailed)
			if ctx.Err() != nil {
				reason = vtwire.TerminateControlRequest
			}
			c.terminate(reason)
			return err
		}
	} else {
		// No login: no account either. The session runs as this name and
		// lands where the server says (its backend, else the default).
		u = auth.User{Name: h.o.User}
		s.SetUser(u.Name)
		mpe.ForName(u.Name).Record(s)
	}
	// Keys typed from now on are type-ahead, kept as a tty keeps them:
	// a character read is pending while the backend starts and writes
	// (a client without type-ahead, freevt3k without -t, drops keys
	// typed while no read is). A backend reading records replaces it;
	// what was typed in it starts the record.
	c.armChar()
	err = h.env.RunBackend(ctx, s, u)
	switch {
	case ctx.Err() != nil:
		// The server stopped or the session was closed from the admin.
		c.terminate(vtwire.TerminateControlRequest)
	case err != nil:
		// The backend could not run (turned off, unknown) or failed.
		c.terminate(vtwire.TerminateInitFailed)
	default:
		c.terminate(vtwire.TerminateNormal)
	}
	return err
}

// logon signs the user in: MPE's logon dialog (internal/mpe), read with
// the terminal's own line editing, the passwords with its echo off. The
// admin terminal, already signed in as an account, gets no dialog.
func (h *handler) logon(ctx context.Context, s *session.Session) (auth.User, error) {
	if name, ok := auth.SignedIn(s.Remote()); ok {
		if u, ok := h.env.Users.Lookup(name); ok {
			mpe.SignIn(s, h.env.Users, u)
			s.Log().Info("User signed in", "user", u.Name, "method", "admin")
			return u, nil
		}
	}
	return mpe.Logon(ctx, s, h.env.Users)
}
