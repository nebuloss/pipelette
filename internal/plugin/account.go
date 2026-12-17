package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// AccountForm says what a protocol's accounts are: how the name reads,
// what the password is called and what having none means on this
// protocol, and whether they have SSH keys. Every protocol with accounts
// keeps one in its res/account.json, read with MustAccountForm; the admin
// UI draws an account's list, page and new-account dialog from it alone.
//
// An account is a name and an optional password (and SSH keys where the
// protocol takes them). Without a password it logs on without one,
// unless it has keys: then only a key signs it in.
type AccountForm struct {
	Name AccountName `json:"name"`
	// Password says what the password is called and what an account
	// without one does on this protocol.
	Password AccountPassword `json:"password"`
	// Keys, present only for a protocol that takes SSH public keys
	// (AuthPublicKey), says what they are.
	Keys *AccountKeys `json:"keys,omitempty"`
	// Logon names the protocol's own logon dialog, for the admin UI
	// ("MPE HELLO user.PIPELINE"); empty: the protocol's authentication
	// or the getty-style prompt.
	Logon string `json:"logon,omitempty"`
	// UnusedIf names the server options under which nobody signs in, so
	// the accounts go unused (a proxy's {"auth": "none"}), in show_if's
	// form: every named option has this value. Each names one of the
	// protocol's choice or bool options.
	UnusedIf map[string]any `json:"unused_if,omitempty"`
}

// AccountName is how an account's name reads.
type AccountName struct {
	// Label is the field's: "Name", "MPE user".
	Label string `json:"label"`
	// Help says what is allowed and how the account logs on.
	Help string `json:"help,omitempty"`
	// Example is a name as it should be written: "MANAGER".
	Example string `json:"example,omitempty"`
	// Check, when set, validates a name and returns it as it is stored
	// (upper case, say); none: any name pipelette takes.
	Check func(name string) (string, error) `json:"-"`
}

// AccountPassword is how an account's password reads.
type AccountPassword struct {
	// Label is the field's: "Password", "User password".
	Label string `json:"label"`
	// Help says where it is asked.
	Help string `json:"help,omitempty"`
	// None says, plainly, what an account without a password does on
	// this protocol: "No password: anyone who knows the name logs on...".
	None string `json:"none"`
}

// AccountKeys is how an account's SSH public keys read.
type AccountKeys struct {
	Label string `json:"label"`
	Help  string `json:"help,omitempty"`
}

// MustAccountForm parses a protocol's account.json and attaches its name
// check (nil: any name); it panics on a malformed file, which only a
// build with a broken resource can have.
func MustAccountForm(src []byte, check func(string) (string, error)) *AccountForm {
	var a AccountForm
	dec := json.NewDecoder(bytes.NewReader(src))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&a); err != nil {
		panic(fmt.Sprintf("account.json: %v", err))
	}
	a.Name.Check = check
	if err := a.validate(); err != nil {
		panic(fmt.Sprintf("account.json: %v", err))
	}
	return &a
}

func (a *AccountForm) validate() error {
	switch {
	case a.Name.Label == "":
		return errors.New("account name without a label")
	case a.Password.Label == "":
		return errors.New("account password without a label")
	case a.Password.None == "":
		return errors.New("account password without what having none means")
	case a.Keys != nil && a.Keys.Label == "":
		return errors.New("account keys without a label")
	}
	return nil
}

// CheckAccountName validates an account name for this protocol and
// returns it as stored. A protocol without a check of its own takes any
// name as it is.
func (i Info) CheckAccountName(name string) (string, error) {
	if i.Account == nil || i.Account.Name.Check == nil {
		return name, nil
	}
	return i.Account.Name.Check(name)
}
