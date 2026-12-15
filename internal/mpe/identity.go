package mpe

import (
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

// ForName is the identity of a session signed in as name: the user its
// letters make (an MPE user name upper case, UserName otherwise) of the
// account PIPELINE, group PUB. The same on every protocol: NS/VT's
// HELLO, SSH's or telnet's sign-in, the admin terminal.
func ForName(name string) Identity {
	return Identity{User: UserName(name), Account: Account, Group: PubGroup, Home: PubGroup}
}
