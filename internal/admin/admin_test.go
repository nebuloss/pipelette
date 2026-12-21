package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/admin"
	"github.com/nebuloss/pipelette/internal/control"
	"github.com/nebuloss/pipelette/internal/logring"
	_ "github.com/nebuloss/pipelette/internal/plugins"
	"github.com/nebuloss/pipelette/internal/plugintest"
	"github.com/nebuloss/pipelette/internal/secret"
	"github.com/nebuloss/pipelette/internal/server"
	"github.com/nebuloss/pipelette/internal/store"
)

type client struct {
	t    *testing.T
	base string
	http *http.Client
}

func setup(t *testing.T) (*client, *control.Control) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	st, created, err := store.Open(ctx, filepath.Join(dir, "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	logs := logring.New(1000)
	log := slog.New(logring.Tee(slog.DiscardHandler, logs))
	srv := server.New(log, server.Options{StateDir: dir})
	t.Cleanup(srv.Shutdown)
	ctl := control.New(st, srv, log)
	if !created {
		t.Fatal("new database not reported created")
	}
	if err := ctl.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	if err := ctl.Load(ctx); err != nil {
		t.Fatal(err)
	}
	h, err := secret.HashIterations("admin-pw", 10)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(admin.New(ctl, log, admin.Options{PasswordHash: h, Logs: logs}))
	t.Cleanup(ts.Close)
	jar, _ := cookiejar.New(nil)
	return &client{t: t, base: ts.URL, http: &http.Client{Jar: jar, Timeout: 10 * time.Second}}, ctl
}

// do sends a request and decodes the answer into out (if not nil); it
// returns the status.
func (c *client) do(method, path string, body, out any) int {
	c.t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.base+path, r)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil {
		json.NewDecoder(resp.Body).Decode(out)
	}
	return resp.StatusCode
}

func (c *client) login() {
	c.t.Helper()
	if st := c.do("POST", "/api/login", map[string]string{"password": "admin-pw"}, nil); st != 200 {
		c.t.Fatalf("login: %d", st)
	}
}

func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

func TestNeedsSignIn(t *testing.T) {
	c, _ := setup(t)
	var e struct{ Error struct{ Type string } }
	if st := c.do("GET", "/api/listeners", nil, &e); st != 401 || e.Error.Type != "unauthenticated" {
		t.Errorf("anonymous: %d %+v", st, e)
	}
	if st := c.do("POST", "/api/login", map[string]string{"password": "wrong"}, nil); st != 401 {
		t.Errorf("wrong password: %d", st)
	}
	var s struct{ Authenticated bool }
	c.do("GET", "/api/session", nil, &s)
	if s.Authenticated {
		t.Error("authenticated after a wrong password")
	}
	c.login()
	c.do("GET", "/api/session", nil, &s)
	if !s.Authenticated {
		t.Error("not authenticated after login")
	}
	if st := c.do("POST", "/api/logout", map[string]string{}, nil); st != 204 {
		t.Errorf("logout: %d", st)
	}
	if st := c.do("GET", "/api/listeners", nil, nil); st != 401 {
		t.Errorf("after logout: %d", st)
	}
}

func TestThrottle(t *testing.T) {
	c, _ := setup(t)
	for range 5 {
		c.do("POST", "/api/login", map[string]string{"password": "wrong"}, nil)
	}
	if st := c.do("POST", "/api/login", map[string]string{"password": "admin-pw"}, nil); st != 429 {
		t.Errorf("sixth try: %d", st)
	}
}

func TestCrossSiteRefused(t *testing.T) {
	c, _ := setup(t)
	c.login()
	req, _ := http.NewRequest("DELETE", c.base+"/api/listeners/1", nil)
	req.Header.Set("Origin", "http://evil.example")
	resp, err := c.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Errorf("cross-site delete: %d", resp.StatusCode)
	}
}

type listenerView struct {
	ID        int64           `json:"id"`
	UID       string          `json:"uid"`
	Name      string          `json:"name"`
	Enabled   bool            `json:"enabled"`
	Proto     string          `json:"proto"`
	Addr      string          `json:"addr"`
	Addrs     []string        `json:"addrs"`
	Options   json.RawMessage `json:"options"`
	State     string          `json:"state"`
	Error     string          `json:"error"`
	Bound     string          `json:"bound"`
	Listening []struct {
		Addr  string `json:"addr"`
		Bound string `json:"bound"`
		Error string `json:"error"`
	} `json:"listening"`
	AccountsOnly bool    `json:"accounts_only"`
	Accounts     []int64 `json:"accounts"`
}

func TestServerLifecycle(t *testing.T) {
	c, _ := setup(t)
	c.login()
	// The seeded servers are there (most cannot bind low ports here).
	var ls []listenerView
	c.do("GET", "/api/listeners", nil, &ls)
	if len(ls) < 5 {
		t.Fatalf("seeded servers: %d", len(ls))
	}

	addr := freeAddr(t)
	var v listenerView
	if st := c.do("POST", "/api/listeners", map[string]any{"name": "e", "enabled": true, "proto": "echo", "addr": addr}, &v); st != 201 {
		t.Fatalf("create: %d %+v", st, v)
	}
	if v.State != "running" || v.Bound != addr {
		t.Fatalf("created: %+v", v)
	}
	conn := plugintest.Dial(t, addr)
	conn.Send("hi")
	conn.Expect("hi")

	// Bad settings are refused, and nothing changes.
	var e struct {
		Error struct{ Type, Message string }
	}
	if st := c.do("POST", "/api/listeners", map[string]any{"name": "s", "enabled": true, "proto": "ssh", "addr": freeAddr(t), "options": map[string]any{"algorithms": "ancient"}}, &e); st != 400 || e.Error.Type != "invalid" {
		t.Errorf("bad option: %d %+v", st, e)
	}
	if st := c.do("POST", "/api/listeners", map[string]any{"name": "e", "enabled": true, "proto": "echo", "addr": freeAddr(t)}, &e); st != 409 {
		t.Errorf("duplicate name: %d %+v", st, e)
	}

	// Disable: the port closes, open connections end.
	path := fmt.Sprintf("/api/listeners/%d", v.ID)
	if st := c.do("PUT", path+"/enabled", map[string]bool{"enabled": false}, &v); st != 200 || v.State != "disabled" {
		t.Fatalf("disable: %d %+v", st, v)
	}
	conn.ExpectClosed()
	if _, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
		t.Error("disabled server still accepts")
	}
	// Another protocol: echo becomes chargen (then echo again below).
	if st := c.do("PUT", path, map[string]any{"name": "e", "enabled": false, "proto": "chargen", "addr": addr}, &v); st != 200 || v.Proto != "chargen" {
		t.Fatalf("protocol change: %d %+v", st, v)
	}
	// Rename it and enable it again.
	if st := c.do("PUT", path, map[string]any{"name": "e2", "enabled": true, "proto": "echo", "addr": addr}, &v); st != 200 || v.State != "running" {
		t.Fatalf("update: %d %+v", st, v)
	}
	ch := plugintest.Dial(t, addr)
	ch.Send("ping\r\n")
	ch.Expect("ping")
	ch.Close()
	// A rename alone keeps it running and its connections open.
	keep := plugintest.Dial(t, addr)
	keep.Send("x\r\n")
	keep.Expect("x")
	if st := c.do("PUT", path, map[string]any{"name": "e3", "enabled": true, "proto": "echo", "addr": addr}, &v); st != 200 || v.Name != "e3" || v.State != "running" {
		t.Fatalf("rename: %d %+v", st, v)
	}
	keep.Send("still\r\n")
	keep.Expect("still")
	keep.Close()
	// A settings save without "enabled" leaves it running.
	if st := c.do("PUT", path, map[string]any{"name": "e3", "proto": "echo", "addr": addr, "max_conns": 4}, &v); st != 200 || !v.Enabled || v.State != "running" {
		t.Errorf("update without enabled: %d %+v", st, v)
	}
	// Remove it.
	if st := c.do("DELETE", path, nil, nil); st != 204 {
		t.Fatalf("delete: %d", st)
	}
	if st := c.do("GET", path, nil, nil); st != 404 {
		t.Errorf("get deleted: %d", st)
	}
}

func TestBusyAddressShowsFailure(t *testing.T) {
	c, _ := setup(t)
	c.login()
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	var v listenerView
	if st := c.do("POST", "/api/listeners", map[string]any{"name": "b", "enabled": true, "proto": "echo", "addr": busy.Addr().String()}, &v); st != 201 {
		t.Fatalf("create: %d", st)
	}
	if v.State != "failed" || !strings.Contains(v.Error, "address already in use") {
		t.Errorf("busy address: %+v", v)
	}
}

type accountView struct {
	ID          int64  `json:"id"`
	UID         string `json:"uid"`
	Name        string `json:"name"`
	Term        string `json:"term"`
	HasPassword bool   `json:"has_password"`
	Keys        []struct {
		ID   int64  `json:"id"`
		Line string `json:"line"`
	} `json:"keys"`
}

func TestAccountsLive(t *testing.T) {
	c, _ := setup(t)
	c.login()
	addr := freeAddr(t)
	var v listenerView
	c.do("POST", "/api/listeners", map[string]any{"name": "r", "enabled": true, "proto": "raw", "addr": addr}, &v)
	if v.State != "running" {
		t.Fatalf("raw: %+v", v)
	}
	var a accountView
	accounts := fmt.Sprintf("/api/listeners/%d/accounts", v.ID)
	if st := c.do("POST", accounts, map[string]any{"name": "bob", "password": "pw1", "backend": "echo"}, &a); st != 201 || !a.HasPassword {
		t.Fatalf("create account: %d %+v", st, a)
	}
	// The hash never leaves the server.
	var raw []map[string]any
	c.do("GET", accounts, nil, &raw)
	if len(raw) != 1 {
		t.Fatalf("r's accounts: %+v", raw)
	}
	for _, r := range raw {
		for _, k := range []string{"password", "guest", "can_log_in"} {
			if _, ok := r[k]; ok {
				t.Errorf("%s field in %+v", k, r)
			}
		}
	}
	login := func(pw string) *plugintest.Conn {
		conn := plugintest.Dial(t, addr)
		conn.Expect("login: ")
		conn.Send("bob\r\n")
		conn.Expect("Password: ")
		conn.Send(pw + "\r\n")
		return conn
	}
	conn := login("pw1")
	conn.Send("ping\r\n")
	conn.Expect("ping")
	conn.Close()

	path := fmt.Sprintf("/api/accounts/%d", a.ID)
	if st := c.do("PUT", path+"/password", map[string]string{"password": "pw2"}, &a); st != 200 {
		t.Fatalf("set password: %d", st)
	}
	conn = login("pw1")
	conn.Expect("Login incorrect")
	conn.Close()
	conn = login("pw2")
	conn.Send("pong\r\n")
	conn.Expect("pong")
	conn.Close()

	// Keys: refused on a raw server's account; on an SSH server's, a bad
	// one is refused, a good one added and removed.
	var e struct{ Error struct{ Type string } }
	key := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl test"
	if st := c.do("POST", path+"/keys", map[string]string{"line": key}, &e); st != 400 {
		t.Errorf("key on a raw account: %d %+v", st, e)
	}
	var sv listenerView
	c.do("POST", "/api/listeners", map[string]any{"name": "s", "enabled": true, "proto": "ssh", "addr": freeAddr(t)}, &sv)
	var s accountView
	if st := c.do("POST", fmt.Sprintf("/api/listeners/%d/accounts", sv.ID), map[string]any{"name": "bob"}, &s); st != 201 || s.HasPassword {
		t.Fatalf("bob on the SSH server too: %d %+v", st, s)
	}
	spath := fmt.Sprintf("/api/accounts/%d", s.ID)
	if st := c.do("POST", spath+"/keys", map[string]string{"line": "ssh-ed25519 AAAA"}, &e); st != 400 {
		t.Errorf("bad key: %d %+v", st, e)
	}
	if st := c.do("POST", spath+"/keys", map[string]string{"line": key}, &s); st != 200 || len(s.Keys) != 1 || s.HasPassword {
		t.Fatalf("add key: %d %+v", st, s)
	}
	// Telnet takes no keys: a dry run says bob would not fit, and
	// changes nothing.
	var pc struct {
		DryRun   bool `json:"dry_run"`
		Accounts []struct {
			Name, Problem string
		}
	}
	if st := c.do("POST", fmt.Sprintf("/api/listeners/%d/protocol?dry_run=1", sv.ID), map[string]any{"proto": "telnet"}, &pc); st != 200 || !pc.DryRun ||
		len(pc.Accounts) != 1 || !strings.Contains(pc.Accounts[0].Problem, "keys") {
		t.Errorf("ssh to telnet, dry run: %d %+v", st, pc)
	}
	if c.do("GET", fmt.Sprintf("/api/listeners/%d", sv.ID), nil, &sv); sv.Proto != "ssh" {
		t.Errorf("a dry run changed it: %+v", sv)
	}
	if st := c.do("DELETE", fmt.Sprintf("%s/keys/%d", spath, s.Keys[0].ID), nil, &s); st != 200 || len(s.Keys) != 0 {
		t.Errorf("delete key: %d %+v", st, s)
	}
	if st := c.do("POST", fmt.Sprintf("/api/listeners/%d/accounts", sv.ID), map[string]any{"name": "bob"}, &e); st != 409 {
		t.Errorf("second bob on s: %d %+v", st, e)
	}
	var ev listenerView
	c.do("POST", "/api/listeners", map[string]any{"name": "e", "enabled": true, "proto": "chargen", "addr": freeAddr(t)}, &ev)
	if st := c.do("POST", fmt.Sprintf("/api/listeners/%d/accounts", ev.ID), map[string]any{"name": "x"}, &e); st != 400 {
		t.Errorf("chargen account: %d %+v", st, e)
	}
	if st := c.do("POST", "/api/listeners/999/accounts", map[string]any{"name": "x"}, &e); st != 404 {
		t.Errorf("account of no server: %d %+v", st, e)
	}
	// A field left out keeps its value.
	if st := c.do("PUT", path, map[string]any{"name": "bobby"}, &a); st != 200 || a.Name != "bobby" {
		t.Errorf("rename: %d %+v", st, a)
	}
	// There is no guest flag: an account without a password is open.
	if st := c.do("PUT", path, map[string]any{"name": "bob", "guest": true}, &e); st != 400 {
		t.Errorf("guest flag: %d %+v", st, e)
	}
	if st := c.do("POST", accounts, map[string]any{"name": "ann", "guest": true}, &e); st != 400 {
		t.Errorf("new account with a guest flag: %d %+v", st, e)
	}
	if st := c.do("PUT", path, map[string]any{"name": "bob"}, &a); st != 200 || a.Name != "bob" {
		t.Errorf("rename back: %d %+v", st, a)
	}
	// Removing the password: bob logs on without one, at login: alone.
	if st := c.do("PUT", path+"/password", map[string]string{"password": ""}, &a); st != 200 || a.HasPassword {
		t.Fatalf("remove password: %d %+v", st, a)
	}
	conn = plugintest.Dial(t, addr)
	conn.Expect("login: ")
	conn.Send("bob\r\n")
	conn.Send("open\r\n")
	conn.Expect("open")
	conn.Close()
	if st := c.do("DELETE", path, nil, nil); st != 204 {
		t.Errorf("delete account: %d", st)
	}
	conn = login("anything")
	conn.Expect("Login incorrect")
	conn.Close()
	// Removing a server removes its accounts.
	c.do("DELETE", fmt.Sprintf("/api/listeners/%d", sv.ID), nil, nil)
	if st := c.do("GET", spath, nil, nil); st != 404 {
		t.Errorf("account of a removed server: %d", st)
	}
}

// With login off, a raw server runs as one of its accounts: required,
// and one it has; that account is neither removed nor renamed while the
// server names it.
func TestLoginOffAccount(t *testing.T) {
	c, _ := setup(t)
	c.login()
	addr := freeAddr(t)
	var v listenerView
	var e struct{ Error struct{ Message string } }
	off := func(account string) int {
		o := map[string]any{"login": false}
		if account != "" {
			o["account"] = account
		}
		return c.do("PUT", fmt.Sprintf("/api/listeners/%d", v.ID), map[string]any{"name": "r", "proto": "raw", "addr": addr, "options": o}, &e)
	}
	// A new server has no accounts yet: it cannot start with login off.
	if st := c.do("POST", "/api/listeners", map[string]any{"name": "r0", "proto": "raw", "addr": freeAddr(t),
		"options": map[string]any{"login": false, "account": "ann"}}, &e); st != 400 {
		t.Errorf("new server with login off: %d %+v", st, e)
	}
	c.do("POST", "/api/listeners", map[string]any{"name": "r", "enabled": true, "proto": "raw", "addr": addr}, &v)
	var ann accountView
	if st := c.do("POST", fmt.Sprintf("/api/listeners/%d/accounts", v.ID), map[string]any{"name": "ann", "password": "pw", "backend": "echo"}, &ann); st != 201 {
		t.Fatalf("ann: %d", st)
	}
	if st := off(""); st != 400 {
		t.Errorf("login off without an account: %d %+v", st, e)
	}
	if st := off("bob"); st != 400 || !strings.Contains(e.Error.Message, "bob") {
		t.Errorf("login off as an account it lacks: %d %+v", st, e)
	}
	if st := off("ann"); st != 200 {
		t.Fatalf("login off as ann: %d %+v", st, e)
	}
	// Every connection runs as ann, in ann's emulation, with no prompt.
	conn := plugintest.Dial(t, addr)
	conn.Send("hi\r\n")
	conn.Expect("hi")
	conn.Close()
	path := fmt.Sprintf("/api/accounts/%d", ann.ID)
	if st := c.do("DELETE", path, nil, &e); st != 400 || !strings.Contains(e.Error.Message, "choose another account") {
		t.Errorf("delete the login-off account: %d %+v", st, e)
	}
	if st := c.do("PUT", path, map[string]any{"name": "anne"}, &e); st != 400 {
		t.Errorf("rename the login-off account: %d %+v", st, e)
	}
	// Its emulation and password still change.
	if st := c.do("PUT", path, map[string]any{"backend": "shell"}, &ann); st != 200 {
		t.Errorf("change its emulation: %d", st)
	}
	if st := c.do("PUT", path+"/password", map[string]string{"password": ""}, &ann); st != 200 || ann.HasPassword {
		t.Errorf("remove its password: %d %+v", st, ann)
	}
	// Login on again: ann is free.
	if st := c.do("PUT", fmt.Sprintf("/api/listeners/%d", v.ID), map[string]any{"name": "r", "proto": "raw", "addr": addr}, &e); st != 200 {
		t.Fatalf("login on: %d %+v", st, e)
	}
	if st := c.do("PUT", path, map[string]any{"name": "anne"}, &ann); st != 200 || ann.Name != "anne" {
		t.Errorf("rename: %d %+v", st, ann)
	}
	if st := c.do("DELETE", path, nil, nil); st != 204 {
		t.Errorf("delete: %d", st)
	}
}

func TestCatalogDescribesOptions(t *testing.T) {
	c, _ := setup(t)
	c.login()
	var kinds []struct {
		Kind       string `json:"kind"`
		Extensions []struct {
			Name    string `json:"name"`
			Options []struct {
				Name string `json:"name"`
				Type string `json:"type"`
			} `json:"options"`
		} `json:"extensions"`
	}
	c.do("GET", "/api/catalog", nil, &kinds)
	found := false
	for _, k := range kinds {
		for _, e := range k.Extensions {
			if k.Kind == "protocol" && e.Name == "ssh" {
				found = len(e.Options) > 5
			}
		}
	}
	if !found {
		t.Errorf("ssh options not described: %+v", kinds)
	}
}

// The backends carry their landing (title, phrase, group, device), and
// their kind the groups' headings in order.
func TestCatalogLandings(t *testing.T) {
	c, _ := setup(t)
	c.login()
	var kinds []struct {
		Kind       string `json:"kind"`
		Extensions []struct {
			Name    string `json:"name"`
			Landing *struct {
				Title    string `json:"title"`
				Phrase   string `json:"phrase"`
				Group    string `json:"group"`
				Emulates string `json:"emulates"`
				Device   string `json:"device"`
			} `json:"landing"`
		} `json:"extensions"`
		Groups []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"groups"`
	}
	c.do("GET", "/api/catalog", nil, &kinds)
	seen := false
	for _, k := range kinds {
		if k.Kind != "backend" {
			if len(k.Groups) > 0 {
				t.Errorf("%s: groups %v", k.Kind, k.Groups)
			}
			continue
		}
		seen = true
		groups := map[string]bool{}
		for _, g := range k.Groups {
			groups[g.ID] = g.Title != ""
		}
		if len(k.Groups) == 0 || k.Groups[0].ID != "shell" {
			t.Errorf("backend groups %+v", k.Groups)
		}
		for _, e := range k.Extensions {
			l := e.Landing
			if l == nil || l.Title == "" || l.Phrase == "" || !groups[l.Group] || l.Device == "" {
				t.Errorf("backend %s: landing %+v", e.Name, l)
				continue
			}
			if e.Name == "shell" && (l.Title != "Shell" || l.Emulates != "Unix (POSIX)" || l.Device != "stream") {
				t.Errorf("shell landing %+v", l)
			}
		}
	}
	if !seen {
		t.Error("no backend kind in the catalog")
	}
}

// The terminal types carry their family, and their kind the families'
// headings in order; no other kind has families.
func TestCatalogFamilies(t *testing.T) {
	c, _ := setup(t)
	c.login()
	var kinds []struct {
		Kind       string `json:"kind"`
		Extensions []struct {
			Name     string   `json:"name"`
			Family   string   `json:"family"`
			Aliases  []string `json:"aliases"`
			Features []string `json:"features"`
		} `json:"extensions"`
		Families []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"families"`
	}
	c.do("GET", "/api/catalog", nil, &kinds)
	seen := false
	for _, k := range kinds {
		if k.Kind != "terminal" {
			if len(k.Families) > 0 {
				t.Errorf("%s: families %v", k.Kind, k.Families)
			}
			continue
		}
		seen = true
		families := map[string]bool{}
		for _, f := range k.Families {
			families[f.ID] = f.Title != ""
		}
		if len(k.Families) == 0 || k.Families[0].ID != "dec" || k.Families[len(k.Families)-1].ID != "other" {
			t.Errorf("terminal families %+v", k.Families)
		}
		for _, e := range k.Extensions {
			if !families[e.Family] {
				t.Errorf("terminal %s: family %q", e.Name, e.Family)
			}
			if e.Name == "vt220" && (len(e.Aliases) == 0 || e.Aliases[0] != "vt200" || len(e.Features) == 0) {
				t.Errorf("vt220: aliases %v features %v", e.Aliases, e.Features)
			}
		}
	}
	if !seen {
		t.Error("no terminal kind in the catalog")
	}
}

func TestUINotBuilt(t *testing.T) {
	c, _ := setup(t)
	resp, err := c.http.Get(c.base + "/servers")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	// Without make web, the UI answers 503; with it, index.html.
	if resp.StatusCode != 503 && resp.StatusCode != 200 {
		t.Errorf("UI: %d", resp.StatusCode)
	}
}

// The interfaces the editor offers: loopback at least, 127.0.0.1 on it.
func TestInterfaces(t *testing.T) {
	c, _ := setup(t)
	c.login()
	var ifs []struct {
		Loopback bool     `json:"loopback"`
		Addrs    []string `json:"addrs"`
	}
	if st := c.do("GET", "/api/interfaces", nil, &ifs); st != 200 {
		t.Fatalf("GET /api/interfaces: %d", st)
	}
	for _, i := range ifs {
		for _, a := range i.Addrs {
			if a == "127.0.0.1" && i.Loopback {
				return
			}
		}
	}
	t.Errorf("no loopback with 127.0.0.1 in %+v", ifs)
}

// The protocols carry their server metadata, and their kind the groups'
// headings in order; no other kind has them.
func TestCatalogServerMeta(t *testing.T) {
	c, _ := setup(t)
	c.login()
	var kinds []struct {
		Kind       string `json:"kind"`
		Extensions []struct {
			Name   string `json:"name"`
			Server *struct {
				Title       string `json:"title"`
				Group       string `json:"group"`
				Port        int    `json:"port"`
				Emulation   bool   `json:"emulation"`
				ReportsTerm bool   `json:"reports_term"`
				Term        string `json:"term"`
			} `json:"server"`
		} `json:"extensions"`
		ServerGroups []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"server_groups"`
	}
	c.do("GET", "/api/catalog", nil, &kinds)
	seen := false
	for _, k := range kinds {
		if k.Kind != "protocol" {
			if len(k.ServerGroups) > 0 {
				t.Errorf("%s: server groups %v", k.Kind, k.ServerGroups)
			}
			continue
		}
		seen = true
		groups := map[string]bool{}
		for _, g := range k.ServerGroups {
			groups[g.ID] = g.Title != ""
		}
		if len(k.ServerGroups) == 0 || k.ServerGroups[0].ID != "terminal" {
			t.Errorf("server groups %+v", k.ServerGroups)
		}
		for _, e := range k.Extensions {
			m := e.Server
			if m == nil || m.Title == "" || !groups[m.Group] || m.Port <= 0 {
				t.Errorf("protocol %s: server %+v", e.Name, m)
				continue
			}
			switch e.Name {
			case "telnet":
				if m.Title != "Telnet" || m.Port != 2323 || !m.Emulation || !m.ReportsTerm {
					t.Errorf("telnet server %+v", m)
				}
			case "hpvt":
				if m.Term != "hp2392" || m.ReportsTerm {
					t.Errorf("hpvt server %+v", m)
				}
			}
		}
	}
	if !seen {
		t.Error("no protocol kind in the catalog")
	}
}

// admin.secure_cookie: the sign-in cookie is Secure when asked, and only then.
func TestSecureCookie(t *testing.T) {
	for _, secure := range []bool{false, true} {
		ctx := context.Background()
		dir := t.TempDir()
		st, _, err := store.Open(ctx, filepath.Join(dir, "p.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		log := slog.New(slog.DiscardHandler)
		srv := server.New(log, server.Options{StateDir: dir})
		defer srv.Shutdown()
		ctl := control.New(st, srv, log)
		h, err := secret.HashIterations("admin-pw", 10)
		if err != nil {
			t.Fatal(err)
		}
		ts := httptest.NewServer(admin.New(ctl, log, admin.Options{PasswordHash: h, Secure: secure}))
		defer ts.Close()
		resp, err := http.Post(ts.URL+"/api/login", "application/json", strings.NewReader(`{"password":"admin-pw"}`))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		cookies := resp.Cookies()
		if resp.StatusCode != 200 || len(cookies) == 0 {
			t.Fatalf("login: %d, cookies %v", resp.StatusCode, cookies)
		}
		for _, c := range cookies {
			if c.Secure != secure {
				t.Errorf("secure_cookie %v: cookie %s Secure=%v", secure, c.Name, c.Secure)
			}
		}
	}
}
