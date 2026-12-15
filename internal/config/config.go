// Package config reads pipelette.yaml: the settings of the process itself
// (where its state lives, logging, the admin UI and its password).
//
// pipelette never writes this file, so comments in it survive. What the
// administrator changes while pipelette runs (listeners and accounts) is
// not here: it lives in the state database (package store) and is edited
// in the admin UI.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/nebuloss/pipelette/internal/secret"
)

// Config is the whole file. Every field is optional.
type Config struct {
	// StateDir holds the database, host keys and certificates. The -state
	// flag overrides it.
	StateDir string `yaml:"state_dir"`
	Log      Log    `yaml:"log"`
	Admin    Admin  `yaml:"admin"`
	Files    Files  `yaml:"files"`
}

// Log configures logging.
type Log struct {
	// Level: debug, info (default), warn, error.
	Level string `yaml:"level"`
	// Format: text (default) or json.
	Format string `yaml:"format"`
	// File to append to; empty means standard error.
	File string `yaml:"file"`
}

// Admin configures the admin UI and API.
type Admin struct {
	// Listen is the address of the admin UI; empty turns it off.
	Listen string `yaml:"listen"`
	// Password is the admin password as a stored hash
	// (`pipelette hash-password`), never in clear.
	Password string `yaml:"password"`
	// SessionHours is how long a sign-in lasts without use; 0 means 8.
	SessionHours int `yaml:"session_hours"`
	// SecureCookie marks the sign-in cookie Secure: browsers send it over
	// HTTPS only. On when the UI is reached through an HTTPS proxy.
	SecureCookie bool `yaml:"secure_cookie"`
}

// Files configures the in-memory file system every session gets.
type Files struct {
	// QuotaBytes is what one session may upload; 0 means 64 MiB.
	QuotaBytes int64 `yaml:"quota_bytes"`
}

// Defaults.
const (
	DefaultStateDir     = "/var/lib/pipelette"
	DefaultQuota        = 64 << 20
	DefaultSessionHours = 8
)

// Load reads and validates a file.
func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c, err := Parse(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

// Parse decodes strictly (unknown fields are errors), applies defaults
// and validates. An empty document is the defaults.
func Parse(r io.Reader) (*Config, error) {
	dec := yaml.NewDecoder(r)
	dec.KnownFields(true)
	var c Config
	if err := dec.Decode(&c); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, errors.New("more than one YAML document")
	}
	c.applyDefaults()
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

func (c *Config) applyDefaults() {
	if c.StateDir == "" {
		c.StateDir = DefaultStateDir
	}
	if c.Files.QuotaBytes == 0 {
		c.Files.QuotaBytes = DefaultQuota
	}
	if c.Admin.SessionHours == 0 {
		c.Admin.SessionHours = DefaultSessionHours
	}
}

// Validate checks every field.
func (c *Config) Validate() error {
	var errs []error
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
	if c.Admin.SessionHours < 0 {
		errs = append(errs, errors.New("admin.session_hours is negative"))
	}
	if c.Admin.Listen != "" {
		if _, _, err := net.SplitHostPort(c.Admin.Listen); err != nil {
			errs = append(errs, fmt.Errorf("admin.listen: %w", err))
		}
		if c.Admin.Password == "" {
			errs = append(errs, errors.New("admin.password is required when admin.listen is set (pipelette hash-password)"))
		}
	}
	if c.Admin.Password != "" {
		if err := secret.Check(c.Admin.Password); err != nil {
			errs = append(errs, fmt.Errorf("admin.password: %w (store the output of pipelette hash-password, not the password)", err))
		}
	}
	return errors.Join(errs...)
}
