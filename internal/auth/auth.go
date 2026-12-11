// Package auth holds pipelette's accounts. They exist only in the
// configuration: no host account is ever consulted or created.
package auth

import (
	"encoding/json"
	"sort"
	"sync"

	"github.com/nebuloss/pipelette/internal/config"
	"github.com/nebuloss/pipelette/internal/secret"
)

// User is an account after login.
type User struct {
	Name           string
	Guest          bool
	Keys           []string
	Backend        string
	BackendOptions json.RawMessage
	hash           string
}

// HasPassword reports whether the user can log in with a password.
func (u User) HasPassword() bool { return u.hash != "" || u.Guest }

// Users is the account table.
type Users struct {
	byName map[string]User
}

// New builds the table from the configuration (already validated).
func New(cfg []config.User) (*Users, error) {
	us := &Users{byName: make(map[string]User, len(cfg))}
	for _, c := range cfg {
		us.byName[c.Name] = User{
			Name:           c.Name,
			Guest:          c.Guest,
			Keys:           c.Keys,
			Backend:        c.Backend,
			BackendOptions: c.BackendOptions,
			hash:           c.Password,
		}
	}
	return us, nil
}

// Lookup returns a user by name.
func (us *Users) Lookup(name string) (User, bool) {
	u, ok := us.byName[name]
	return u, ok
}

// Password checks a name and password.
func (us *Users) Password(name, password string) (User, bool) {
	u, ok := us.byName[name]
	switch {
	case !ok:
		secret.Verify(dummy(), password)
		return User{}, false
	case u.Guest:
		return u, true
	case u.hash == "":
		secret.Verify(dummy(), password)
		return User{}, false
	case secret.Verify(u.hash, password):
		return u, true
	}
	return User{}, false
}

// Names returns the account names, sorted.
func (us *Users) Names() []string {
	out := make([]string, 0, len(us.byName))
	for n := range us.byName {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Len is the number of accounts.
func (us *Users) Len() int { return len(us.byName) }

// dummy is verified against when the name is unknown, so a wrong name
// costs the same time as a wrong password.
var dummy = sync.OnceValue(func() string {
	d, err := secret.Hash("pipelette: no such user")
	if err != nil {
		panic(err)
	}
	return d
})
