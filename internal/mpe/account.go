package mpe

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Attrs are what MPE keeps of a user beyond its user password: the
// account attributes of a host's accounts (its account.json describes
// them for the admin UI). Stored as JSON with the account.
type Attrs struct {
	// HomeGroup is the user's home group: the logon group when HELLO
	// names none ("Default is your home group if you are assigned one by
	// the account manager"); default DefaultGroup.
	HomeGroup string `json:"home_group,omitempty"`
	// AccountPassword is the account's password, as a hash of package
	// secret: asked at logon before the user's ("If account passwords are
	// created, their use is required for all users", Manager's Guide to
	// MPE/iX Security). Empty: none.
	AccountPassword string `json:"account_password,omitempty"`
}

// DecodeAttrs reads stored attributes strictly, the defaults filled in.
func DecodeAttrs(raw json.RawMessage) (Attrs, error) {
	var a Attrs
	t := bytes.TrimSpace(raw)
	if len(t) > 0 && !bytes.Equal(t, []byte("null")) {
		dec := json.NewDecoder(bytes.NewReader(t))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&a); err != nil {
			return Attrs{}, err
		}
	}
	if a.HomeGroup == "" {
		a.HomeGroup = DefaultGroup
	}
	return a, nil
}

// CheckAccount validates a host account as stored: its name is
// USER.ACCOUNT (so MANAGER.SYS and MANAGER.PIPELINE are two users), its
// home group an MPE name. It returns both upper case, the home group
// left out when it is the default.
func CheckAccount(name string, raw json.RawMessage) (string, json.RawMessage, error) {
	var errs []error
	user, account, err := ParseName(name)
	if err != nil {
		errs = append(errs, err)
	} else {
		name = user + "." + account
	}
	a, err := DecodeAttrs(raw)
	if err != nil {
		return name, raw, errors.Join(append(errs, fmt.Errorf("attrs: %w", err))...)
	}
	a.HomeGroup = strings.ToUpper(strings.TrimSpace(a.HomeGroup))
	if CheckName(a.HomeGroup) != nil {
		errs = append(errs, fmt.Errorf("home group %q: one to eight letters and digits, a letter first", a.HomeGroup))
	}
	if err := errors.Join(errs...); err != nil {
		return name, raw, err
	}
	if a.HomeGroup == DefaultGroup {
		a.HomeGroup = ""
	}
	if a == (Attrs{}) {
		return name, nil, nil
	}
	out, err := json.Marshal(a)
	return name, out, err
}
