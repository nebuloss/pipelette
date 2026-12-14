package admin_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/websocket"
)

// term is the browser side of the admin terminal, for tests.
type term struct {
	t    *testing.T
	ws   *websocket.Conn
	buf  strings.Builder
	end  string
	seen string // everything expect consumed
}

func (c *client) terminal(id int64, origin string) (*term, error) {
	return c.dialTerminal(id, origin, "")
}

// terminalAs connects signed in as an account already.
func (c *client) terminalAs(id, account int64) (*term, error) {
	return c.dialTerminal(id, c.base, fmt.Sprintf("&account=%d", account))
}

func (c *client) dialTerminal(id int64, origin, extra string) (*term, error) {
	c.t.Helper()
	u, _ := url.Parse(c.base)
	wsURL := fmt.Sprintf("ws://%s/api/listeners/%d/terminal?cols=100&rows=30%s", u.Host, id, extra)
	cfg, err := websocket.NewConfig(wsURL, origin)
	if err != nil {
		return nil, err
	}
	cfg.Header = http.Header{}
	for _, ck := range c.http.Jar.Cookies(u) {
		cfg.Header.Add("Cookie", ck.String())
	}
	ws, err := websocket.DialConfig(cfg)
	if err != nil {
		return nil, err
	}
	c.t.Cleanup(func() { ws.Close() })
	return &term{t: c.t, ws: ws}, nil
}

func (tm *term) send(s string) {
	tm.t.Helper()
	if err := websocket.JSON.Send(tm.ws, map[string]string{"t": "d", "d": s}); err != nil {
		tm.t.Fatal(err)
	}
}

// expect reads output until want appears.
func (tm *term) expect(want string) {
	tm.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(tm.buf.String(), want) {
		if tm.end != "" || time.Now().After(deadline) {
			tm.t.Fatalf("expected %q, got %q (end %q)", want, tm.buf.String(), tm.end)
		}
		tm.ws.SetReadDeadline(deadline)
		var frame []byte
		if err := websocket.Message.Receive(tm.ws, &frame); err != nil {
			tm.t.Fatalf("expected %q, got %q: %v", want, tm.buf.String(), err)
		}
		var m struct{ T, Reason string }
		if json.Unmarshal(frame, &m) == nil && m.T == "x" {
			tm.end = m.Reason
			continue
		}
		tm.buf.Write(frame)
	}
	i := strings.Index(tm.buf.String(), want)
	tm.seen += tm.buf.String()[:i+len(want)]
	rest := tm.buf.String()[i+len(want):]
	tm.buf.Reset()
	tm.buf.WriteString(rest)
}

func TestTerminal(t *testing.T) {
	c, _ := setup(t)
	c.login()
	ids := map[string]int64{}
	for _, proto := range []string{"telnet", "raw", "ssh"} {
		var v listenerView
		opts := map[string]any{}
		if proto == "telnet" {
			opts["negotiation_timeout_ms"] = 100
		}
		c.do("POST", "/api/listeners", map[string]any{"name": "t-" + proto, "enabled": true, "proto": proto, "addr": freeAddr(t), "options": opts}, &v)
		if v.State != "running" {
			t.Fatalf("%s: %+v", proto, v)
		}
		ids[proto] = v.ID
		if st := c.do("POST", fmt.Sprintf("/api/listeners/%d/accounts", v.ID), map[string]any{"name": "ann", "password": "pw"}, nil); st != 201 {
			t.Fatalf("%s account: %d", proto, st)
		}
	}
	origin := c.base

	// telnet: the client negotiates; the server's prompt follows.
	tm, err := c.terminal(ids["telnet"], origin)
	if err != nil {
		t.Fatal(err)
	}
	tm.expect("login: ")
	tm.send("ann\r")
	tm.expect("Password: ")
	tm.send("pw\r")
	tm.expect("$ ")
	tm.send("info\r")
	tm.expect("100 columns x 30 rows")
	tm.expect("xterm-256color")
	tm.expect("$ ")

	// raw: bytes as they are.
	tm, err = c.terminal(ids["raw"], origin)
	if err != nil {
		t.Fatal(err)
	}
	tm.expect("login: ")
	tm.send("ann\r\npw\r\n")
	tm.expect("$ ")

	// ssh: "login as:" and the password asked in the terminal, then a pty.
	tm, err = c.terminal(ids["ssh"], origin)
	if err != nil {
		t.Fatal(err)
	}
	tm.expect("login as: ")
	tm.send("ann\r")
	tm.expect("assword: ")
	tm.send("pw\r")
	tm.expect("$ ")
	tm.send("info\r")
	tm.expect("100 columns x 30 rows")
	tm.expect("$ ")
	if err := websocket.JSON.Send(tm.ws, map[string]any{"t": "r", "cols": 120, "rows": 40}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	tm.send("info\r")
	tm.expect("120 columns x 40 rows")
	tm.expect("$ ")
	tm.send("exit\r")
	tm.expect("exit status 0")

	// From another site: refused before any upgrade.
	if _, err := c.terminal(ids["raw"], "http://evil.example"); err == nil {
		t.Error("cross-site terminal accepted")
	}
	// A stopped server: refused.
	c.do("PUT", fmt.Sprintf("/api/listeners/%d/enabled", ids["raw"]), map[string]bool{"enabled": false}, nil)
	if _, err := c.terminal(ids["raw"], origin); err == nil {
		t.Error("terminal to a stopped server accepted")
	}
}

// ?account= connects signed in already: no prompt, on every protocol; an
// account of another server is refused.
func TestTerminalSignedIn(t *testing.T) {
	c, _ := setup(t)
	c.login()
	accounts := map[string]int64{}
	servers := map[string]int64{}
	for _, proto := range []string{"telnet", "raw", "ssh"} {
		var v listenerView
		opts := map[string]any{}
		if proto == "telnet" {
			opts["negotiation_timeout_ms"] = 100
		}
		c.do("POST", "/api/listeners", map[string]any{"name": "a-" + proto, "enabled": true, "proto": proto, "addr": freeAddr(t), "options": opts}, &v)
		servers[proto] = v.ID
		var a accountView
		if st := c.do("POST", fmt.Sprintf("/api/listeners/%d/accounts", v.ID), map[string]any{"name": "zoe", "password": "secret"}, &a); st != 201 {
			t.Fatalf("%s account: %d", proto, st)
		}
		accounts[proto] = a.ID
	}
	for _, proto := range []string{"telnet", "raw", "ssh"} {
		tm, err := c.terminalAs(servers[proto], accounts[proto])
		if err != nil {
			t.Fatalf("%s: %v", proto, err)
		}
		tm.expect("zoe@pipelette:/$ ")
		if strings.Contains(tm.seen, "assword") || strings.Contains(tm.seen, "login") {
			t.Errorf("%s asked: %q", proto, tm.seen)
		}
		tm.send("whoami\r")
		tm.expect("zoe")
	}
	if _, err := c.terminalAs(servers["raw"], accounts["ssh"]); err == nil {
		t.Error("another server's account accepted")
	}
}
