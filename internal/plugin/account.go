package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// AccountName says, for a protocol whose account names have a form of
// their own, how they read (NS/VT: an MPE user name). A protocol keeps
// it in its res/account.json, read with MustAccountName; the admin UI
// shows it where an account is named.
type AccountName struct {
	// Label replaces "Name" in the admin UI: "MPE user".
	Label string `json:"label"`
	// Help says what is allowed and how the account logs on.
	Help string `json:"help,omitempty"`
	// Example is a name as it should be written: "MANAGER".
	Example string `json:"example,omitempty"`
	// Logon names the protocol's own logon dialog, for the admin UI
	// ("MPE HELLO user.PIPELINE"); empty: the protocol's authentication
	// or the getty-style prompt.
	Logon string `json:"logon,omitempty"`
	// Check validates a name and returns it as it is stored (upper
	// case, say).
	Check func(name string) (string, error) `json:"-"`
}

// MustAccountName parses a protocol's account.json and attaches its
// check; it panics on a malformed file, which only a build with a broken
// resource can have.
func MustAccountName(src []byte, check func(string) (string, error)) *AccountName {
	var a AccountName
	dec := json.NewDecoder(bytes.NewReader(src))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&a); err != nil {
		panic(fmt.Sprintf("account.json: %v", err))
	}
	a.Check = check
	if err := a.validate(); err != nil {
		panic(fmt.Sprintf("account.json: %v", err))
	}
	return &a
}

func (a *AccountName) validate() error {
	if a.Label == "" {
		return errors.New("account name without a label")
	}
	if a.Check == nil {
		return errors.New("account name without a check")
	}
	return nil
}

// CheckAccountName validates an account name for this protocol and
// returns it as stored. A protocol without an AccountName takes any
// name as it is.
func (i Info) CheckAccountName(name string) (string, error) {
	if i.AccountName == nil {
		return name, nil
	}
	return i.AccountName.Check(name)
}
