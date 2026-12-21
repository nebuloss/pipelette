// Package plugin holds the registries every pipelette extension registers
// into, and the metadata each registration carries.
//
// Extensions register themselves from an init function; the package
// internal/plugins imports every built-in extension, the same pattern as
// database/sql drivers. Nothing outside the registries knows the list of
// extensions.
package plugin

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// Maturity says how far an extension can be trusted.
type Maturity string

const (
	Experimental Maturity = "experimental"
	Stable       Maturity = "stable"
)

// AuthMethod is a way an account signs in. On every protocol with
// accounts, one without a password (and without keys) logs on without
// one (AccountForm).
type AuthMethod string

const (
	AuthPassword  AuthMethod = "password"
	AuthPublicKey AuthMethod = "publickey"
)

// HasAuth reports whether the protocol accepts a method.
func (i Info) HasAuth(m AuthMethod) bool {
	for _, a := range i.Auth {
		if a == m {
			return true
		}
	}
	return false
}

// Spec is a document an extension implements: an RFC, an IETF draft, a
// manufacturer's manual.
type Spec struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	URL   string `json:"url,omitempty"`
}

func (s Spec) String() string {
	if s.Title == "" {
		return s.ID
	}
	return s.ID + " (" + s.Title + ")"
}

// Info is the metadata of a registration.
type Info struct {
	// Name is the key used in the configuration: lower case letters,
	// digits and dashes.
	Name string `json:"name"`
	// Summary is one line for `pipelette list`.
	Summary string `json:"summary"`
	// Specs lists the documents implemented.
	Specs []Spec `json:"specs,omitempty"`
	// Reference replaces Specs when no specification exists, and says
	// what is followed instead.
	Reference string   `json:"reference,omitempty"`
	Maturity  Maturity `json:"maturity"`
	// Options describes the extension's options for the admin UI
	// (MustFields of its options.json); none for an extension without
	// options.
	Options []Field `json:"options,omitempty"`
	// Auth, for a protocol, is how its accounts sign in. Empty: the
	// protocol has no accounts (the small services). Each server has
	// its own accounts.
	Auth []AuthMethod `json:"auth,omitempty"`
	// Account, for a protocol with accounts (and only for one), says
	// what its accounts are: the name's form and check, the password's
	// wording, SSH keys where AuthPublicKey is accepted (account.go).
	Account *AccountForm `json:"account,omitempty"`
	// Native, for a protocol, lists the devices it carries natively
	// beyond the stream (landing.go): "record" for a terminal that edits
	// lines itself. A backend on another device runs on the stream, the
	// server emulating the device.
	Native []Device `json:"native,omitempty"`
	// Server, for a protocol, says how the admin UI offers its servers
	// (title, group, usual port, starting terminal type): required in
	// the Protocols registry.
	Server *ServerMeta `json:"server,omitempty"`
	// Landing, for a backend, says what a session lands in: required in
	// the Backends registry.
	Landing *Landing `json:"landing,omitempty"`
	// Family, for a terminal type, is the heading it is listed under
	// (TerminalFamilies).
	Family Family `json:"family,omitempty"`
	// Aliases, for a terminal type, are the other TERM values it answers;
	// for a character set, the other names it is known by.
	Aliases []string `json:"aliases,omitempty"`
	// Charset, for a character set, is its name, title and group.
	Charset *CharsetMeta `json:"charset,omitempty"`
	// Features, for a terminal type, are what it can draw
	// (screen.Features: "colors-8", "line-drawing", "soft-labels"...).
	Features []string `json:"features,omitempty"`
	// Displays, for a telnet block mode, are the display terminal types
	// it serves, which the admin terminal can be (MustDisplays).
	Displays []Display `json:"displays,omitempty"`
}

var nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// Validate checks the metadata is complete.
func (i Info) Validate() error {
	if !nameRE.MatchString(i.Name) {
		return fmt.Errorf("invalid name %q: lower case letters, digits and dashes", i.Name)
	}
	if strings.TrimSpace(i.Summary) == "" {
		return fmt.Errorf("%s: empty summary", i.Name)
	}
	if len(i.Specs) == 0 && strings.TrimSpace(i.Reference) == "" {
		return fmt.Errorf("%s: no specification and no reference", i.Name)
	}
	for _, s := range i.Specs {
		if strings.TrimSpace(s.ID) == "" {
			return fmt.Errorf("%s: specification without an id", i.Name)
		}
	}
	for _, m := range i.Auth {
		switch m {
		case AuthPassword, AuthPublicKey:
		default:
			return fmt.Errorf("%s: unknown auth method %q", i.Name, m)
		}
	}
	switch {
	case i.Account == nil && len(i.Auth) > 0:
		return fmt.Errorf("%s: accounts without an account form", i.Name)
	case i.Account != nil && len(i.Auth) == 0:
		return fmt.Errorf("%s: an account form without accounts", i.Name)
	case i.Account != nil:
		if err := i.Account.validate(); err != nil {
			return fmt.Errorf("%s: %w", i.Name, err)
		}
		if (i.Account.Keys != nil) != i.HasAuth(AuthPublicKey) {
			return fmt.Errorf("%s: the account form has keys exactly when publickey is accepted", i.Name)
		}
	}
	switch i.Maturity {
	case Experimental, Stable:
	default:
		return fmt.Errorf("%s: unknown maturity %q", i.Name, i.Maturity)
	}
	if err := i.validateKinds(); err != nil {
		return fmt.Errorf("%s: %w", i.Name, err)
	}
	return nil
}

// Registry maps names to values of one kind of extension.
type Registry[T any] struct {
	kind    string
	mu      sync.RWMutex
	entries map[string]entry[T]
	// off: turned off in the admin's Settings. Lookup refuses them and
	// Names leaves them out; Infos still lists them, for the switches.
	off map[string]bool
	// require, if set, is the kind's own check of an Info (a backend's
	// Landing), on top of Info.Validate.
	require func(Info) error
}

// ErrOff is wrapped by Lookup for an extension turned off in Settings.
var ErrOff = errors.New("turned off in Settings")

type entry[T any] struct {
	info  Info
	value T
}

// NewRegistry returns an empty registry; kind names it in messages.
func NewRegistry[T any](kind string) *Registry[T] {
	return &Registry[T]{kind: kind, entries: map[string]entry[T]{}}
}

// Kind is the kind of extension the registry holds.
func (r *Registry[T]) Kind() string { return r.kind }

// Register adds an extension. It panics on invalid metadata or a
// duplicate name: both are programming errors found at start-up.
func (r *Registry[T]) Register(info Info, value T) {
	if err := r.Check(info); err != nil {
		panic(fmt.Sprintf("plugin: %s: %v", r.kind, err))
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.entries[info.Name]; dup {
		panic(fmt.Sprintf("plugin: %s %q registered twice", r.kind, info.Name))
	}
	r.entries[info.Name] = entry[T]{info: info, value: value}
}

// Check validates metadata as Register does: Info.Validate, and what
// this kind requires of it.
func (r *Registry[T]) Check(info Info) error {
	if err := info.Validate(); err != nil {
		return err
	}
	if r.require != nil {
		if err := r.require(info); err != nil {
			return fmt.Errorf("%s: %w", info.Name, err)
		}
	}
	return nil
}

// Lookup returns the extension registered under name. The error lists
// the registered names.
func (r *Registry[T]) Lookup(name string) (T, Info, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.entries[name]
	if !ok {
		var zero T
		return zero, Info{}, fmt.Errorf("unknown %s %q (registered: %s)", r.kind, name, strings.Join(r.namesLocked(), ", "))
	}
	if r.off[name] {
		var zero T
		return zero, Info{}, fmt.Errorf("%s %s: %w", r.kind, name, ErrOff)
	}
	return e.value, e.info, nil
}

// Info is an extension's metadata, turned off or not.
func (r *Registry[T]) Info(name string) (Info, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.entries[name]
	return e.info, ok
}

// SetOff turns off the extensions named (and on every other one). Names
// not registered are ignored: a build without them.
func (r *Registry[T]) SetOff(names []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.off = map[string]bool{}
	for _, n := range names {
		if _, ok := r.entries[n]; ok {
			r.off[n] = true
		}
	}
}

// Off lists the extensions turned off, sorted.
func (r *Registry[T]) Off() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := []string{}
	for _, n := range r.namesLocked() {
		if r.off[n] {
			out = append(out, n)
		}
	}
	return out
}

// Infos returns the metadata of every registration, sorted by name.
func (r *Registry[T]) Infos() []Info {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Info, 0, len(r.entries))
	for _, n := range r.namesLocked() {
		out = append(out, r.entries[n].info)
	}
	return out
}

// Names returns the names of the extensions turned on, sorted.
func (r *Registry[T]) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := []string{}
	for _, n := range r.namesLocked() {
		if !r.off[n] {
			out = append(out, n)
		}
	}
	return out
}

func (r *Registry[T]) namesLocked() []string {
	names := make([]string, 0, len(r.entries))
	for n := range r.entries {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Lister is the part of a registry `pipelette list` and the test kit need.
type Lister interface {
	Kind() string
	Infos() []Info
	// Info, SetOff and Off are the admin's switches (Settings).
	Info(name string) (Info, bool)
	SetOff(names []string)
	Off() []string
	// Check validates metadata as Register does.
	Check(info Info) error
}
