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

// terminalView is a terminal session as the API shows it.
type terminalView struct {
	ID          string
	ListenerUID string `json:"listener_uid"`
	Account     string
	Ended       time.Time
	Reason      string
	Viewers     int
}

func (c *client) terminal(id int64, origin string) (*term, error) {
	return c.dialTerminal(id, origin, nil)
}

// terminalAs connects signed in as an account already.
func (c *client) terminalAs(id, account int64) (*term, error) {
	return c.dialTerminal(id, c.base, account)
}

// dialTerminal opens a terminal session on a server, then attaches.
func (c *client) dialTerminal(id int64, origin string, account any) (*term, error) {
	c.t.Helper()
	var v terminalView
	if st := c.do("POST", fmt.Sprintf("/api/listeners/%d/terminals", id), map[string]any{"account": account, "cols": 100, "rows": 30}, &v); st != 201 {
		return nil, fmt.Errorf("open: %d", st)
	}
	return c.attach(v.ID, origin)
}

// attach is one more tab on a terminal session.
func (c *client) attach(tid, origin string) (*term, error) {
	c.t.Helper()
	u, _ := url.Parse(c.base)
	wsURL := fmt.Sprintf("ws://%s/api/terminals/%s/attach", u.Host, tid)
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

// A session outlives its tab: a second tab gets what it printed, both see
// what follows; it is listed with its viewers, and closing it ends it.
func TestTerminalSessions(t *testing.T) {
	c, _ := setup(t)
	c.login()
	var l listenerView
	c.do("POST", "/api/listeners", map[string]any{"name": "s", "enabled": true, "proto": "raw", "addr": freeAddr(t)}, &l)
	var a accountView
	c.do("POST", fmt.Sprintf("/api/listeners/%d/accounts", l.ID), map[string]any{"name": "zoe", "password": "secret"}, &a)
	var v terminalView
	if st := c.do("POST", fmt.Sprintf("/api/listeners/%d/terminals", l.ID), map[string]any{"account": a.UID}, &v); st != 201 {
		t.Fatalf("open: %d", st)
	}
	if v.Account != "zoe" || v.ListenerUID != l.UID {
		t.Errorf("view %+v", v)
	}
	one, err := c.attach(v.ID, c.base)
	if err != nil {
		t.Fatal(err)
	}
	one.expect("$ ")
	one.send("echo first\r")
	one.expect("first\r\n")
	one.expect("$ ")
	two, err := c.attach(v.ID, c.base)
	if err != nil {
		t.Fatal(err)
	}
	two.expect("first\r\n") // the past
	two.send("echo second\r")
	one.expect("second\r\n")
	two.expect("second\r\n")
	var list []terminalView
	c.do("GET", fmt.Sprintf("/api/listeners/%d/terminals", l.ID), nil, &list)
	if len(list) != 1 || list[0].ID != v.ID || list[0].Viewers != 2 {
		t.Errorf("list %+v", list)
	}
	c.do("GET", "/api/terminals", nil, &list)
	if len(list) != 1 {
		t.Errorf("all %+v", list)
	}
	if _, err := c.attach(v.ID, "http://evil.example"); err == nil {
		t.Error("cross-site attach accepted")
	}
	if st := c.do("DELETE", "/api/terminals/"+v.ID, nil, nil); st != 204 {
		t.Fatalf("close: %d", st)
	}
	if r := one.ended(); r != "closed from the admin UI" {
		t.Errorf("ended: %q", r)
	}
	var got terminalView
	if c.do("GET", "/api/terminals/"+v.ID, nil, &got); got.Ended.IsZero() {
		t.Errorf("not ended: %+v", got)
	}
	// An ended session: DELETE forgets it.
	c.do("DELETE", "/api/terminals/"+v.ID, nil, nil)
	if st := c.do("GET", "/api/terminals/"+v.ID, nil, nil); st != 404 {
		t.Errorf("forgotten: %d", st)
	}
}

// ended reads to the end of the session and returns why it ended.
func (tm *term) ended() string {
	tm.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for tm.end == "" {
		tm.ws.SetReadDeadline(deadline)
		var frame []byte
		if err := websocket.Message.Receive(tm.ws, &frame); err != nil {
			tm.t.Fatalf("no end: %v", err)
		}
		var m struct{ T, Reason string }
		if json.Unmarshal(frame, &m) == nil && m.T == "x" {
			tm.end = m.Reason
		}
	}
	return tm.end
}
