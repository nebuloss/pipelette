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

	"github.com/nebuloss/pipelette/internal/charset"
	"github.com/nebuloss/pipelette/internal/secret"
)

// Defaults.
const (
	DefaultTransport = "tcp"
	DefaultBackend   = "shell"
	// FormBackend is what a block terminal (a 3270, a 5250) runs when the
	// backend chosen for it needs another device (a shell).
	FormBackend    = "forms"
	DefaultTerm    = "vt100"
	DefaultCharset = "utf-8"
)

// The global connection limit: every server's connections together,
// admin terminals and proxied ones included (Settings, Limits). A server's
// own MaxConns, when it has one, applies as well.
const (
	DefaultMaxConnsAll = 256
	MaxMaxConnsAll     = 100000
)

// CheckMaxConnsAll says why n cannot be the global connection limit.
func CheckMaxConnsAll(n int) error {
	if n < 1 || n > MaxMaxConnsAll {
		return fmt.Errorf("connections at most, all servers together: 1 to %d, not %d", MaxMaxConnsAll, n)
	}
	return nil
}

// Listener is a server: its addresses and the extensions serving them.
type Listener struct {
	// ID is the database key; 0 for a listener not stored yet.
	ID int64 `json:"id"`
	// UID is its stable public id (a UUID): the admin UI's URLs.
	UID string `json:"uid"`
	// Name identifies the listener in logs and in the admin UI; defaults
	// to "<proto>@<addr>" (the first address).
	Name string `json:"name"`
	// Enabled listeners are open; a disabled one is kept but closed.
	Enabled          bool            `json:"enabled"`
	Proto            string          `json:"proto"`
	Options          json.RawMessage `json:"options,omitempty"`
	Transport        string          `json:"transport"`
	TransportOptions json.RawMessage `json:"transport_options,omitempty"`
	// Addrs are where it listens, "host:port" each (the host empty for
	// every interface), all at once: 2323 on every interface and 23 on
	// 127.0.0.1, say. Addr is the first, for the clients that know only
	// one: given alone, it is the one address (normalAddrs).
	Addr  string   `json:"addr"`
	Addrs []string `json:"addrs"`
	// Backend, when set, is used whatever the user's own backend is.
	Backend        string          `json:"backend,omitempty"`
	BackendOptions json.RawMessage `json:"backend_options,omitempty"`
	// Term is the TERM used when the client sends none; with TermForce,
	// the TERM of every session, whatever the client asks for.
	Term      string `json:"term"`
	TermForce bool   `json:"term_force"`
	// Charset is the character set the host sends and reads on the
	// wire (package charset: "utf-8", "iso-8859-1", "cp850"...); every
	// session's unless its account has its own.
	Charset string `json:"charset"`
	// MaxConns bounds its concurrent connections; 0: no limit of its own,
	// only the global one (DefaultMaxConnsAll), which always applies.
	MaxConns int `json:"max_conns"`
}

// Normalize fills in the defaults.
func (l *Listener) Normalize() {
	l.Name = strings.TrimSpace(l.Name)
	l.normalAddrs()
	if l.Transport == "" {
		l.Transport = DefaultTransport
	}
	if l.Name == "" {
		l.Name = l.Proto + "@" + l.Addr
	}
	if l.Term == "" {
		l.Term = DefaultTerm
	}
	l.Charset = normalCharset(l.Charset)
	if l.Charset == "" {
		l.Charset = DefaultCharset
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
	if err := l.checkAddrs(); err != nil {
		errs = append(errs, err)
	}
	if l.MaxConns < 0 {
		errs = append(errs, errors.New("max_conns is negative"))
	}
	if _, err := charset.Check(l.Charset); err != nil {
		errs = append(errs, fmt.Errorf("charset: %w", err))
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

// Account is a login on one server (its Listener): each server has its
// own accounts, made on its page. No account exists on the host: accounts
// only live in pipelette's database.
type Account struct {
	ID int64 `json:"id"`
	// UID is its stable public id (a UUID): the admin UI's URLs.
	UID string `json:"uid"`
	// Listener is the ID of the server the account belongs to; set at
	// creation.
	Listener int64  `json:"listener_id"`
	Name     string `json:"name"`
	// Password is a stored hash (package secret), never a clear-text
	// password. Empty: no password; the account then logs on without one,
	// unless it has Keys, which are then its only way in.
	Password string `json:"-"`
	// Keys are SSH public keys in authorized_keys format.
	Keys []Key `json:"keys"`
	// Backend run after login unless the listener forces one; empty means
	// the default.
	Backend        string          `json:"backend,omitempty"`
	BackendOptions json.RawMessage `json:"backend_options,omitempty"`
	// Term is the TERM its sessions get when the client sends none, over
	// the server's; empty: the server's.
	Term string `json:"term,omitempty"`
	// Charset is the character set of its sessions, over the server's;
	// empty: the server's.
	Charset string `json:"charset,omitempty"`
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
	a.Charset = normalCharset(a.Charset)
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
	if a.Password != "" {
		if err := secret.Check(a.Password); err != nil {
			errs = append(errs, fmt.Errorf("password: %w", err))
		}
	}
	if err := CheckObject(a.BackendOptions); err != nil {
		errs = append(errs, fmt.Errorf("backend_options: %w", err))
	}
	if a.Charset != "" {
		if _, err := charset.Check(a.Charset); err != nil {
			errs = append(errs, fmt.Errorf("charset: %w", err))
		}
	}
	return errors.Join(errs...)
}

// normalCharset stores a character set by its id, whatever name or
// alias was given ("ISO-8859-1", "latin1": "iso-8859-1"); a name no set
// has is kept for Validate to report.
func normalCharset(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	if id, err := charset.Check(name); err == nil {
		return id
	}
	return name
}

// Open reports an account that logs on without a password: it has
// neither a password nor keys.
func (a Account) Open() bool { return a.Password == "" && len(a.Keys) == 0 }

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
