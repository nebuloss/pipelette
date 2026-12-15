package admin_test

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/plugintest"
)

// A protocol turned off stops its servers and refuses new ones; turned
// on, they start again. A shell command turned off is not found.
func TestExtensionSwitches(t *testing.T) {
	c, _ := setup(t)
	c.login()
	addr := freeAddr(t)
	var v listenerView
	c.do("POST", "/api/listeners", map[string]any{"name": "e", "enabled": true, "proto": "echo", "addr": addr}, &v)
	if v.State != "running" {
		t.Fatalf("not running: %+v", v)
	}
	if st := c.do("PUT", "/api/extensions/protocol/echo", map[string]bool{"on": false}, nil); st != 200 {
		t.Fatalf("turn off: %d", st)
	}
	c.do("GET", fmt.Sprintf("/api/listeners/%d", v.ID), nil, &v)
	if v.State != "failed" || !strings.Contains(v.Error, "turned off") {
		t.Errorf("after off: %+v", v)
	}
	if st := c.do("POST", "/api/listeners", map[string]any{"name": "e2", "proto": "echo", "addr": freeAddr(t)}, nil); st != 400 {
		t.Errorf("new echo server while off: %d", st)
	}
	var cat []struct {
		Kind string
		Off  []string
	}
	c.do("GET", "/api/catalog", nil, &cat)
	found := false
	for _, k := range cat {
		if k.Kind == "protocol" && len(k.Off) == 1 && k.Off[0] == "echo" {
			found = true
		}
	}
	if !found {
		t.Errorf("catalog does not say echo is off: %+v", cat)
	}
	if st := c.do("PUT", "/api/extensions/protocol/echo", map[string]bool{"on": true}, nil); st != 200 {
		t.Fatalf("turn on: %d", st)
	}
	c.do("GET", fmt.Sprintf("/api/listeners/%d", v.ID), nil, &v)
	if v.State != "running" {
		t.Errorf("after on: %+v", v)
	}
	if st := c.do("PUT", "/api/extensions/protocol/nope", map[string]bool{"on": false}, nil); st != 400 {
		t.Errorf("unknown extension: %d", st)
	}
	if st := c.do("PUT", "/api/extensions/transport/tcp", map[string]bool{"on": false}, nil); st != 400 {
		t.Errorf("transport switched: %d", st)
	}
	// Leave the registries as found for the other tests.
	t.Cleanup(func() { c.do("PUT", "/api/extensions/shell%20command/date", map[string]bool{"on": true}, nil) })
	if st := c.do("PUT", "/api/extensions/shell%20command/date", map[string]bool{"on": false}, nil); st != 200 {
		t.Fatalf("turn off date: %d", st)
	}
	var sv listenerView
	saddr := freeAddr(t)
	c.do("POST", "/api/listeners", map[string]any{"name": "sh", "enabled": true, "proto": "raw", "addr": saddr, "backend": "shell"}, &sv)
	c.do("POST", fmt.Sprintf("/api/listeners/%d/accounts", sv.ID), map[string]any{"name": "guest"}, nil)
	if st := c.do("PUT", fmt.Sprintf("/api/listeners/%d", sv.ID), map[string]any{"name": "sh", "proto": "raw", "addr": saddr, "backend": "shell",
		"options": map[string]any{"login": false, "account": "guest"}}, &sv); st != 200 {
		t.Fatalf("login off: %d", st)
	}
	conn := plugintest.Dial(t, saddr)
	conn.Expect("$ ")
	conn.Send("date\r\n")
	conn.Expect("command not found")
	conn.Close()
}

// An API token reads with scope read, changes with full, never manages
// tokens; a revoked one is refused.
func TestAPITokens(t *testing.T) {
	c, _ := setup(t)
	c.login()
	var rd, full struct {
		ID     int64
		Secret string
	}
	if st := c.do("POST", "/api/tokens", map[string]string{"name": "agent-r", "scope": "read"}, &rd); st != 201 || !strings.HasPrefix(rd.Secret, "plt_") {
		t.Fatalf("add read token: %d %+v", st, rd)
	}
	c.do("POST", "/api/tokens", map[string]string{"name": "agent-f", "scope": "full"}, &full)
	if st := c.do("POST", "/api/tokens", map[string]string{"name": "agent-f", "scope": "full"}, nil); st != 409 {
		t.Errorf("duplicate name: %d", st)
	}
	call := func(secret, method, path, body string) int {
		req, _ := http.NewRequest(method, c.base+path, bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer "+secret)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req) // no cookie
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	body := fmt.Sprintf(`{"name":"x","proto":"echo","addr":%q}`, freeAddr(t))
	if st := call(rd.Secret, "GET", "/api/listeners", ""); st != 200 {
		t.Errorf("read token GET: %d", st)
	}
	if st := call(rd.Secret, "POST", "/api/listeners", body); st != 403 {
		t.Errorf("read token POST: %d", st)
	}
	if st := call(full.Secret, "POST", "/api/listeners", body); st != 201 {
		t.Errorf("full token POST: %d", st)
	}
	if st := call(full.Secret, "GET", "/api/tokens", ""); st != 403 {
		t.Errorf("token lists tokens: %d", st)
	}
	if st := call("plt_nope", "GET", "/api/listeners", ""); st != 401 {
		t.Errorf("unknown token: %d", st)
	}
	if st := c.do("DELETE", fmt.Sprintf("/api/tokens/%d", rd.ID), nil, nil); st != 204 {
		t.Fatalf("revoke: %d", st)
	}
	if st := call(rd.Secret, "GET", "/api/listeners", ""); st != 401 {
		t.Errorf("revoked token: %d", st)
	}
	// The API log: the tokens' calls and the signed-in changes, not the
	// signed-in reads.
	var log []struct {
		Who, Method, Path string
		Status            int
	}
	c.do("GET", "/api/requests", nil, &log)
	seen := map[string]bool{}
	for _, l := range log {
		seen[fmt.Sprintf("%s %s %s %d", l.Who, l.Method, l.Path, l.Status)] = true
		if l.Who == "admin" && l.Method == "GET" {
			t.Errorf("signed-in read logged: %+v", l)
		}
	}
	for _, want := range []string{
		"token:agent-r GET /api/listeners 200",
		"token:agent-r POST /api/listeners 403",
		"token:agent-f POST /api/listeners 201",
		"token:? GET /api/listeners 401",
		"admin POST /api/tokens 201",
	} {
		if !seen[want] {
			t.Errorf("not logged: %s (log: %v)", want, seen)
		}
	}
}

// Every connection is logged: open ones first, then ended, with who
// signed in and how much went each way.
func TestConnectionLog(t *testing.T) {
	c, _ := setup(t)
	c.login()
	addr := freeAddr(t)
	var v listenerView
	c.do("POST", "/api/listeners", map[string]any{"name": "e", "enabled": true, "proto": "echo", "addr": addr}, &v)
	conn := plugintest.Dial(t, addr)
	conn.Send("hello\r\n")
	conn.Expect("hello")
	var cs []struct {
		Outcome string
		Remote  string
		In      int64 `json:"bytes_in"`
		Out     int64 `json:"bytes_out"`
	}
	c.do("GET", fmt.Sprintf("/api/listeners/%d/connections", v.ID), nil, &cs)
	if len(cs) != 1 || cs[0].Outcome != "open" || cs[0].In != 7 {
		t.Errorf("open: %+v", cs)
	}
	conn.Close()
	deadline := time.Now().Add(2 * time.Second)
	for {
		c.do("GET", "/api/connections", nil, &cs)
		if len(cs) == 1 && cs[0].Outcome == "closed" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("closed: %+v", cs)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if cs[0].In != 7 || cs[0].Out < 7 || cs[0].Remote == "" {
		t.Errorf("record: %+v", cs[0])
	}
}

// A server and an account are reached by their UID as by their number.
func TestUIDs(t *testing.T) {
	c, _ := setup(t)
	c.login()
	var v struct {
		ID  int64
		UID string
	}
	c.do("POST", "/api/listeners", map[string]any{"name": "u", "proto": "telnet", "addr": freeAddr(t)}, &v)
	if len(v.UID) != 36 {
		t.Fatalf("uid: %+v", v)
	}
	var got struct{ ID int64 }
	if st := c.do("GET", "/api/listeners/"+v.UID, nil, &got); st != 200 || got.ID != v.ID {
		t.Errorf("by uid: %d %+v", st, got)
	}
	var a struct {
		ID  int64
		UID string
	}
	if st := c.do("POST", "/api/listeners/"+v.UID+"/accounts", map[string]any{"name": "zoe", "password": "pw"}, &a); st != 201 || len(a.UID) != 36 {
		t.Fatalf("account: %d %+v", st, a)
	}
	if st := c.do("GET", "/api/accounts/"+a.UID, nil, &got); st != 200 || got.ID != a.ID {
		t.Errorf("account by uid: %d %+v", st, got)
	}
	if st := c.do("GET", "/api/listeners/00000000-0000-4000-8000-000000000000", nil, nil); st != 404 {
		t.Errorf("unknown uid: %d", st)
	}
	if st := c.do("GET", "/api/listeners/nope", nil, nil); st != 400 {
		t.Errorf("bad id: %d", st)
	}
}

// The description and the guide are there without signing in.
func TestAPIDiscovery(t *testing.T) {
	c, _ := setup(t)
	var doc map[string]any
	if st := c.do("GET", "/api/openapi.json", nil, &doc); st != 200 || doc["openapi"] != "3.1.0" {
		t.Fatalf("openapi: %d %v", st, doc["openapi"])
	}
	if st := c.do("GET", "/api", nil, nil); st != 200 {
		t.Errorf("/api: %d", st)
	}
	resp, err := c.http.Get(c.base + "/llms.txt")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), "/api/openapi.json") || strings.Contains(string(b), "{version}") {
		t.Errorf("llms.txt: %s", b)
	}
	var e struct{ Error struct{ Message string } }
	c.do("GET", "/api/nonesuch", nil, &e)
	if !strings.Contains(e.Error.Message, "/api/openapi.json") {
		t.Errorf("404 does not point to the description: %q", e.Error.Message)
	}
}

// Moving a running server to an address already taken is refused, and
// both the stored settings and the running server stay as they were.
func TestFailedRestartRollsBack(t *testing.T) {
	c, _ := setup(t)
	c.login()
	addr := freeAddr(t)
	var l struct {
		ID    int64
		Addr  string
		State string
		Bound string
	}
	c.do("POST", "/api/listeners", map[string]any{"name": "mv", "enabled": true, "proto": "echo", "addr": addr}, &l)
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	var e struct{ Error struct{ Message string } }
	st := c.do("PUT", fmt.Sprintf("/api/listeners/%d", l.ID), map[string]any{"name": "mv", "enabled": true, "proto": "echo", "addr": taken.Addr().String()}, &e)
	if st != 400 || !strings.Contains(e.Error.Message, "not applied") {
		t.Fatalf("PUT to a taken address: %d %q", st, e.Error.Message)
	}
	c.do("GET", fmt.Sprintf("/api/listeners/%d", l.ID), nil, &l)
	if l.Addr != addr || l.State != "running" {
		t.Errorf("after the refused change: %+v (want addr %s, running)", l, addr)
	}
}

// A UUID names one kind: an account's on a server route (or the other way
// round) is not found, and nothing of the other kind is touched.
func TestUIDOfOtherKind(t *testing.T) {
	c, _ := setup(t)
	c.login()
	var l struct {
		ID  int64
		UID string
	}
	c.do("POST", "/api/listeners", map[string]any{"name": "k", "proto": "raw", "addr": freeAddr(t)}, &l)
	var a struct {
		ID  int64
		UID string
	}
	c.do("POST", fmt.Sprintf("/api/listeners/%s/accounts", l.UID), map[string]any{"name": "ann", "password": "pw"}, &a)
	if st := c.do("DELETE", "/api/listeners/"+a.UID, nil, nil); st != 404 {
		t.Errorf("DELETE server by an account's UUID: %d", st)
	}
	if st := c.do("GET", "/api/accounts/"+l.UID, nil, nil); st != 404 {
		t.Errorf("GET account by a server's UUID: %d", st)
	}
	if st := c.do("GET", "/api/listeners/"+l.UID, nil, nil); st != 200 {
		t.Errorf("the server is gone: %d", st)
	}
	if st := c.do("GET", "/api/accounts/"+a.UID, nil, nil); st != 200 {
		t.Errorf("account by its UUID: %d", st)
	}
}

// Wrong passwords sent in parallel get no more tries than sent one by one.
func TestThrottleParallel(t *testing.T) {
	c, _ := setup(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	wrong := 0
	for range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if c.do("POST", "/api/login", map[string]string{"password": "nope"}, nil) == 401 {
				mu.Lock()
				wrong++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if wrong > 5 {
		t.Errorf("%d passwords checked in parallel, want at most 5", wrong)
	}
}
