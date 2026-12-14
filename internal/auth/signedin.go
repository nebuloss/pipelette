package auth

import "net"

// SignedInAddr is the remote address of a connection the admin UI's
// terminal opened already signed in as User: server.Connect is given it,
// inside the process. No network connection can carry this Go type, so a
// protocol may let User in without asking (SignedIn).
type SignedInAddr struct {
	net.Addr
	// User is the account; empty, the protocol asks as for anyone.
	User string
	// Terminal is the admin terminal session's id.
	Terminal string
	// Backend, if set, is where its session lands instead of the
	// account's choice (a server that sends every session to its own
	// still does), with BackendOptions.
	Backend        string
	BackendOptions []byte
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
