package admin_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// An NS/VT server's accounts are MPE users: USER.ACCOUNT, upper case,
// with attributes (home group, account password). The account password
// is a secret: settable, clearable, and never in an answer, only named
// in secrets_set.
func TestAccountAttrs(t *testing.T) {
	c, _ := setup(t)
	c.login()
	var v listenerView
	c.do("POST", "/api/listeners", map[string]any{"name": "vt", "enabled": true, "proto": "hpvt", "addr": freeAddr(t)}, &v)
	accounts := fmt.Sprintf("/api/listeners/%d/accounts", v.ID)

	type view struct {
		ID         int64          `json:"id"`
		Name       string         `json:"name"`
		Attrs      map[string]any `json:"attrs"`
		SecretsSet []string       `json:"secrets_set"`
	}
	var a view
	body := map[string]any{"name": "manager.sys", "password": "pw", "attrs": map[string]any{"home_group": "big", "account_password": "acct1"}}
	if st := c.do("POST", accounts, body, &a); st != 201 {
		t.Fatalf("create: %d %+v", st, a)
	}
	if a.Name != "MANAGER.SYS" || a.Attrs["home_group"] != "BIG" || len(a.Attrs) != 1 || strings.Join(a.SecretsSet, ",") != "account_password" {
		t.Errorf("created %+v", a)
	}
	// Same user name, another account: another MPE user.
	var b view
	if st := c.do("POST", accounts, map[string]any{"name": "MANAGER.PIPELINE", "guest": true}, &b); st != 201 || b.Attrs != nil || b.SecretsSet != nil {
		t.Errorf("MANAGER.PIPELINE: %d %+v", st, b)
	}
	var e struct{ Error struct{ Message string } }
	for _, bad := range []map[string]any{
		{"name": "manager"},
		{"name": "1MGR.SYS"},
		{"name": "TOOLONGNAME.SYS"},
		{"name": "MGR.SYS", "attrs": map[string]any{"home_group": "1X"}},
		{"name": "MGR.SYS", "attrs": map[string]any{"bogus": 1}},
		{"name": "MGR.SYS", "attrs": map[string]any{"account_password": 5}},
	} {
		if st := c.do("POST", accounts, bad, &e); st != 400 {
			t.Errorf("%v: %d %+v", bad, st, e)
		}
	}
	// The name as stored is the one that is unique.
	if st := c.do("POST", accounts, map[string]any{"name": "Manager.Sys", "guest": true}, &e); st != 409 {
		t.Errorf("second MANAGER.SYS: %d %+v", st, e)
	}

	// No answer carries a hash, nor the secret's value.
	path := fmt.Sprintf("/api/accounts/%d", a.ID)
	for _, p := range []string{accounts, path, "/api/accounts"} {
		var raw json.RawMessage
		c.do("GET", p, nil, &raw)
		if s := string(raw); strings.Contains(s, "pbkdf2") || strings.Contains(s, "$") || strings.Contains(s, "acct1") {
			t.Errorf("GET %s shows a secret: %s", p, s)
		}
	}

	put := func(body map[string]any) (int, view) {
		var v view
		st := c.do("PUT", path, body, &v)
		return st, v
	}
	// A change of the plain attributes keeps the secret; the default
	// home group is not stored.
	if st, a := put(map[string]any{"attrs": map[string]any{"home_group": "pub"}}); st != 200 || a.Attrs != nil || len(a.SecretsSet) != 1 {
		t.Errorf("home group back to PUB: %d %+v", st, a)
	}
	// A rename keeps the attributes; it is written upper case.
	if st, a := put(map[string]any{"name": "mgr.sys"}); st != 200 || a.Name != "MGR.SYS" || len(a.SecretsSet) != 1 {
		t.Errorf("rename: %d %+v", st, a)
	}
	if st := c.do("PUT", path, map[string]any{"name": "mgr"}, &e); st != 400 {
		t.Errorf("rename to a bare user: %d %+v", st, e)
	}
	// Cleared with null (or "").
	if st, a := put(map[string]any{"attrs": map[string]any{"account_password": nil}}); st != 200 || a.SecretsSet != nil {
		t.Errorf("cleared: %d %+v", st, a)
	}
	if st, a := put(map[string]any{"attrs": map[string]any{"account_password": "acct2", "home_group": "names"}}); st != 200 ||
		a.Attrs["home_group"] != "NAMES" || len(a.SecretsSet) != 1 {
		t.Errorf("set again: %d %+v", st, a)
	}
	if st, a := put(map[string]any{"attrs": map[string]any{"account_password": ""}}); st != 200 || a.SecretsSet != nil || a.Attrs["home_group"] != nil {
		t.Errorf("cleared with \"\": %d %+v", st, a)
	}

	// A server type without attributes takes none.
	var r listenerView
	c.do("POST", "/api/listeners", map[string]any{"name": "r", "enabled": true, "proto": "raw", "addr": freeAddr(t)}, &r)
	if st := c.do("POST", fmt.Sprintf("/api/listeners/%d/accounts", r.ID), map[string]any{"name": "bob", "guest": true, "attrs": map[string]any{"home_group": "PUB"}}, &e); st != 400 {
		t.Errorf("attrs on a raw account: %d %+v", st, e)
	}

	// The catalog describes them.
	var kinds []struct {
		Kind       string `json:"kind"`
		Extensions []struct {
			Name    string `json:"name"`
			Account *struct {
				Name   struct{ Label, Example string } `json:"name"`
				Logon  string                          `json:"logon"`
				Fields []struct{ Name, Type string }   `json:"fields"`
			} `json:"account"`
		} `json:"extensions"`
	}
	c.do("GET", "/api/catalog", nil, &kinds)
	found := false
	for _, k := range kinds {
		for _, x := range k.Extensions {
			if k.Kind != "protocol" || x.Name != "hpvt" {
				continue
			}
			found = true
			if x.Account == nil || x.Account.Logon != "MPE HELLO user.account" || x.Account.Name.Example != "MANAGER.PIPELINE" || len(x.Account.Fields) != 2 || x.Account.Fields[1].Type != "secret" {
				t.Errorf("hpvt account spec %+v", x.Account)
			}
		}
	}
	if !found {
		t.Error("no hpvt in the catalog")
	}
}
