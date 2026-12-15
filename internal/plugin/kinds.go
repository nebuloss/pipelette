package plugin

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"

	"github.com/nebuloss/pipelette/internal/auth"
	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/vfs"
)

// Transport opens a listener: TCP, TLS over TCP, later others. opts are
// the listener's "transport_options".
type Transport func(ctx context.Context, addr string, opts json.RawMessage, env TransportEnv) (net.Listener, error)

// Wrapper is a transport's listener that adds its layer (TLS) to a
// connection made inside the process: a proxy's tunnel to the listener
// gets what a direct client does. A plain TCP listener has nothing to add.
type Wrapper interface {
	Wrap(net.Conn) net.Conn
}

// TransportEnv is what a transport may use.
type TransportEnv struct {
	Log *slog.Logger
	// StateDir is where generated state (certificates) is kept.
	StateDir string
}

// Protocol builds the handler of one listener from its "options".
type Protocol func(opts json.RawMessage, env Env) (Handler, error)

// Handler serves connections. Serve owns conn and returns when the
// connection is finished; the server closes conn afterwards anyway.
type Handler interface {
	Serve(ctx context.Context, conn net.Conn) error
}

// HandlerFunc adapts a function to Handler.
type HandlerFunc func(ctx context.Context, conn net.Conn) error

func (f HandlerFunc) Serve(ctx context.Context, conn net.Conn) error { return f(ctx, conn) }

// Backend runs behind a logged-in session until it ends.
type Backend interface {
	Run(ctx context.Context, s *session.Session) error
}

// BackendFactory builds a backend from "backend_options".
type BackendFactory func(opts json.RawMessage) (Backend, error)

// Env is what a protocol receives.
type Env struct {
	Log      *slog.Logger
	Listener model.Listener
	// Users is the listener's own account table.
	Users *auth.Users
	// StateDir is where generated state (host keys) is kept.
	StateDir string
	// NewFiles returns a fresh copy of the test file system for a session.
	NewFiles func() *vfs.FS
	// RunBackend runs the backend chosen for the session's user: the
	// listener's backend if set, else the user's, else "shell".
	RunBackend func(ctx context.Context, s *session.Session, u auth.User) error
	// SignedIn, if set, is told who signed in on the connection from
	// remote (the connection log); NewSession wires it to the session.
	SignedIn func(remote net.Addr, user string)
	// OnSession, if set, is told of every session NewSession makes: the
	// server lists the live ones, to be watched from the admin UI.
	OnSession func(s *session.Session)
	// Reach, if set, opens a connection inside the process to the running
	// server listening on port (pipelette's own, never anything further):
	// a proxy protocol's tunnel. remote is the client it is for; name is
	// the server reached. Not this listener itself.
	Reach func(port int, remote net.Addr) (c net.Conn, name string, err error)
}

// NewSession creates a session with the listener's defaults filled in.
func (e Env) NewSession(p session.Params) *session.Session {
	if p.ListenerID == 0 {
		p.ListenerID = e.Listener.ID
	}
	if p.Listener == "" {
		p.Listener = e.Listener.Name
	}
	if p.Log == nil {
		p.Log = e.Log
	}
	if p.Files == nil && e.NewFiles != nil {
		p.Files = e.NewFiles()
	}
	switch {
	case e.Listener.TermForce:
		// The server's, whatever the client asked for (kept to be shown).
		p.TermRequested, p.Term, p.TermForced = p.Term, e.Listener.Term, true
	case p.Term == "":
		p.TermDefault = true
		p.Term = e.Listener.Term
	default:
		p.TermRequested = p.Term
	}
	if p.OnUser == nil && e.SignedIn != nil && p.Remote != nil {
		remote := p.Remote
		p.OnUser = func(u string) { e.SignedIn(remote, u) }
	}
	s := session.New(p)
	if e.OnSession != nil {
		e.OnSession(s)
	}
	return s
}

// The registries.
var (
	Transports = NewRegistry[Transport]("transport")
	Protocols  = NewRegistry[Protocol]("protocol")
	Backends   = NewRegistry[BackendFactory]("backend")
)

// Listers are every registry, for `pipelette list` and the test kit.
// Extensions with registries of their own (shell commands, telnet
// options) add theirs with AddLister from their init.
var listers = []Lister{Transports, Protocols, Backends}

// AddLister makes another registry visible to `pipelette list`.
func AddLister(l Lister) { listers = append(listers, l) }

// AllListers returns every registry.
func AllListers() []Lister { return append([]Lister(nil), listers...) }
