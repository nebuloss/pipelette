package form

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	"github.com/nebuloss/pipelette/internal/auth"
	"github.com/nebuloss/pipelette/internal/session"
)

// Hooks let a terminal's protocol add to an application without the
// application knowing the wire.
type Hooks struct {
	// Command, if set, is offered what the user typed on a command line
	// (the menu's option field) first; handled reports whether it was
	// the protocol's (3270: IND$FILE), msg is then the line to show.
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

// App is a form application: it runs until the user leaves or the
// terminal goes.
type App func(ctx context.Context, t Terminal, s Session) error

var (
	appsMu sync.RWMutex
	apps   = map[string]App{}
)

// RegisterApp makes an application available to form terminals by
// name. Protocols run applications by name (Run), so a protocol never
// imports one; the application's package registers itself from init.
func RegisterApp(name string, a App) {
	appsMu.Lock()
	defer appsMu.Unlock()
	if _, dup := apps[name]; dup {
		panic("form: application " + name + " registered twice")
	}
	apps[name] = a
}

// Run runs the application name on t.
func Run(ctx context.Context, name string, t Terminal, s Session) error {
	appsMu.RLock()
	a, ok := apps[name]
	appsMu.RUnlock()
	if !ok {
		return fmt.Errorf("form: no application %q linked in", name)
	}
	if s.Log == nil {
		s.Log = slog.New(slog.DiscardHandler)
	}
	return a(ctx, t, s)
}
