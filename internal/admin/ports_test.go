package admin_test

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"testing"
)

type portCheck struct {
	Addr    string `json:"addr"`
	Port    int    `json:"port"`
	Free    bool   `json:"free"`
	Servers []struct {
		UID   string `json:"uid"`
		Name  string `json:"name"`
		State string `json:"state"`
	} `json:"servers"`
	Host       bool   `json:"host"`
	Error      string `json:"error"`
	Suggestion int    `json:"suggestion"`
	Taken      []struct {
		Port   int    `json:"port"`
		Server string `json:"server"`
	} `json:"taken"`
}

func (c *client) checkPort(addr, listener string) (portCheck, int) {
	c.t.Helper()
	q := url.Values{"addr": {addr}}
	if listener != "" {
		q.Set("listener", listener)
	}
	var pc portCheck
	st := c.do("GET", "/api/ports/check?"+q.Encode(), nil, &pc)
	return pc, st
}

func portNum(t *testing.T, addr string) int {
	t.Helper()
	_, ps, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := strconv.Atoi(ps)
	return p
}

// bindable reports whether a server could listen on the port now.
func bindable(port int) bool {
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return false
	}
	l.Close()
	return true
}

// A port held by a running server is taken, named, with a free port
// suggested; from the server itself it is free.
func TestPortCheckServer(t *testing.T) {
	c, _ := setup(t)
	c.login()
	addr := freeAddr(t)
	port := portNum(t, addr)
	var v listenerView
	if st := c.do("POST", "/api/listeners", map[string]any{"name": "e", "enabled": true, "proto": "echo", "addr": addr}, &v); st != 201 || v.State != "running" {
		t.Fatalf("create: %d %+v", st, v)
	}
	for _, a := range []string{addr, fmt.Sprintf(":%d", port)} {
		pc, st := c.checkPort(a, "")
		if st != 200 || pc.Free || pc.Host || pc.Port != port || len(pc.Servers) != 1 || pc.Servers[0].Name != "e" || pc.Servers[0].UID != v.UID {
			t.Errorf("%s: %d %+v", a, st, pc)
		}
		if pc.Suggestion <= port || !bindable(pc.Suggestion) {
			t.Errorf("%s: suggestion %d", a, pc.Suggestion)
		}
	}
	// Another interface than the server's: no clash.
	if pc, _ := c.checkPort(fmt.Sprintf("127.0.0.2:%d", port), ""); len(pc.Servers) != 0 {
		t.Errorf("127.0.0.2: %+v", pc)
	}
	// Its own port, by uid or id: free, though the bind test fails.
	for _, id := range []string{v.UID, strconv.FormatInt(v.ID, 10)} {
		if pc, st := c.checkPort(addr, id); st != 200 || !pc.Free || pc.Host || len(pc.Servers) != 0 || pc.Suggestion != 0 {
			t.Errorf("own port (%s): %d %+v", id, st, pc)
		}
	}
	// Near it, it is listed by name.
	pc, _ := c.checkPort(fmt.Sprintf("127.0.0.1:%d", port+1), "")
	found := false
	for _, tk := range pc.Taken {
		found = found || tk.Port == port && tk.Server == "e"
	}
	if !found {
		t.Errorf("taken near %d: %+v", port+1, pc.Taken)
	}
}

// A port held by something else on the host is taken by the host.
func TestPortCheckHost(t *testing.T) {
	c, _ := setup(t)
	c.login()
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	addr := busy.Addr().String()
	port := portNum(t, addr)
	pc, st := c.checkPort(addr, "")
	if st != 200 || pc.Free || !pc.Host || len(pc.Servers) != 0 || pc.Error != "" {
		t.Fatalf("busy: %d %+v", st, pc)
	}
	if pc.Suggestion <= port || !bindable(pc.Suggestion) {
		t.Errorf("suggestion %d", pc.Suggestion)
	}
	if port < 65535 {
		pc, _ := c.checkPort(fmt.Sprintf("127.0.0.1:%d", port+1), "")
		found := false
		for _, tk := range pc.Taken {
			found = found || tk.Port == port && tk.Server == ""
		}
		if !found {
			t.Errorf("taken near %d: %+v", port+1, pc.Taken)
		}
	}
}

// A server switched off on the port is listed, and leaves it free; a free
// port has no suggestion; port 0 is free; a bad address is refused.
func TestPortCheckFree(t *testing.T) {
	c, _ := setup(t)
	c.login()
	addr := freeAddr(t)
	pc, st := c.checkPort(addr, "")
	if st != 200 || !pc.Free || pc.Host || len(pc.Servers) != 0 || pc.Suggestion != 0 {
		t.Errorf("free: %d %+v", st, pc)
	}
	var v listenerView
	if st := c.do("POST", "/api/listeners", map[string]any{"name": "off", "enabled": false, "proto": "echo", "addr": addr}, &v); st != 201 {
		t.Fatalf("create: %d", st)
	}
	pc, _ = c.checkPort(addr, "")
	if !pc.Free || len(pc.Servers) != 1 || pc.Servers[0].State != "disabled" {
		t.Errorf("switched off: %+v", pc)
	}
	if pc, st := c.checkPort("127.0.0.1:0", ""); st != 200 || !pc.Free {
		t.Errorf("port 0: %d %+v", st, pc)
	}
	for _, bad := range []string{"", "nonsense", "127.0.0.1:70000", ":x"} {
		if _, st := c.checkPort(bad, ""); st != 400 {
			t.Errorf("%q: %d", bad, st)
		}
	}
	if _, st := c.checkPort(addr, "not-an-id"); st != 400 {
		t.Errorf("bad listener: %d", st)
	}
}
