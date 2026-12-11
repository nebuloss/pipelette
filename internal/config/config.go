// Package config reads pipelette's JSON configuration.
//
// The core only interprets the generic fields. Each extension's own
// settings ("options", "transport_options", "backend_options") stay raw
// JSON here and are decoded by the extension that owns them, so adding an
// extension never changes this package.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/nebuloss/pipelette/internal/secret"
)

// Version is the configuration format this build reads.
const Version = 1

// Config is the whole file.
type Config struct {
	Version   int        `json:"version"`
	Log       Log        `json:"log"`
	Files     Files      `json:"files"`
	Users     []User     `json:"users"`
	Listeners []Listener `json:"listeners"`
}

// Log configures logging.
type Log struct {
	// Level: debug, info (default), warn, error.
	Level string `json:"level,omitempty"`
	// Format: text (default) or json.
	Format string `json:"format,omitempty"`
	// File to append to; empty means standard error.
	File string `json:"file,omitempty"`
}

// Files configures the in-memory file system every session gets.
type Files struct {
	// QuotaBytes is what one session may upload; 0 means 64 MiB.
	QuotaBytes int64 `json:"quota_bytes,omitempty"`
}

// User is an account. No account exists on the host: users only live here.
type User struct {
	Name string `json:"name"`
	// Password is a stored hash (`pipelette hash-password`), never a
	// clear-text password.
	Password string `json:"password,omitempty"`
	// Guest accepts any password, or none where the protocol allows it.
	Guest bool `json:"guest,omitempty"`
	// Keys are SSH public keys in authorized_keys format.
	Keys []string `json:"keys,omitempty"`
	// Backend run after login unless the listener forces one.
	Backend        string          `json:"backend,omitempty"`
	BackendOptions json.RawMessage `json:"backend_options,omitempty"`
}

// Listener is one address and the extensions serving it.
type Listener struct {
	// Name identifies the listener in logs; defaults to "<proto>@<addr>".
	Name             string          `json:"name,omitempty"`
	Proto            string          `json:"proto"`
	Options          json.RawMessage `json:"options,omitempty"`
	Transport        string          `json:"transport,omitempty"`
	TransportOptions json.RawMessage `json:"transport_options,omitempty"`
	Addr             string          `json:"addr"`
	// Backend, when set, is used whatever the user's own backend is.
	Backend        string          `json:"backend,omitempty"`
	BackendOptions json.RawMessage `json:"backend_options,omitempty"`
	Term           Term            `json:"term,omitempty"`
	// MaxConns bounds concurrent connections; 0 means 32.
	MaxConns int `json:"max_conns,omitempty"`
}

// Term configures terminal type selection.
type Term struct {
	// Default TERM when the protocol carries none.
	Default string `json:"default,omitempty"`
}

// Defaults.
const (
	DefaultTransport = "tcp"
	DefaultBackend   = "shell"
	DefaultTerm      = "vt100"
	DefaultMaxConns  = 32
	DefaultQuota     = 64 << 20
)

// Load reads and validates a file.
func Load(path string) (*Config, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	c, err := Parse(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

// Parse decodes strictly (unknown fields are errors), applies defaults
// and validates.
func Parse(r io.Reader) (*Config, error) {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	var c Config
	if err := dec.Decode(&c); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, errors.New("trailing data after the configuration object")
	}
	if err := c.Finish(); err != nil {
		return nil, err
	}
	return &c, nil
}

// Finish applies the defaults and validates; Parse calls it, tests that
// build a Config in Go call it themselves.
func (c *Config) Finish() error {
	c.applyDefaults()
	return c.Validate()
}

func (c *Config) applyDefaults() {
	if c.Files.QuotaBytes == 0 {
		c.Files.QuotaBytes = DefaultQuota
	}
	for i := range c.Listeners {
		l := &c.Listeners[i]
		if l.Transport == "" {
			l.Transport = DefaultTransport
		}
		if l.Name == "" {
			l.Name = l.Proto + "@" + l.Addr
		}
		if l.MaxConns == 0 {
			l.MaxConns = DefaultMaxConns
		}
		if l.Term.Default == "" {
			l.Term.Default = DefaultTerm
		}
	}
}

// Validate checks everything the core understands. Extension names and
// options are checked by the server, which knows the registries.
func (c *Config) Validate() error {
	var errs []error
	if c.Version != Version {
		errs = append(errs, fmt.Errorf("version is %d, this build reads version %d", c.Version, Version))
	}
	switch strings.ToLower(c.Log.Level) {
	case "", "debug", "info", "warn", "error":
	default:
		errs = append(errs, fmt.Errorf("log.level %q: use debug, info, warn or error", c.Log.Level))
	}
	switch c.Log.Format {
	case "", "text", "json":
	default:
		errs = append(errs, fmt.Errorf("log.format %q: use text or json", c.Log.Format))
	}
	if c.Files.QuotaBytes < 0 {
		errs = append(errs, errors.New("files.quota_bytes is negative"))
	}
	users := map[string]bool{}
	for i, u := range c.Users {
		where := fmt.Sprintf("users[%d]", i)
		if u.Name == "" || strings.ContainsAny(u.Name, " \t\r\n:/\x00") {
			errs = append(errs, fmt.Errorf("%s: invalid name %q", where, u.Name))
		}
		if users[u.Name] {
			errs = append(errs, fmt.Errorf("%s: user %q defined twice", where, u.Name))
		}
		users[u.Name] = true
		switch {
		case u.Guest && u.Password != "":
			errs = append(errs, fmt.Errorf("%s (%s): a guest has no password", where, u.Name))
		case !u.Guest && u.Password == "" && len(u.Keys) == 0:
			errs = append(errs, fmt.Errorf("%s (%s): no password, no key and not a guest", where, u.Name))
		case u.Password != "":
			if err := secret.Check(u.Password); err != nil {
				errs = append(errs, fmt.Errorf("%s (%s): password: %w", where, u.Name, err))
			}
		}
		if err := checkRaw(u.BackendOptions); err != nil {
			errs = append(errs, fmt.Errorf("%s (%s): backend_options: %w", where, u.Name, err))
		}
	}
	if len(c.Listeners) == 0 {
		errs = append(errs, errors.New("no listeners"))
	}
	names := map[string]bool{}
	for i, l := range c.Listeners {
		where := fmt.Sprintf("listeners[%d] (%s)", i, l.Name)
		if l.Proto == "" {
			errs = append(errs, fmt.Errorf("%s: proto is required", where))
		}
		if l.Addr == "" {
			errs = append(errs, fmt.Errorf("%s: addr is required", where))
		}
		if names[l.Name] {
			errs = append(errs, fmt.Errorf("%s: name used twice", where))
		}
		names[l.Name] = true
		if l.MaxConns < 0 {
			errs = append(errs, fmt.Errorf("%s: max_conns is negative", where))
		}
		for field, raw := range map[string]json.RawMessage{"options": l.Options, "transport_options": l.TransportOptions, "backend_options": l.BackendOptions} {
			if err := checkRaw(raw); err != nil {
				errs = append(errs, fmt.Errorf("%s: %s: %w", where, field, err))
			}
		}
	}
	return errors.Join(errs...)
}

func checkRaw(raw json.RawMessage) error {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || bytes.Equal(t, []byte("null")) {
		return nil
	}
	if t[0] != '{' {
		return errors.New("must be a JSON object")
	}
	return nil
}

// Decode decodes an extension's raw options into v strictly. Empty or
// null options leave v untouched, so v should hold the defaults.
func Decode(raw json.RawMessage, v any) error {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || bytes.Equal(t, []byte("null")) {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(t))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("trailing data after the options object")
	}
	return nil
}
