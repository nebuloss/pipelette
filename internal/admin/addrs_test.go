package admin_test

import (
	"fmt"
	"net"
	"strings"
	"testing"

	"github.com/nebuloss/pipelette/internal/plugintest"
)

// A server on two addresses answers on both, says so per address, and
// is changed and checked as one server.
func TestServerOnTwoAddresses(t *testing.T) {
	c, _ := setup(t)
	c.login()
	a1, a2 := freeAddr(t), freeAddr(t)
	var v listenerView
	if st := c.do("POST", "/api/listeners", map[string]any{"name": "two", "enabled": true, "proto": "echo", "addrs": []string{a1, a2}}, &v); st != 201 {
		t.Fatalf("create: %d %+v", st, v)
	}
	if v.State != "running" || v.Addr != a1 || len(v.Addrs) != 2 || len(v.Listening) != 2 || v.Listening[1].Bound != a2 {
		t.Fatalf("created: %+v", v)
	}
	for _, a := range []string{a1, a2} {
		conn := plugintest.Dial(t, a)
		conn.Send("hi " + a)
		conn.Expect("hi " + a)
		conn.Close()
	}

	// The second port is the server's, for others; free for itself.
	if pc, _ := c.checkPort(a2, ""); pc.Free || len(pc.Servers) != 1 || pc.Servers[0].Name != "two" {
		t.Errorf("second port: %+v", pc)
	}
	if pc, _ := c.checkPort(a2, v.UID); !pc.Free || len(pc.Servers) != 0 || pc.Host {
		t.Errorf("second port, own: %+v", pc)
	}

	path := fmt.Sprintf("/api/listeners/%d", v.ID)
	// Overlapping addresses of one server are refused.
	_, p1, _ := net.SplitHostPort(a1)
	if st := c.do("PUT", path, map[string]any{"name": "two", "proto": "echo", "addrs": []string{a1, ":" + p1}}, nil); st != 400 {
		t.Errorf("overlap: %d", st)
	}
	// addr and addrs disagreeing are refused.
	if st := c.do("PUT", path, map[string]any{"name": "two", "proto": "echo", "addr": a2, "addrs": []string{a1, a2}}, nil); st != 400 {
		t.Errorf("disagree: %d", st)
	}
	// A client that knows only addr gets one address.
	if st := c.do("PUT", path, map[string]any{"name": "two", "proto": "echo", "addr": a2}, &v); st != 200 || len(v.Addrs) != 1 || v.Addrs[0] != a2 || v.State != "running" {
		t.Fatalf("addr only: %+v", v)
	}
	if _, err := net.Dial("tcp", a1); err == nil {
		t.Error("the address taken out still accepts")
	}
}

// One address that cannot open leaves the server partly running: the
// other accepts, and the failing one says why.
func TestServerPartlyRunning(t *testing.T) {
	c, _ := setup(t)
	c.login()
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	ok := freeAddr(t)
	var v listenerView
	if st := c.do("POST", "/api/listeners", map[string]any{"name": "half", "enabled": true, "proto": "echo", "addrs": []string{busy.Addr().String(), ok}}, &v); st != 201 {
		t.Fatalf("create: %d", st)
	}
	if v.State != "partial" || !strings.Contains(v.Error, "address already in use") || v.Bound != ok {
		t.Fatalf("partial: %+v", v)
	}
	if len(v.Listening) != 2 || v.Listening[0].Error == "" || v.Listening[0].Bound != "" || v.Listening[1].Bound != ok || v.Listening[1].Error != "" {
		t.Errorf("listening: %+v", v.Listening)
	}
	conn := plugintest.Dial(t, ok)
	conn.Send("up")
	conn.Expect("up")
	var o struct {
		Partial int `json:"partial"`
	}
	if c.do("GET", "/api/overview", nil, &o); o.Partial != 1 {
		t.Errorf("overview partial: %d", o.Partial)
	}
}
