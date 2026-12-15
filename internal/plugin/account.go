package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"github.com/nebuloss/pipelette/internal/secret"
)

// AccountSpec says, for a protocol, what its accounts are beyond
// pipelette's own (name, password, keys, emulation): how their names
// read, the logon dialog the protocol runs, and the attributes it keeps
// for each account (docs/ARCHITECTURE.md, "Accounts"). A protocol keeps
// it in its res/account.json, read with MustAccountSpec.
//
// Attributes are stored with the account as one JSON object. A secret
// field (FieldSecret) is stored as a hash of package secret and never
// returned by the admin API, which says only whether it is set.
type AccountSpec struct {
	// Title heads the attributes in the admin UI ("MPE user").
	Title string `json:"title,omitempty"`
	// Name says how an account name reads, when the protocol constrains
	// it ("USER.ACCOUNT"); nil: any name.
	Name *AccountName `json:"name,omitempty"`
	// Logon names the protocol's own logon dialog, for the admin UI
	// ("MPE HELLO user.account"); empty: the protocol's authentication
	// or the getty-style prompt.
	Logon string `json:"logon,omitempty"`
	// Fields are the attributes.
	Fields []Field `json:"fields,omitempty"`
	// Check validates an account's name and attributes (decoded
	// strictly) and returns them as they are stored: canonical (upper
	// case names, say). Secret attributes reach it as hashes. Nil: the
	// generic checks only.
	Check func(name string, attrs json.RawMessage) (string, json.RawMessage, error) `json:"-"`
}

// AccountName describes the names of a protocol's accounts.
type AccountName struct {
	// Label replaces "Name" in the admin UI: "User.Account".
	Label string `json:"label"`
	// Help says what is allowed.
	Help string `json:"help,omitempty"`
	// Example is a name as it should be written: "MANAGER.PIPELINE".
	Example string `json:"example,omitempty"`
}

// MustAccountSpec parses a protocol's account.json and attaches its
// check; it panics on a malformed file, which only a build with a broken
// resource can have.
func MustAccountSpec(src []byte, check func(name string, attrs json.RawMessage) (string, json.RawMessage, error)) *AccountSpec {
	var raw struct {
		AccountSpec
		Fields json.RawMessage `json:"fields"`
	}
	dec := json.NewDecoder(bytes.NewReader(src))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		panic(fmt.Sprintf("account.json: %v", err))
	}
	a := raw.AccountSpec
	if len(raw.Fields) > 0 {
		a.Fields = MustFields(raw.Fields)
	}
	a.Check = check
	if err := a.validate(); err != nil {
		panic(fmt.Sprintf("account.json: %v", err))
	}
	return &a
}

func (a *AccountSpec) validate() error {
	if a.Name != nil && a.Name.Label == "" {
		return errors.New("account name without a label")
	}
	if len(a.Fields) > 0 && a.Title == "" {
		return errors.New("account attributes without a title")
	}
	return nil
}

// Field returns the attribute named n.
func (a *AccountSpec) Field(n string) (Field, bool) {
	if a == nil {
		return Field{}, false
	}
	for _, f := range a.Fields {
		if f.Name == n {
			return f, true
		}
	}
	return Field{}, false
}

// IsSecret reports whether attribute n is a secret.
func (a *AccountSpec) IsSecret(n string) bool {
	f, ok := a.Field(n)
	return ok && f.Type == FieldSecret
}

// CheckAccount validates an account of this protocol, as stored: its
// name and its attributes (secrets as hashes), through the protocol's
// Check. It returns them in their stored form. A protocol without an
// AccountSpec takes any name and no attribute.
func (i Info) CheckAccount(name string, attrs json.RawMessage) (string, json.RawMessage, error) {
	a := i.Account
	m, err := attrMap(attrs)
	if err != nil {
		return name, attrs, err
	}
	if a == nil {
		if len(m) > 0 {
			return name, attrs, fmt.Errorf("%s accounts have no attributes", i.Name)
		}
		return name, nil, nil
	}
	var errs []error
	for _, k := range sortedKeys(m) {
		f, ok := a.Field(k)
		switch {
		case !ok:
			errs = append(errs, fmt.Errorf("unknown attribute %q", k))
		case f.Type == FieldSecret:
			var h string
			if json.Unmarshal(m[k], &h) != nil || secret.Check(h) != nil {
				errs = append(errs, fmt.Errorf("%s: not a stored password hash", k))
			}
		}
	}
	if err := errors.Join(errs...); err != nil {
		return name, attrs, err
	}
	if a.Check == nil {
		return name, attrs, nil
	}
	return a.Check(name, attrs)
}

// MergeAttrs applies an admin's change to stored attributes. The
// change's plain attributes replace the stored ones (a field left out
// goes back to its default); a secret left out is kept, null or ""
// clears it, and a string is a new value in clear, given to hash
// (secret.Hash) for storing. change nil keeps everything. Validation is
// CheckAccount's.
func (a *AccountSpec) MergeAttrs(stored json.RawMessage, change json.RawMessage, hash func(string) (string, error)) (json.RawMessage, error) {
	if change == nil {
		return stored, nil
	}
	old, err := attrMap(stored)
	if err != nil {
		return nil, err
	}
	in, err := attrMap(change)
	if err != nil {
		return nil, err
	}
	if a == nil {
		if len(in) > 0 {
			return nil, errors.New("this server type keeps no account attributes")
		}
		return nil, nil
	}
	out := map[string]json.RawMessage{}
	for k, v := range old {
		if a.IsSecret(k) {
			out[k] = v
		}
	}
	for _, k := range sortedKeys(in) {
		v := in[k]
		if !a.IsSecret(k) {
			if !bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
				out[k] = v
			}
			continue
		}
		if bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			delete(out, k)
			continue
		}
		var clear string
		if err := json.Unmarshal(v, &clear); err != nil {
			return nil, fmt.Errorf("%s: a string, or null to clear it", k)
		}
		if clear == "" {
			delete(out, k)
			continue
		}
		h, err := hash(clear)
		if err != nil {
			return nil, err
		}
		out[k], _ = json.Marshal(h)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return json.Marshal(out)
}

// PublicAttrs splits stored attributes for the admin API: the plain
// ones, and the names of the secrets that are set (never their hashes).
func (a *AccountSpec) PublicAttrs(stored json.RawMessage) (json.RawMessage, []string) {
	m, err := attrMap(stored)
	if err != nil || len(m) == 0 {
		return nil, nil
	}
	plain := map[string]json.RawMessage{}
	var set []string
	for _, k := range sortedKeys(m) {
		if a == nil || !a.IsSecret(k) {
			plain[k] = m[k]
			continue
		}
		set = append(set, k)
	}
	if len(plain) == 0 {
		return nil, set
	}
	j, _ := json.Marshal(plain)
	return j, set
}

// attrMap reads attributes: empty or null is none.
func attrMap(raw json.RawMessage) (map[string]json.RawMessage, error) {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || bytes.Equal(t, []byte("null")) {
		return nil, nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(t, &m); err != nil {
		return nil, errors.New("attrs: must be a JSON object")
	}
	return m, nil
}

func sortedKeys(m map[string]json.RawMessage) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
