package mpe

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/nebuloss/pipelette/internal/auth"
	"github.com/nebuloss/pipelette/internal/cli"
	"github.com/nebuloss/pipelette/internal/login"
	"github.com/nebuloss/pipelette/internal/secret"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/termio"
)

// The host's users are pipelette accounts named USER.ACCOUNT (an
// auth.Users table), their Attrs MPE's (Attrs).

// MaxFailures is how many failed HELLOs end the connection (CIERR 1408).
const MaxFailures = 3

// passwordTries is how often a password prompt is asked: "If you enter
// the password incorrectly, the prompt reappears and you have two more
// chances" (HELLO).
const passwordTries = 3

// LineRead is how a command line is read: up to 255 bytes, echoed,
// edited by the terminal (or the server).
var LineRead = termio.ReadOpts{Max: 255, Echo: true, Edited: true}

// passwordRead: "MPE/iX prompts you for the password, then turns echo
// off so that the password is not printed" (HELLO).
var passwordRead = termio.ReadOpts{Max: 80, Edited: true}

// ErrNoLogon: HELLO in a session that MPE's logon did not start (it
// signed in otherwise), with no accounts to check a new one against.
var ErrNoLogon = errors.New("mpe: the session was not logged on with HELLO")

// logons keeps the account table of the sessions Logon or SignIn signed
// in, so HELLO typed in the session can log on again (Again).
var logons sync.Map // *session.Session -> *auth.Users

func remember(s *session.Session, users *auth.Users) {
	if _, loaded := logons.LoadOrStore(s, users); !loaded {
		go func() {
			<-s.Done()
			logons.Delete(s)
		}()
	}
}

// Logon runs MPE's logon dialog on the session: the "MPE XL:" prompt,
// HELLO and its password prompts, read as records. Three failed HELLOs
// end it with login.ErrFailed, after CIERR 1408's text. On success the
// user is the session's (SetUser) and its identity is recorded.
func Logon(ctx context.Context, s *session.Session, users *auth.Users) (auth.User, error) {
	u, _, err := logon(ctx, s, users, "")
	if err == nil {
		remember(s, users)
	}
	return u, err
}

// SignIn records u, signed in without HELLO (the admin terminal), as the
// session's user, with its identity; HELLO in the session can log on
// again.
func SignIn(s *session.Session, users *auth.Users, u auth.User) Identity {
	s.SetUser(u.Name)
	id := ForUser(u)
	id.Record(s)
	remember(s, users)
	return id
}

// CanLogonAgain reports whether HELLO typed in the session can log on
// again: the session was signed in by Logon or SignIn.
func CanLogonAgain(s *session.Session) bool {
	_, ok := logons.Load(s)
	return ok
}

// Again runs HELLO typed in a session (line, the whole command): the
// logon dialog, starting with it. ErrNoLogon when CanLogonAgain is
// false.
func Again(ctx context.Context, s *session.Session, line string) (Identity, error) {
	v, ok := logons.Load(s)
	if !ok {
		return Identity{}, ErrNoLogon
	}
	_, id, err := logon(ctx, s, v.(*auth.Users), line)
	return id, err
}

// logon runs the dialog; first, if set, is a HELLO already typed.
func logon(ctx context.Context, s *session.Session, users *auth.Users, first string) (auth.User, Identity, error) {
	failures := 0
	line := first
	for {
		if line == "" {
			if err := prompt(s, msg("logon.prompt")); err != nil {
				return auth.User{}, Identity{}, err
			}
			rec, err := s.ReadRecord(ctx, LineRead)
			if err != nil {
				return auth.User{}, Identity{}, err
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
			writeLine(s, Err(1402).Error())
			continue
		}
		u, id, err := hello(ctx, s, users, rest)
		if err == nil {
			s.SetUser(u.Name) // logs "User signed in"
			id.Record(s)
			return u, id, nil
		}
		if ctx.Err() != nil || s.InputClosed() {
			return auth.User{}, Identity{}, err
		}
		var ce *Error
		if !errors.As(err, &ce) {
			return auth.User{}, Identity{}, err
		}
		writeLine(s, ce.Error())
		s.Log().Warn("A logon failed", "hello", redact(rest), "err", ce.Error())
		if failures++; failures >= MaxFailures {
			writeLine(s, msg("logon.disconnected"))
			return auth.User{}, Identity{}, login.ErrFailed
		}
	}
}

// hello checks HELLO's parameters and asks for the passwords:
// [sessionname,]user[/userpass].acct[/acctpass][,group[/grouppass]][;keyword=value]...
func hello(ctx context.Context, s *session.Session, users *auth.Users, rest string) (auth.User, Identity, error) {
	params, err := cli.Params(rest, ",;")
	if err != nil {
		return auth.User{}, Identity{}, Err(1424)
	}
	var pos []string
	id := Identity{}
	for i, p := range params {
		if p.Sep == ';' {
			for _, k := range params[i:] {
				key, val, _ := strings.Cut(k.Value, "=")
				switch strings.ToUpper(strings.TrimSpace(key)) {
				case "TERM":
					id.Term = strings.TrimSpace(val)
				case "TIME", "PRI", "INPRI", "HIPRI", "INFO", "PARM", "OUTCLASS", "RESTART":
				default:
					writeLine(s, Warning(1452).Error())
				}
			}
			break
		}
		pos = append(pos, p.Value)
	}
	if len(pos) == 0 || pos[0] == "" {
		return auth.User{}, id, Err(1424)
	}
	if !strings.Contains(pos[0], ".") && len(pos) > 1 && strings.Contains(pos[1], ".") {
		id.Session, pos = strings.ToUpper(pos[0]), pos[1:]
		if err := CheckName(id.Session); err != nil {
			return auth.User{}, id, err
		}
	}
	if len(pos) > 2 {
		return auth.User{}, id, Err(1424)
	}
	userPart, acctPart, ok := strings.Cut(pos[0], ".")
	if !ok || acctPart == "" {
		return auth.User{}, id, Err(1426)
	}
	user, upass, uslash := strings.Cut(userPart, "/")
	acct, apass, aslash := strings.Cut(acctPart, "/")
	switch {
	case uslash && upass == "":
		return auth.User{}, id, Err(1425)
	case aslash && apass == "":
		return auth.User{}, id, Err(1427)
	}
	id.User, id.Account = strings.ToUpper(user), strings.ToUpper(acct)
	group := ""
	if len(pos) == 2 {
		g, gpass, gslash := strings.Cut(pos[1], "/")
		if g == "" {
			return auth.User{}, id, Err(1429)
		}
		if gslash && gpass == "" {
			return auth.User{}, id, Err(1430)
		}
		// Groups have no password here: a group password given is not
		// asked for, so it is not checked either.
		group = strings.ToUpper(g)
	}
	for _, n := range []string{id.User, id.Account, group} {
		if n == "" {
			continue
		}
		if err := CheckName(n); err != nil {
			return auth.User{}, id, err
		}
	}
	if !hasAccount(users, id.Account) {
		return auth.User{}, id, Err(1437)
	}
	u, ok := users.Lookup(id.User + "." + id.Account)
	if !ok {
		return auth.User{}, id, Err(1438)
	}
	attrs, err := DecodeAttrs(u.Attrs)
	if err != nil {
		return auth.User{}, id, err
	}
	id.Home, id.Group = attrs.HomeGroup, attrs.HomeGroup
	if group != "" {
		id.Group = group
	}
	if _, ok := GroupDir(s.Files(), id.Home, id.Group); !ok {
		return auth.User{}, id, Err(1436)
	}
	// The account's password, then the user's (Using Your System: "To
	// log on").
	if attrs.AccountPassword != "" {
		check := func(p string) bool { return secret.Verify(attrs.AccountPassword, p) }
		if err := password(ctx, s, apass, msg("logon.account-password", "account", id.Account), check); err != nil {
			return auth.User{}, id, err
		}
	}
	if u.Guest {
		return u, id, nil
	}
	var signed auth.User
	check := func(p string) bool {
		v, ok := users.Password(u.Name, p)
		signed = v
		return ok
	}
	if err := password(ctx, s, upass, msg("logon.user-password", "user", id.User), check); err != nil {
		return auth.User{}, id, err
	}
	return signed, id, nil
}

// password checks a password given in the command, or prompts for it
// three times, echo off.
func password(ctx context.Context, s *session.Session, given, ask string, check func(string) bool) error {
	if given != "" {
		if check(given) {
			return nil
		}
		return Err(1441)
	}
	for range passwordTries {
		if err := prompt(s, ask); err != nil {
			return err
		}
		rec, err := s.ReadRecord(ctx, passwordRead)
		if err != nil {
			return err
		}
		if rec.Reason == termio.ReasonBreak {
			return Err(1441)
		}
		if check(string(rec.Data)) {
			return nil
		}
	}
	return Err(1441)
}

// hasAccount reports whether some user belongs to account a.
func hasAccount(users *auth.Users, a string) bool {
	if users == nil {
		return false
	}
	for _, n := range users.Names() {
		if strings.HasSuffix(n, "."+a) {
			return true
		}
	}
	return false
}

// redact leaves the passwords out of a HELLO's parameters, for the log.
func redact(rest string) string {
	var b strings.Builder
	skip := false
	for _, r := range rest {
		switch {
		case r == '/':
			skip = true
			b.WriteString("/***")
		case strings.ContainsRune(".,;", r):
			skip = false
			b.WriteRune(r)
		case !skip:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// writeLine writes a line, single spaced.
func writeLine(s *session.Session, text string) error {
	return s.WriteRecord([]byte(text), termio.Single)
}

// prompt writes p and leaves the cursor after it (carriage control
// %320, as MPE writes its prompts).
func prompt(s *session.Session, p string) error { return s.WriteRecord([]byte(p), termio.Prompt) }
