// Package auth holds pipelette's accounts while it runs. They exist only
// in pipelette's database: no host account is ever consulted or created.
//
// The table is replaced as a whole when the administrator changes an
// account (Replace), so a running listener sees the change at its next
// login without being restarted, and a login never sees half an update.
package auth

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"

	xssh "golang.org/x/crypto/ssh"

	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/secret"
)

// User is an account after login.
//
// An account is a name and an optional password (and SSH keys where the
// protocol takes them). One without a password and without keys is open:
// it logs on without a password, and any password given is accepted. One
// with keys and no password logs on only with a key.
type User struct {
	ID             int64
	Name           string
	Keys           []string
	Backend        string
	BackendOptions json.RawMessage
	// Term is the TERM a session gets when the client sends none.
	Term string
	// Charset is the account's character set (a charset id); empty: the
	// server's.
	Charset string
	hash    string
	keys    [][]byte // wire form of Keys, for comparison
}

// HasPassword reports whether the account has a password of its own.
func (u User) HasPassword() bool { return u.hash != "" }

// Open reports an account that logs on without a password: no password
// and no keys. A protocol asks it for none where it can say so (no
// Password: prompt, SSH "none", FTP 230 after USER), and takes any
// password where the client sends one anyway.
func (u User) Open() bool { return u.hash == "" && len(u.keys) == 0 }

// Users is the live account table.
type Users struct {
	cur *atomic.Pointer[table]
}

type table struct {
	byName map[string]User
}

// New builds a table from accounts.
func New(accounts []model.Account) (*Users, error) {
	us := &Users{cur: new(atomic.Pointer[table])}
	if err := us.Replace(accounts); err != nil {
		return nil, err
	}
	return us, nil
}

// Check reports what Replace would refuse in one account: an SSH key
// that does not parse.
func Check(a model.Account) error {
	_, err := build(a)
	return err
}

// Replace swaps the whole table. On error the table is unchanged.
func (us *Users) Replace(accounts []model.Account) error {
	t := &table{byName: make(map[string]User, len(accounts))}
	var errs []error
	for _, a := range accounts {
		u, err := build(a)
		if err != nil {
			errs = append(errs, fmt.Errorf("account %s: %w", a.Name, err))
			continue
		}
		t.byName[a.Name] = u
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	us.cur.Store(t)
	return nil
}

func build(a model.Account) (User, error) {
	u := User{
		ID:             a.ID,
		Name:           a.Name,
		Backend:        a.Backend,
		BackendOptions: a.BackendOptions,
		Term:           a.Term,
		Charset:        a.Charset,
		hash:           a.Password,
	}
	for i, k := range a.Keys {
		pk, _, _, _, err := xssh.ParseAuthorizedKey([]byte(k.Line))
		if err != nil {
			return User{}, fmt.Errorf("key %d: %w", i+1, err)
		}
		u.Keys = append(u.Keys, k.Line)
		u.keys = append(u.keys, pk.Marshal())
	}
	return u, nil
}

func (us *Users) table() *table {
	if t := us.cur.Load(); t != nil {
		return t
	}
	return &table{}
}

func (us *Users) get(name string) (User, bool) {
	u, ok := us.table().byName[name]
	return u, ok
}

// Lookup returns a user by name.
func (us *Users) Lookup(name string) (User, bool) { return us.get(name) }

// Password checks a name and password. An open account (User.Open)
// takes any password; one with keys and no password takes none.
func (us *Users) Password(name, password string) (User, bool) {
	u, ok := us.get(name)
	switch {
	case !ok:
		secret.Verify(dummy(), password)
		return User{}, false
	case u.Open():
		return u, true
	case u.hash == "":
		secret.Verify(dummy(), password)
		return User{}, false
	case secret.Verify(u.hash, password):
		return u, true
	}
	return User{}, false
}

// PublicKey checks a name and an SSH public key in wire form.
func (us *Users) PublicKey(name string, key []byte) (User, bool) {
	u, ok := us.get(name)
	if !ok {
		return User{}, false
	}
	for _, k := range u.keys {
		if bytes.Equal(k, key) {
			return u, true
		}
	}
	return User{}, false
}

// Names returns the account names, sorted.
func (us *Users) Names() []string {
	t := us.table()
	out := make([]string, 0, len(t.byName))
	for n := range t.byName {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Len is the number of accounts.
func (us *Users) Len() int { return len(us.Names()) }

// dummy is verified against when the name is unknown, so a wrong name
// costs the same time as a wrong password.
var dummy = sync.OnceValue(func() string {
	d, err := secret.Hash("pipelette: no such user")
	if err != nil {
		panic(err)
	}
	return d
})
