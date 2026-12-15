package mpe

import (
	"context"
	"strings"

	"github.com/nebuloss/pipelette/internal/auth"
	"github.com/nebuloss/pipelette/internal/cli"
	"github.com/nebuloss/pipelette/internal/login"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/termio"
)

// identity is who the session is, in MPE's terms.
type identity struct {
	Session, User, Account, Group string
	// Term is HELLO's ;TERM= (10 or 18), "" when not given.
	Term string
}

// Facts the logon leaves on the session for Run (and the session info).
const (
	factSession = "mpe.session"
	factUser    = "mpe.user"
	factAccount = "mpe.account"
	factGroup   = "mpe.group"
	factTerm    = "mpe.term"
)

func (id identity) record(s *session.Session) {
	s.SetFact(factSession, id.Session)
	s.SetFact(factUser, id.User)
	s.SetFact(factAccount, id.Account)
	s.SetFact(factGroup, id.Group)
	s.SetFact(factTerm, id.Term)
}

// identityOf is the identity the logon recorded, or one made from the
// session's user when another dialog signed it in (login.Prompt, SSH).
func identityOf(s *session.Session, o Options) identity {
	if u := s.Fact(factUser); u != "" {
		return identity{Session: s.Fact(factSession), User: u, Account: s.Fact(factAccount), Group: s.Fact(factGroup), Term: s.Fact(factTerm)}
	}
	id := identity{User: mpeUser(s.User()), Account: o.Account, Group: o.Group}
	id.record(s)
	return id
}

// mpeUser turns a pipelette account name into an MPE user name: letters
// and digits, upper case, eight at most, a letter first.
func mpeUser(name string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(name) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9' && b.Len() > 0) {
			b.WriteRune(r)
		}
	}
	u := b.String()
	if len(u) > 8 {
		u = u[:8]
	}
	if u == "" {
		u = "USER"
	}
	return u
}

// checkName checks an MPE name: one to eight letters and digits, a
// letter first.
func checkName(n string) error {
	switch {
	case n == "" || !isAlpha(n[0]):
		return ciErr(1434)
	case len(n) > 8:
		return ciErr(1435)
	}
	for i := 0; i < len(n); i++ {
		if !isAlpha(n[i]) && !isDigit(n[i]) {
			return ciErr(1424)
		}
	}
	return nil
}

func isAlpha(c byte) bool { return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') }
func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// Logon implements plugin.Greeter: the "MPE XL:" prompt and HELLO.
func (b *Backend) Logon(ctx context.Context, s *session.Session, users *auth.Users) (auth.User, error) {
	u, _, err := b.logonUser(ctx, s, users, "")
	if err == nil {
		greeted.Store(s, users)
	}
	return u, err
}

func (b *Backend) logon(ctx context.Context, s *session.Session, users *auth.Users, first string) (identity, error) {
	_, id, err := b.logonUser(ctx, s, users, first)
	return id, err
}

// maxFailures is how many failed HELLOs end the connection (CIERR 1408).
const maxFailures = 3

// lineRead is how the CI reads a command line.
var lineRead = termio.ReadOpts{Max: 255, Echo: true, Edited: true}

// logonUser runs the logon dialog; first, if set, is a HELLO already
// typed (at the colon prompt).
func (b *Backend) logonUser(ctx context.Context, s *session.Session, users *auth.Users, first string) (auth.User, identity, error) {
	out := writer{s}
	failures := 0
	line := first
	for {
		if line == "" {
			out.prompt(msg("logon.prompt"))
			rec, err := s.ReadRecord(ctx, lineRead)
			if err != nil {
				return auth.User{}, identity{}, err
			}
			if rec.Reason != termio.ReasonCR {
				continue
			}
			line = string(rec.Data)
		}
		l := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), ":"))
		line = ""
		if l == "" {
			continue
		}
		name, rest := cli.Command(l, ",;")
		switch strings.ToUpper(name) {
		case "HELLO":
		case "BYE":
			// "If you enter the BYE command before initiating a
			// session, no system message is displayed."
			continue
		default:
			out.err(ciErr(1402))
			continue
		}
		u, id, err := b.hello(ctx, s, users, rest)
		if err == nil {
			s.SetUser(u.Name)
			id.record(s)
			return u, id, nil
		}
		if ctx.Err() != nil || s.InputClosed() {
			return auth.User{}, identity{}, err
		}
		if _, ok := err.(*ciError); !ok {
			return auth.User{}, identity{}, err
		}
		out.err(err)
		s.Log().Warn("A logon failed", "hello", rest, "err", err)
		if failures++; failures >= maxFailures {
			out.line(msg("logon.disconnected"))
			return auth.User{}, identity{}, login.ErrFailed
		}
	}
}

// hello checks a HELLO command's parameters and asks for the password.
func (b *Backend) hello(ctx context.Context, s *session.Session, users *auth.Users, rest string) (auth.User, identity, error) {
	out := writer{s}
	params, err := cli.Params(rest, ",;")
	if err != nil {
		return auth.User{}, identity{}, ciErr(1424)
	}
	var pos []string
	id := identity{}
	for i, p := range params {
		if p.Sep == ';' {
			for _, k := range params[i:] {
				key, val, _ := strings.Cut(k.Value, "=")
				switch strings.ToUpper(strings.TrimSpace(key)) {
				case "TERM":
					id.Term = strings.TrimSpace(val)
				case "TIME", "PRI", "INPRI", "HIPRI", "INFO", "PARM", "OUTCLASS", "RESTART":
				default:
					out.err(ciWarn(1452))
				}
			}
			break
		}
		pos = append(pos, p.Value)
	}
	if len(pos) == 0 || pos[0] == "" {
		return auth.User{}, id, ciErr(1424)
	}
	if !strings.Contains(pos[0], ".") && len(pos) > 1 && strings.Contains(pos[1], ".") {
		id.Session, pos = strings.ToUpper(pos[0]), pos[1:]
		if err := checkName(id.Session); err != nil {
			return auth.User{}, id, err
		}
	}
	if len(pos) > 2 {
		return auth.User{}, id, ciErr(1424)
	}
	userPart, acctPart, ok := strings.Cut(pos[0], ".")
	if !ok || acctPart == "" {
		return auth.User{}, id, ciErr(1426)
	}
	user, password, _ := strings.Cut(userPart, "/")
	acct, _, _ := strings.Cut(acctPart, "/")
	id.User, id.Account = strings.ToUpper(user), strings.ToUpper(acct)
	id.Group = b.o.Group
	if len(pos) == 2 {
		g, _, _ := strings.Cut(pos[1], "/")
		if g == "" {
			return auth.User{}, id, ciErr(1429)
		}
		id.Group = strings.ToUpper(g)
	}
	for _, n := range []string{id.User, id.Account, id.Group} {
		if err := checkName(n); err != nil {
			return auth.User{}, id, err
		}
	}
	if id.Account != b.o.Account {
		return auth.User{}, id, ciErr(1437)
	}
	u, ok := findUser(users, id.User)
	if !ok {
		return auth.User{}, id, ciErr(1438)
	}
	if _, ok := groupDir(s.Files(), b.o, id.Group); !ok {
		return auth.User{}, id, ciErr(1436)
	}
	if u.Guest {
		return u, id, nil
	}
	if password != "" {
		if u, ok := users.Password(u.Name, password); ok {
			return u, id, nil
		}
		return auth.User{}, id, ciErr(1441)
	}
	// "MPE/iX prompts you for the password, then turns echo off so
	// that the password is not printed. If you enter the password
	// incorrectly, the prompt reappears and you have two more chances."
	for range 3 {
		out.prompt(msg("logon.password"))
		rec, err := s.ReadRecord(ctx, termio.ReadOpts{Max: 80, Edited: true})
		if err != nil {
			return auth.User{}, id, err
		}
		if rec.Reason == termio.ReasonBreak {
			return auth.User{}, id, ciErr(1441)
		}
		if u, ok := users.Password(u.Name, string(rec.Data)); ok {
			return u, id, nil
		}
	}
	return auth.User{}, id, ciErr(1441)
}

// findUser finds the pipelette account an MPE user name stands for.
func findUser(users *auth.Users, name string) (auth.User, bool) {
	if users == nil {
		return auth.User{}, false
	}
	for _, n := range users.Names() {
		if strings.EqualFold(n, name) || mpeUser(n) == name {
			return users.Lookup(n)
		}
	}
	return auth.User{}, false
}
