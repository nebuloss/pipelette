// Package model holds what the administrator edits while pipelette runs:
// listeners (an address and the extensions serving it) and accounts.
//
// Both live in the state database (package store) and reach the running
// server through package control. The core only interprets the generic
// fields here; each extension's own settings ("options",
// "transport_options", "backend_options") stay raw JSON and are decoded by
// the extension that owns them (plugin.DecodeOptions), so adding an
// extension never changes this package.
package model

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/nebuloss/pipelette/internal/secret"
)

// Defaults.
const (
	DefaultTransport = "tcp"
	DefaultBackend   = "shell"
	DefaultTerm      = "vt100"
	DefaultMaxConns  = 32
)

// Listener is one address and the extensions serving it.
type Listener struct {
	// ID is the database key; 0 for a listener not stored yet.
	ID int64 `json:"id"`
	// Name identifies the listener in logs and in the admin UI; defaults
	// to "<proto>@<addr>".
	Name string `json:"name"`
	// Enabled listeners are open; a disabled one is kept but closed.
	Enabled          bool            `json:"enabled"`
	Proto            string          `json:"proto"`
	Options          json.RawMessage `json:"options,omitempty"`
	Transport        string          `json:"transport"`
	TransportOptions json.RawMessage `json:"transport_options,omitempty"`
	Addr             string          `json:"addr"`
	// Backend, when set, is used whatever the user's own backend is.
	Backend        string          `json:"backend,omitempty"`
	BackendOptions json.RawMessage `json:"backend_options,omitempty"`
	// Term is the TERM used when the protocol carries none.
	Term string `json:"term"`
	// MaxConns bounds concurrent connections.
	MaxConns int `json:"max_conns"`
	// AccountsOnly limits sign-in to Accounts (account IDs, of this
	// server's type). Off, the default: every account of the type signs
	// in, including those added later.
	AccountsOnly bool    `json:"accounts_only"`
	Accounts     []int64 `json:"accounts"`
}

// Normalize fills in the defaults.
func (l *Listener) Normalize() {
	l.Name = strings.TrimSpace(l.Name)
	l.Addr = strings.TrimSpace(l.Addr)
	if l.Transport == "" {
		l.Transport = DefaultTransport
	}
	if l.Accounts == nil {
		l.Accounts = []int64{}
	}
	if l.Name == "" {
		l.Name = l.Proto + "@" + l.Addr
	}
	if l.MaxConns == 0 {
		l.MaxConns = DefaultMaxConns
	}
	if l.Term == "" {
		l.Term = DefaultTerm
	}
	l.Options = compact(l.Options)
	l.TransportOptions = compact(l.TransportOptions)
	l.BackendOptions = compact(l.BackendOptions)
}

// Validate checks what the core understands. Extension names and options
// are checked by the server, which knows the registries.
func (l Listener) Validate() error {
	var errs []error
	if err := checkName(l.Name); err != nil {
		errs = append(errs, err)
	}
	if l.Proto == "" {
		errs = append(errs, errors.New("proto is required"))
	}
	if l.Addr == "" {
		errs = append(errs, errors.New("addr is required"))
	}
	if l.MaxConns < 0 {
		errs = append(errs, errors.New("max_conns is negative"))
	}
	for _, f := range []struct {
		name string
		raw  json.RawMessage
	}{{"options", l.Options}, {"transport_options", l.TransportOptions}, {"backend_options", l.BackendOptions}} {
		if err := CheckObject(f.raw); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", f.name, err))
		}
	}
	return errors.Join(errs...)
}

// Account is a login on every server of one type (its Proto): SSH
// accounts are known to every SSH server, telnet accounts to every telnet
// server. No account exists on the host: accounts only live in
// pipelette's database.
type Account struct {
	ID int64 `json:"id"`
	// Proto is the server type the account belongs to (a protocol with
	// accounts: plugin.Info.Auth not empty). Set at creation.
	Proto string `json:"proto"`
	Name  string `json:"name"`
	// Password is a stored hash (package secret), never a clear-text
	// password. Empty: no password login.
	Password string `json:"-"`
	// Guest accepts any password, or none where the protocol allows it.
	Guest bool `json:"guest"`
	// Keys are SSH public keys in authorized_keys format.
	Keys []Key `json:"keys"`
	// Backend run after login unless the listener forces one; empty means
	// the default.
	Backend        string          `json:"backend,omitempty"`
	BackendOptions json.RawMessage `json:"backend_options,omitempty"`
}

// Key is one SSH public key of an account.
type Key struct {
	ID int64 `json:"id"`
	// Line is the key in authorized_keys format.
	Line string `json:"line"`
}

// Normalize trims what the user typed.
func (a *Account) Normalize() {
	a.Name = strings.TrimSpace(a.Name)
	a.BackendOptions = compact(a.BackendOptions)
	for i := range a.Keys {
		a.Keys[i].Line = strings.TrimSpace(a.Keys[i].Line)
	}
}

// Validate checks the account on its own. Key syntax and the backend name
// are checked by auth and the server.
func (a Account) Validate() error {
	var errs []error
	if err := checkName(a.Name); err != nil {
		errs = append(errs, err)
	}
	if a.Proto == "" {
		errs = append(errs, errors.New("proto (the server type) is required"))
	}
	switch {
	case a.Guest && a.Password != "":
		errs = append(errs, errors.New("a guest has no password"))
	case a.Password != "":
		if err := secret.Check(a.Password); err != nil {
			errs = append(errs, fmt.Errorf("password: %w", err))
		}
	}
	if err := CheckObject(a.BackendOptions); err != nil {
		errs = append(errs, fmt.Errorf("backend_options: %w", err))
	}
	return errors.Join(errs...)
}

// CanLogIn reports whether some login method is configured. An account
// that cannot log in is allowed (it is being set up), but the UI says so.
func (a Account) CanLogIn() bool { return a.Guest || a.Password != "" || len(a.Keys) > 0 }

func checkName(n string) error {
	if n == "" {
		return errors.New("name is required")
	}
	if len(n) > 64 {
		return fmt.Errorf("invalid name %q: at most 64 characters", n)
	}
	for _, r := range n {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return fmt.Errorf("invalid name %q: no space or control character", n)
		}
	}
	return nil
}

// CheckObject accepts empty, null or a JSON object.
func CheckObject(raw json.RawMessage) error {
	t := bytes.TrimSpace(raw)
	if isEmpty(t) {
		return nil
	}
	if t[0] != '{' || !json.Valid(t) {
		return errors.New("must be a JSON object")
	}
	return nil
}

func isEmpty(t []byte) bool {
	return len(t) == 0 || bytes.Equal(t, []byte("null")) || bytes.Equal(t, []byte("{}"))
}

// compact stores options without their whitespace, and none at all when
// they are empty, so "{}" and "" mean the same and compare the same.
func compact(raw json.RawMessage) json.RawMessage {
	t := bytes.TrimSpace(raw)
	if isEmpty(t) {
		return nil
	}
	var b bytes.Buffer
	if json.Compact(&b, t) != nil {
		return raw // invalid: Validate reports it
	}
	return b.Bytes()
}
