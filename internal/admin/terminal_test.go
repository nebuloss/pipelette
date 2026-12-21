package admin_test

import (
	"encoding/json"
	"fmt"
	"net"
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

// A server whose protocol carries no terminal session (a small service,
// a proxy, FTP) gets no admin terminal.
func TestTerminalRefusesOtherProtocols(t *testing.T) {
	c, _ := setup(t)
	c.login()
	var v listenerView
	c.do("POST", "/api/listeners", map[string]any{"name": "e", "enabled": true, "proto": "echo", "addr": freeAddr(t)}, &v)
	if v.State != "running" {
		t.Fatalf("%+v", v)
	}
	if st := c.do("POST", fmt.Sprintf("/api/listeners/%d/terminals", v.ID), map[string]any{}, nil); st != 400 {
		t.Errorf("terminal on an echo server: %d", st)
	}
}

// An IBM display runs on records: a server whose protocol carries none
// (SSH) refuses one before connecting, and a printer type is no web
// terminal at all.
func TestTerminalRefusesBlockOnStream(t *testing.T) {
	c, _ := setup(t)
	c.login()
	var v listenerView
	c.do("POST", "/api/listeners", map[string]any{"name": "s", "enabled": true, "proto": "ssh", "addr": freeAddr(t)}, &v)
	if v.State != "running" {
		t.Fatalf("%+v", v)
	}
	for _, term := range []string{"IBM-3278-2", "IBM-3287-1"} {
		if st := c.do("POST", fmt.Sprintf("/api/listeners/%d/terminals", v.ID), map[string]any{"term": term}, nil); st != 400 {
			t.Errorf("%s on an SSH server: %d", term, st)
		}
	}
}

// ?account= connects signed in already: no prompt, on every protocol
// (NS/VT through the terminal's own NS/VT client); an account of another
// server is refused.
func TestTerminalSignedIn(t *testing.T) {
	c, _ := setup(t)
	c.login()
	accounts := map[string]int64{}
	servers := map[string]int64{}
	for _, proto := range []string{"telnet", "raw", "ssh", "hpvt"} {
		var v listenerView
		opts := map[string]any{}
		if proto == "telnet" {
			opts["negotiation_timeout_ms"] = 100
		}
		c.do("POST", "/api/listeners", map[string]any{"name": "a-" + proto, "enabled": true, "proto": proto, "addr": freeAddr(t), "options": opts}, &v)
		servers[proto] = v.ID
		var a accountView
		if proto == "hpvt" {
			// An MPE user of PIPELINE: the user alone.
			var e struct{ Error struct{ Message string } }
			if st := c.do("POST", fmt.Sprintf("/api/listeners/%d/accounts", v.ID), map[string]any{"name": "zoe.sys", "password": "secret"}, &e); st != 400 {
				t.Errorf("zoe.sys on hpvt: %d %+v", st, e)
			}
		}
		if st := c.do("POST", fmt.Sprintf("/api/listeners/%d/accounts", v.ID), map[string]any{"name": "zoe", "password": "secret"}, &a); st != 201 {
			t.Fatalf("%s account: %d", proto, st)
		}
		if proto == "hpvt" && a.Name != "ZOE" {
			t.Errorf("hpvt account stored as %q, want ZOE", a.Name)
		}
		accounts[proto] = a.ID
	}
	for _, proto := range []string{"telnet", "raw", "ssh", "hpvt"} {
		tm, err := c.terminalAs(servers[proto], accounts[proto])
		if err != nil {
			t.Fatalf("%s: %v", proto, err)
		}
		user := "zoe"
		if proto == "hpvt" {
			user = "ZOE"
		}
		tm.expect(user + "@pipelette:/$ ")
		if strings.Contains(tm.seen, "assword") || strings.Contains(tm.seen, "login") || strings.Contains(tm.seen, "MPE XL:") {
			t.Errorf("%s asked: %q", proto, tm.seen)
		}
		tm.send("whoami\r")
		tm.expect(user)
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
	// Ended, it is gone from the list.
	deadline := time.Now().Add(5 * time.Second)
	for c.do("GET", "/api/terminals/"+v.ID, nil, nil) != 404 {
		if time.Now().After(deadline) {
			t.Fatal("an ended session is still there")
		}
		time.Sleep(10 * time.Millisecond)
	}
	c.do("GET", "/api/terminals", nil, &list)
	if len(list) != 0 {
		t.Errorf("listed after its end: %+v", list)
	}

	// The logs say it: the server's, and every one's.
	var logs []struct {
		Seq   uint64
		Level string
		Msg   string
		Attrs map[string]string
	}
	c.do("GET", fmt.Sprintf("/api/listeners/%d/logs?q=admin+terminal", l.ID), nil, &logs)
	var msgs []string
	for _, r := range logs {
		if r.Attrs["listener"] != "s" {
			t.Errorf("another server's: %+v", r)
		}
		msgs = append(msgs, r.Msg)
	}
	got := strings.Join(msgs, ",")
	if !strings.Contains(got, "Closed an admin terminal") || !strings.Contains(got, "Opened an admin terminal") || !strings.Contains(got, "User signed in") {
		t.Errorf("server logs: %s", got)
	}
	c.do("GET", "/api/logs?level=warn&q=admin+terminal", nil, &logs)
	if len(logs) != 0 {
		t.Errorf("warn and above: %+v", logs)
	}
	if st := c.do("GET", "/api/logs?level=loud", nil, nil); st != 400 {
		t.Errorf("bad level: %d", st)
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

// A client's session is listed, watched (its past, then what follows)
// and closed from the admin UI; an admin terminal is listed by its id.
func TestLiveSessions(t *testing.T) {
	c, _ := setup(t)
	c.login()
	var l listenerView
	addr := freeAddr(t)
	c.do("POST", "/api/listeners", map[string]any{"name": "w", "enabled": true, "proto": "raw", "addr": addr}, &l)
	var acc accountView
	c.do("POST", fmt.Sprintf("/api/listeners/%d/accounts", l.ID), map[string]any{"name": "zoe", "password": "secret"}, &acc)

	// A real client, over TCP.
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.Write([]byte("zoe\r\nsecret\r\necho before\r\n"))
	type sess struct {
		ID       uint64
		Terminal string
		User     string
		Protocol string
	}
	var list []sess
	deadline := time.Now().Add(5 * time.Second)
	for {
		c.do("GET", fmt.Sprintf("/api/listeners/%d/sessions", l.ID), nil, &list)
		if len(list) == 1 && list[0].User == "zoe" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("sessions %+v", list)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if list[0].Terminal != "" || list[0].Protocol != "raw" {
		t.Errorf("client session %+v", list[0])
	}
	sid := list[0].ID
	u, _ := url.Parse(c.base)
	cfg, _ := websocket.NewConfig(fmt.Sprintf("ws://%s/api/sessions/%d/watch", u.Host, sid), c.base)
	cfg.Header = http.Header{}
	for _, ck := range c.http.Jar.Cookies(u) {
		cfg.Header.Add("Cookie", ck.String())
	}
	ws, err := websocket.DialConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	w := &term{t: t, ws: ws}
	w.expect("before\r\n")
	conn.Write([]byte("echo after\r\n"))
	w.expect("after\r\n")

	// An admin terminal is listed beside it, by its terminal id.
	tm, err := c.terminalAs(l.ID, acc.ID)
	if err != nil {
		t.Fatal(err)
	}
	tm.expect("$ ")
	c.do("GET", fmt.Sprintf("/api/listeners/%d/sessions", l.ID), nil, &list)
	if len(list) != 2 || list[1].Terminal == "" || list[1].User != "zoe" {
		t.Errorf("with the terminal: %+v", list)
	}

	// Closed from here: the client is disconnected, the watcher told.
	if st := c.do("DELETE", fmt.Sprintf("/api/sessions/%d", sid), nil, nil); st != 204 {
		t.Fatalf("close: %d", st)
	}
	if r := w.ended(); r != "session ended" {
		t.Errorf("watcher: %q", r)
	}
	if st := c.do("GET", fmt.Sprintf("/api/sessions/%d", sid), nil, nil); st != 404 {
		t.Errorf("closed session: %d", st)
	}
}

// A new admin terminal may land elsewhere than its account's choice; an
// unknown backend is refused.
func TestTerminalLandsIn(t *testing.T) {
	c, _ := setup(t)
	c.login()
	var l listenerView
	c.do("POST", "/api/listeners", map[string]any{"name": "b", "enabled": true, "proto": "raw", "addr": freeAddr(t)}, &l)
	var a accountView
	c.do("POST", fmt.Sprintf("/api/listeners/%d/accounts", l.ID), map[string]any{"name": "zoe", "password": "secret"}, &a)
	var v terminalView
	if st := c.do("POST", fmt.Sprintf("/api/listeners/%d/terminals", l.ID), map[string]any{"account": a.UID, "backend": "echo"}, &v); st != 201 {
		t.Fatalf("open: %d", st)
	}
	tm, err := c.attach(v.ID, c.base)
	if err != nil {
		t.Fatal(err)
	}
	tm.send("hello\r")
	tm.expect("hello")
	if strings.Contains(tm.seen+tm.buf.String(), "$ ") {
		t.Errorf("landed in the shell: %q", tm.seen)
	}
	if st := c.do("POST", fmt.Sprintf("/api/listeners/%d/terminals", l.ID), map[string]any{"backend": "nonesuch"}, nil); st != 400 {
		t.Errorf("unknown backend: %d", st)
	}
}

// An admin terminal announces the TERM chosen; an account's own TERM is
// what its session gets when the client sends none.
func TestTerminalTerm(t *testing.T) {
	c, _ := setup(t)
	c.login()
	var l listenerView
	c.do("POST", "/api/listeners", map[string]any{"name": "tt", "enabled": true, "proto": "telnet", "addr": freeAddr(t),
		"options": map[string]any{"negotiation_timeout_ms": 100}}, &l)
	var a accountView
	c.do("POST", fmt.Sprintf("/api/listeners/%d/accounts", l.ID), map[string]any{"name": "zoe", "password": "pw", "term": "ansi"}, &a)
	var v terminalView
	if st := c.do("POST", fmt.Sprintf("/api/listeners/%d/terminals", l.ID), map[string]any{"account": a.UID, "term": "vt100"}, &v); st != 201 {
		t.Fatalf("open: %d", st)
	}
	tm, err := c.attach(v.ID, c.base)
	if err != nil {
		t.Fatal(err)
	}
	tm.expect("$ ")
	tm.send("info\r")
	tm.expect("vt100") // the client's, over the account's

	// Over raw, which negotiates no TERM, the admin terminal's still
	// comes first (the connection's hint), over the account's.
	var r listenerView
	rawAddr := freeAddr(t)
	c.do("POST", "/api/listeners", map[string]any{"name": "rr", "enabled": true, "proto": "raw", "addr": rawAddr}, &r)
	var b accountView
	c.do("POST", fmt.Sprintf("/api/listeners/%d/accounts", r.ID), map[string]any{"name": "ann", "password": "pw", "term": "ansi"}, &b)
	tm2, err := c.terminalAs(r.ID, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	tm2.expect("$ ")
	tm2.send("info\r")
	tm2.expect("xterm-256color")
	var got accountView
	c.do("GET", fmt.Sprintf("/api/accounts/%d", b.ID), nil, &got)
	if got.Term != "ansi" {
		t.Errorf("account term %q", got.Term)
	}

	// A raw client sends no TERM: the account's.
	nc, err := net.DialTimeout("tcp", rawAddr, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	nc.SetDeadline(time.Now().Add(10 * time.Second))
	nc.Write([]byte("ann\r\npw\r\ninfo\r\n"))
	var seen []byte
	buf := make([]byte, 4096)
	for !strings.Contains(string(seen), "TERM               ansi") {
		n, err := nc.Read(buf)
		if err != nil {
			t.Fatalf("raw client: %v; got %q", err, seen)
		}
		seen = append(seen, buf[:n]...)
	}
}

// A server that forces its TERM keeps it whatever the client asks for,
// and says what it asked for.
func TestTerminalTermForced(t *testing.T) {
	c, _ := setup(t)
	c.login()
	var l listenerView
	c.do("POST", "/api/listeners", map[string]any{"name": "tf", "enabled": true, "proto": "telnet", "addr": freeAddr(t),
		"term": "vt100", "term_force": true, "options": map[string]any{"negotiation_timeout_ms": 100}}, &l)
	var a accountView
	c.do("POST", fmt.Sprintf("/api/listeners/%d/accounts", l.ID), map[string]any{"name": "zoe", "password": "pw"}, &a)
	tm, err := c.terminalAs(l.ID, a.ID) // announces xterm-256color
	if err != nil {
		t.Fatal(err)
	}
	tm.expect("$ ")
	tm.send("info\r")
	tm.expect("vt100")
	var list []struct {
		Term          string
		RequestedTerm string `json:"requested_term"`
	}
	c.do("GET", fmt.Sprintf("/api/listeners/%d/sessions", l.ID), nil, &list)
	if len(list) != 1 || list[0].Term != "vt100" || list[0].RequestedTerm != "xterm-256color" {
		t.Errorf("sessions %+v", list)
	}
}

// The test menu, reached from an admin terminal, follows the arrows.
func TestTerminalMenuArrows(t *testing.T) {
	for _, proto := range []string{"telnet", "ssh", "raw"} {
		t.Run(proto, func(t *testing.T) { menuArrows(t, proto) })
	}
}

func menuArrows(t *testing.T, proto string) {
	c, _ := setup(t)
	c.login()
	var l listenerView
	opts := map[string]any{}
	if proto == "telnet" {
		opts["negotiation_timeout_ms"] = 100
	}
	c.do("POST", "/api/listeners", map[string]any{"name": "mm", "enabled": true, "proto": proto, "addr": freeAddr(t),
		"backend": "menu", "options": opts}, &l)
	var a accountView
	c.do("POST", fmt.Sprintf("/api/listeners/%d/accounts", l.ID), map[string]any{"name": "zoe", "password": "pw"}, &a)
	tm, err := c.terminalAs(l.ID, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	tm.expect("> ")
	tm.send("\x1b[B")
	tm.expect("> b")
	tm.send("\x1bOB")
	tm.expect("> c")
}

// A read token watches; it cannot attach to a terminal and type. A full
// token can.
func TestReadTokenCannotAttach(t *testing.T) {
	c, _ := setup(t)
	c.login()
	var l listenerView
	c.do("POST", "/api/listeners", map[string]any{"name": "rt", "enabled": true, "proto": "raw", "addr": freeAddr(t)}, &l)
	var v terminalView
	if st := c.do("POST", fmt.Sprintf("/api/listeners/%d/terminals", l.ID), map[string]any{}, &v); st != 201 {
		t.Fatalf("open: %d", st)
	}
	dial := func(scope string) error {
		var tok struct{ Secret string }
		c.do("POST", "/api/tokens", map[string]string{"name": "t-" + scope, "scope": scope}, &tok)
		u, _ := url.Parse(c.base)
		cfg, _ := websocket.NewConfig(fmt.Sprintf("ws://%s/api/terminals/%s/attach", u.Host, v.ID), c.base)
		cfg.Header = http.Header{"Authorization": {"Bearer " + tok.Secret}}
		ws, err := websocket.DialConfig(cfg)
		if err == nil {
			ws.Close()
		}
		return err
	}
	if dial("read") == nil {
		t.Error("a read token attached to a terminal")
	}
	if err := dial("full"); err != nil {
		t.Errorf("full token: %v", err)
	}
}

// Two admin terminals from one browser, as one account, are two open
// connections: they no longer share a record keyed by the address.
func TestTwoTerminalsTwoConnections(t *testing.T) {
	c, _ := setup(t)
	c.login()
	var l listenerView
	c.do("POST", "/api/listeners", map[string]any{"name": "two", "enabled": true, "proto": "raw", "addr": freeAddr(t)}, &l)
	var a accountView
	c.do("POST", fmt.Sprintf("/api/listeners/%d/accounts", l.ID), map[string]any{"name": "ann", "password": "pw"}, &a)
	for _, id := range []int64{a.ID, a.ID} {
		tm, err := c.terminalAs(l.ID, id)
		if err != nil {
			t.Fatal(err)
		}
		tm.expect("$ ")
	}
	var conns []struct {
		User  string
		Ended string
	}
	c.do("GET", fmt.Sprintf("/api/listeners/%d/connections", l.ID), nil, &conns)
	open := 0
	for _, x := range conns {
		if x.User == "ann" && (x.Ended == "" || strings.HasPrefix(x.Ended, "0001")) {
			open++
		}
	}
	if open != 2 {
		t.Errorf("open connections %+v", conns)
	}
}

// Renaming a running server keeps its sessions and its logs: they are its
// by id, and their view gives the new name.
func TestRenameKeepsSessionsAndLogs(t *testing.T) {
	c, _ := setup(t)
	c.login()
	var l listenerView
	addr := freeAddr(t)
	c.do("POST", "/api/listeners", map[string]any{"name": "before", "enabled": true, "proto": "raw", "addr": addr}, &l)
	var a accountView
	c.do("POST", fmt.Sprintf("/api/listeners/%d/accounts", l.ID), map[string]any{"name": "ann", "password": "pw"}, &a)
	tm, err := c.terminalAs(l.ID, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	tm.expect("$ ")
	if st := c.do("PUT", fmt.Sprintf("/api/listeners/%d", l.ID), map[string]any{"name": "after", "enabled": true, "proto": "raw", "addr": addr}, nil); st != 200 {
		t.Fatalf("rename: %d", st)
	}
	// A new session after the rename.
	tm2, err := c.terminalAs(l.ID, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	tm2.expect("$ ")
	var list []struct {
		ID     int64
		Server string
	}
	c.do("GET", fmt.Sprintf("/api/listeners/%d/sessions", l.ID), nil, &list)
	if len(list) != 2 {
		t.Fatalf("sessions after rename: %+v", list)
	}
	for _, s := range list {
		var one struct {
			Server      string
			ListenerUID string `json:"listener_uid"`
		}
		c.do("GET", fmt.Sprintf("/api/sessions/%d", s.ID), nil, &one)
		if s.Server != "after" || one.Server != "after" || one.ListenerUID != l.UID {
			t.Errorf("session %d: list %q, one %+v", s.ID, s.Server, one)
		}
	}
	var logs []struct{ Msg string }
	c.do("GET", fmt.Sprintf("/api/listeners/%d/logs?q=signed+in", l.ID), nil, &logs)
	if len(logs) < 2 {
		t.Errorf("the server's logs lost its sessions after the rename: %+v", logs)
	}
}
