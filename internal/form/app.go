package form

import (
	"context"
	"errors"
	"log/slog"
	"sync"

	"github.com/nebuloss/pipelette/internal/auth"
	"github.com/nebuloss/pipelette/internal/session"
)

// Hooks let a terminal add to an application without the application
// knowing it (a Hooker's).
type Hooks struct {
	// Command, if set, is offered what the user typed on a command line
	// (the menu's option field) first; handled reports whether it was
	// the terminal's (3270: IND$FILE), msg is then the line to show.
	Command func(ctx context.Context, cmd string) (msg string, handled bool)
	// Vars are added to every panel's variables (3270: INDFILE, the
	// command's usage).
	Vars map[string]string
}

// Session is what a form application runs with besides its terminal.
type Session struct {
	// S is the session the terminal belongs to; it may be nil (tests).
	S *session.Session
	// Users checks a sign-on; nil refuses every one.
	Users *auth.Users
	// User is who is signed on already ("" for nobody).
	User string
	// SignOn: with no User, ask for one; else end at once.
	SignOn bool
	// UserHint fills the sign-on panel's user field (5250: USER from
	// NEW-ENVIRON); Message is shown on it first (a refused automatic
	// sign-on).
	UserHint, Message string
	Hooks             Hooks
	Log               *slog.Logger
}

// SignOnFunc runs an application's sign-on panel alone on t: the user
// signed on, "" when the user left the panel.
type SignOnFunc func(ctx context.Context, t Terminal, s Session) (string, error)

var (
	signOnMu sync.RWMutex
	signOn   SignOnFunc
)

// RegisterSignOn makes f the sign-on of block terminals (the forms
// application's panel), which their protocol runs before the backend
// (SignOn) without importing the application; the application's package
// registers it from init.
func RegisterSignOn(f SignOnFunc) {
	signOnMu.Lock()
	defer signOnMu.Unlock()
	if signOn != nil {
		panic("form: a sign-on is registered twice")
	}
	signOn = f
}

// SignOn runs the registered sign-on on t.
func SignOn(ctx context.Context, t Terminal, s Session) (string, error) {
	signOnMu.RLock()
	f := signOn
	signOnMu.RUnlock()
	if f == nil {
		return "", errors.New("form: no sign-on linked in")
	}
	if s.Log == nil {
		s.Log = slog.New(slog.DiscardHandler)
	}
	return f(ctx, t, s)
}
