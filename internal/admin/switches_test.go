package admin_test

import (
	"fmt"
	"testing"

	"github.com/nebuloss/pipelette/internal/plugintest"
)

// A backend turned off that one account names does not freeze its
// server's account table: a password changed (or an account removed)
// afterwards takes effect at once, the old password no longer logs in.
func TestAccountsLiveWithABackendOff(t *testing.T) {
	c, _ := setup(t)
	c.login()
	addr := freeAddr(t)
	var l listenerView
	if st := c.do("POST", "/api/listeners", map[string]any{"name": "r", "enabled": true, "proto": "raw", "addr": addr}, &l); st != 201 {
		t.Fatalf("create: %d", st)
	}
	var a, b accountView
	c.do("POST", fmt.Sprintf("/api/listeners/%d/accounts", l.ID), map[string]any{"name": "a", "password": "pw-a", "backend": "echo"}, &a)
	if st := c.do("POST", fmt.Sprintf("/api/listeners/%d/accounts", l.ID), map[string]any{"name": "b", "password": "pw-b"}, &b); st != 201 {
		t.Fatalf("account b: %d", st)
	}
	t.Cleanup(func() { c.do("PUT", "/api/extensions/backend/echo", map[string]bool{"on": true}, nil) })
	if st := c.do("PUT", "/api/extensions/backend/echo", map[string]bool{"on": false}, nil); st != 200 {
		t.Fatalf("turn echo off: %d", st)
	}
	if st := c.do("PUT", fmt.Sprintf("/api/accounts/%d/password", b.ID), map[string]string{"password": "pw-new"}, nil); st != 200 {
		t.Fatalf("new password: %d", st)
	}
	if st := c.do("DELETE", fmt.Sprintf("/api/accounts/%d", a.ID), nil, nil); st != 204 {
		t.Fatalf("remove a: %d", st)
	}
	login := func(user, pw, want string) {
		t.Helper()
		conn := plugintest.Dial(t, addr)
		defer conn.Close()
		conn.Expect("login: ")
		conn.Send(user + "\r\n" + pw + "\r\n")
		conn.Expect(want)
	}
	login("b", "pw-b", "Login incorrect")
	login("a", "pw-a", "Login incorrect")
	login("b", "pw-new", "$ ")
}

// A server whose protocol is turned off can still be switched off (and
// edited); turned on again, the protocol does not reopen it.
func TestDisableAServerWithItsProtocolOff(t *testing.T) {
	c, _ := setup(t)
	c.login()
	var v listenerView
	c.do("POST", "/api/listeners", map[string]any{"name": "e", "enabled": true, "proto": "echo", "addr": freeAddr(t)}, &v)
	t.Cleanup(func() { c.do("PUT", "/api/extensions/protocol/echo", map[string]bool{"on": true}, nil) })
	if st := c.do("PUT", "/api/extensions/protocol/echo", map[string]bool{"on": false}, nil); st != 200 {
		t.Fatalf("turn off: %d", st)
	}
	if st := c.do("PUT", fmt.Sprintf("/api/listeners/%d/enabled", v.ID), map[string]bool{"enabled": false}, &v); st != 200 || v.State != "disabled" {
		t.Fatalf("switch it off: %d %+v", st, v)
	}
	if st := c.do("PUT", fmt.Sprintf("/api/listeners/%d", v.ID), map[string]any{"name": "e2", "proto": "echo", "addr": v.Addr}, &v); st != 200 || v.Name != "e2" {
		t.Fatalf("rename: %d %+v", st, v)
	}
	c.do("PUT", "/api/extensions/protocol/echo", map[string]bool{"on": true}, nil)
	c.do("GET", fmt.Sprintf("/api/listeners/%d", v.ID), nil, &v)
	if v.State != "disabled" {
		t.Errorf("after on: %+v", v)
	}
}

// Turning on an extension that is on already changes nothing: its
// servers keep their connections.
func TestSwitchOnAgainKeepsConnections(t *testing.T) {
	c, _ := setup(t)
	c.login()
	addr := freeAddr(t)
	c.do("POST", "/api/listeners", map[string]any{"name": "e", "enabled": true, "proto": "echo", "addr": addr}, nil)
	conn := plugintest.Dial(t, addr)
	defer conn.Close()
	conn.Send("one")
	conn.Expect("one")
	if st := c.do("PUT", "/api/extensions/protocol/echo", map[string]bool{"on": true}, nil); st != 200 {
		t.Fatalf("turn on: %d", st)
	}
	conn.Send("two")
	conn.Expect("two")
}
