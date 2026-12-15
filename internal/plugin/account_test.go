package plugin

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/nebuloss/pipelette/internal/secret"
)

var testSpec = []byte(`{
  "title": "T",
  "name": { "label": "User.Account", "example": "A.B" },
  "fields": [
    { "name": "home", "label": "Home", "type": "string", "default": "PUB" },
    { "name": "pass", "label": "Pass", "type": "secret" }
  ]
}`)

func fakeHash(p string) (string, error) { return secret.HashIterations(p, 10) }

// A change replaces the plain attributes and keeps, clears or sets the
// secrets, hashed; the admin API sees only which secrets are set.
func TestMergeAttrs(t *testing.T) {
	a := MustAccountSpec(testSpec, nil)
	got, err := a.MergeAttrs(nil, json.RawMessage(`{"home":"X","pass":"p1"}`), fakeHash)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]string
	json.Unmarshal(got, &m)
	if m["home"] != "X" || !secret.Verify(m["pass"], "p1") {
		t.Fatalf("created %s", got)
	}
	pub, set := a.PublicAttrs(got)
	if string(pub) != `{"home":"X"}` || len(set) != 1 || set[0] != "pass" {
		t.Errorf("public %s %v", pub, set)
	}
	// Plain ones replaced (home left out: back to the default), the
	// secret kept.
	kept, _ := a.MergeAttrs(got, json.RawMessage(`{}`), fakeHash)
	if pub, set := a.PublicAttrs(kept); pub != nil || len(set) != 1 {
		t.Errorf("kept %s", kept)
	}
	if same, _ := a.MergeAttrs(got, nil, fakeHash); string(same) != string(got) {
		t.Errorf("no change changed %s", same)
	}
	for _, clear := range []string{`{"pass":null}`, `{"pass":""}`} {
		if c, err := a.MergeAttrs(got, json.RawMessage(clear), fakeHash); err != nil || strings.Contains(string(c), "pass") {
			t.Errorf("%s: %s %v", clear, c, err)
		}
	}
	if _, err := a.MergeAttrs(got, json.RawMessage(`{"pass":1}`), fakeHash); err == nil {
		t.Error("a number taken as a secret")
	}
	if _, err := a.MergeAttrs(nil, json.RawMessage(`[1]`), fakeHash); err == nil {
		t.Error("an array taken as attributes")
	}
	var none *AccountSpec
	if _, err := none.MergeAttrs(nil, json.RawMessage(`{"x":1}`), fakeHash); err == nil {
		t.Error("attributes for a protocol without")
	}
}

// CheckAccount refuses unknown attributes and a secret that is no
// stored hash, then runs the protocol's check.
func TestCheckAccount(t *testing.T) {
	called := false
	a := MustAccountSpec(testSpec, func(name string, attrs json.RawMessage) (string, json.RawMessage, error) {
		called = true
		if !strings.Contains(name, ".") {
			return name, attrs, errors.New("no dot")
		}
		return strings.ToUpper(name), attrs, nil
	})
	i := Info{Name: "p", Auth: []AuthMethod{AuthPassword}, Account: a}
	h, _ := fakeHash("x")
	good, _ := json.Marshal(map[string]string{"pass": h})
	if n, _, err := i.CheckAccount("a.b", good); err != nil || n != "A.B" || !called {
		t.Errorf("good: %q %v", n, err)
	}
	for _, bad := range []string{`{"pass":"clear"}`, `{"other":1}`, `"x"`} {
		if _, _, err := i.CheckAccount("a.b", json.RawMessage(bad)); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	if _, _, err := i.CheckAccount("ab", nil); err == nil {
		t.Error("the protocol's check not run")
	}
	plain := Info{Name: "q", Auth: []AuthMethod{AuthPassword}}
	if _, _, err := plain.CheckAccount("x", json.RawMessage(`{"a":1}`)); err == nil {
		t.Error("attributes on a protocol without")
	}
	if n, attrs, err := plain.CheckAccount("x", nil); err != nil || n != "x" || attrs != nil {
		t.Errorf("plain: %q %s %v", n, attrs, err)
	}
	// Metadata: attributes need accounts.
	if err := (Info{Name: "r", Summary: "s", Reference: "r", Maturity: Stable, Account: a}).Validate(); err == nil {
		t.Error("account attributes without accounts accepted")
	}
}
