package auth

import (
	"net"

	"github.com/nebuloss/pipelette/internal/charset"
)

// SignedInAddr is the remote address of a connection the admin UI's
// terminal opened: server.Connect is given it, inside the process. It
// carries the connection's hints, what pipelette knows of the client
// already: the account it is signed in as, its TERM. No network
// connection can carry this Go type, so a protocol may let User in
// without asking (SignedIn), and a session takes Term as the client's
// own (HintedTerm).
type SignedInAddr struct {
	net.Addr
	// User is the account; empty, the protocol asks as for anyone.
	User string
	// Term is the terminal type of the admin terminal (what the browser
	// renders, or the one chosen): for a session whose protocol does not
	// negotiate one (raw, NS/VT), it is the TERM the client asked for.
	Term string
	// Terminal is the admin terminal session's id.
	Terminal string
	// Backend, if set, is where its session lands instead of the
	// account's choice (a server that sends every session to its own
	// still does), with BackendOptions.
	Backend        string
	BackendOptions []byte
	// OnCharset, if set, is told the character set the session sends
	// and reads, at its start and at each change: the admin terminal
	// translates it for the browser, which is UTF-8.
	OnCharset func(*charset.Set)
}

func (a *SignedInAddr) String() string {
	if a.User == "" {
		return a.Addr.String() + " (admin terminal)"
	}
	return a.Addr.String() + " (admin terminal, as " + a.User + ")"
}

// SignedIn reports the account a connection from the admin terminal is
// already signed in as.
func SignedIn(remote net.Addr) (string, bool) {
	a, ok := remote.(*SignedInAddr)
	if !ok || a.User == "" {
		return "", false
	}
	return a.User, true
}

// HintedTerm is the TERM the admin terminal that opened a connection
// asks for; "" for any other connection.
func HintedTerm(remote net.Addr) string {
	a, ok := remote.(*SignedInAddr)
	if !ok {
		return ""
	}
	return a.Term
}
