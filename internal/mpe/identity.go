package mpe

import (
	"github.com/nebuloss/pipelette/internal/auth"
	"github.com/nebuloss/pipelette/internal/session"
)

// Identity is who a session is, in MPE's terms: what SHOWME, SHOWJOB,
// LISTF and the CI's variables show.
type Identity struct {
	// Session is HELLO's session name, "" when none was given.
	Session string
	User    string
	Account string
	// Group is the logon group; Home the user's home group.
	Group, Home string
	// Term is HELLO's ;TERM=, "" when not given.
	Term string
}

// The session facts the identity is kept in (session info shows them).
const (
	factSession = "mpe.session"
	factUser    = "mpe.user"
	factAccount = "mpe.account"
	factGroup   = "mpe.group"
	factHome    = "mpe.home"
	factTerm    = "mpe.term"
)

// Record keeps the identity on the session, for the applications that
// run in it.
func (id Identity) Record(s *session.Session) {
	s.SetFact(factSession, id.Session)
	s.SetFact(factUser, id.User)
	s.SetFact(factAccount, id.Account)
	s.SetFact(factGroup, id.Group)
	s.SetFact(factHome, id.Home)
	s.SetFact(factTerm, id.Term)
}

// FromSession is the identity recorded on the session, if any.
func FromSession(s *session.Session) (Identity, bool) {
	u := s.Fact(factUser)
	if u == "" {
		return Identity{}, false
	}
	return Identity{Session: s.Fact(factSession), User: u, Account: s.Fact(factAccount),
		Group: s.Fact(factGroup), Home: s.Fact(factHome), Term: s.Fact(factTerm)}, true
}

// ForName is the identity of a session signed in under a name that did
// not come from HELLO: on a protocol with a logon of its own (SSH,
// telnet's login prompt) or without logon. A name that is USER.ACCOUNT
// is that user; any other is the user its letters make (UserName) of
// DefaultAccount. The groups are DefaultGroup.
func ForName(name string) Identity {
	user, account, err := ParseName(name)
	if err != nil {
		user, account = UserName(name), DefaultAccount
	}
	return Identity{User: user, Account: account, Group: DefaultGroup, Home: DefaultGroup}
}

// ForUser is the identity of a host account signed in without HELLO
// (the admin terminal, already signed in): ForName, with its home group.
func ForUser(u auth.User) Identity {
	id := ForName(u.Name)
	if a, err := DecodeAttrs(u.Attrs); err == nil {
		id.Group, id.Home = a.HomeGroup, a.HomeGroup
	}
	return id
}
