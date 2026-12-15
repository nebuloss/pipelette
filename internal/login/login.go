// Package login asks for a name and password over a session, for the
// protocols that have no authentication of their own (raw TCP, telnet,
// rlogin, SUPDUP). The prompts imitate getty and login(1).
package login

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/nebuloss/pipelette/internal/auth"
	"github.com/nebuloss/pipelette/internal/ldisc"
	"github.com/nebuloss/pipelette/internal/session"
)

// ErrFailed is returned after the last failed attempt.
var ErrFailed = errors.New("login: too many failures")

// Options tune the dialog.
type Options struct {
	// Banner is written before the first prompt.
	Banner string
	// User is a name the protocol already carried (rlogin header, telnet
	// NEW-ENVIRON USER); only the password is asked for it, and none for
	// a guest account.
	User string
	// Attempts before giving up; 0 means 3.
	Attempts int
	// Delay after a failure; 0 means 1 second.
	Delay time.Duration
}

// Prompt runs the dialog and records the user on the session.
func Prompt(ctx context.Context, s *session.Session, users *auth.Users, opt Options) (auth.User, error) {
	if opt.Attempts <= 0 {
		opt.Attempts = 3
	}
	if opt.Delay <= 0 {
		opt.Delay = time.Second
	}
	ld := s.LD()
	saved := ld.Modes()
	defer ld.SetModes(saved)
	cooked := saved
	cooked.Set(ldisc.ICANON|ldisc.ECHO|ldisc.ISIG|ldisc.OPOST|ldisc.ONLCR, true)
	ld.SetModes(cooked)

	if opt.Banner != "" {
		fmt.Fprint(s, opt.Banner)
	}
	// The admin terminal, signed in already: no prompt.
	if name, ok := auth.SignedIn(s.Remote()); ok {
		if u, ok := users.Lookup(name); ok {
			s.SetUser(u.Name)
			s.Log().Info("User signed in", "user", u.Name, "method", "admin")
			return u, nil
		}
	}
	name := opt.User
	for attempt := 1; attempt <= opt.Attempts; attempt++ {
		if name == "" {
			fmt.Fprint(s, "login: ")
			line, err := readLine(s)
			if err != nil {
				return auth.User{}, err
			}
			name = strings.TrimSpace(line)
			if name == "" {
				attempt--
				continue
			}
		}
		if u, ok := users.Lookup(name); ok && u.Guest {
			s.SetUser(u.Name)
			return u, nil
		}
		silent := cooked
		silent.Set(ldisc.ECHO, false)
		silent.Set(ldisc.ECHONL, true)
		ld.SetModes(silent)
		fmt.Fprint(s, "Password: ")
		password, err := readLine(s)
		ld.SetModes(cooked)
		if err != nil {
			return auth.User{}, err
		}
		if u, ok := users.Password(name, password); ok {
			s.SetUser(u.Name)
			return u, nil
		}
		s.Log().Warn("A login failed", "user", name, "attempt", attempt)
		select {
		case <-time.After(opt.Delay):
		case <-ctx.Done():
			return auth.User{}, ctx.Err()
		case <-s.Done():
			return auth.User{}, errors.New("session closed")
		}
		fmt.Fprint(s, "\nLogin incorrect\n")
		name = ""
	}
	return auth.User{}, ErrFailed
}

// readLine retries after ^C, as login(1) restarts its prompt.
func readLine(s *session.Session) (string, error) {
	for {
		line, err := s.ReadLine()
		if errors.Is(err, ldisc.ErrInterrupted) {
			fmt.Fprint(s, "\n")
			continue
		}
		return line, err
	}
}
