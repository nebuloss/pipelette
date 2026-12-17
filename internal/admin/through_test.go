package admin_test

import (
	"fmt"
	"net"
	"testing"
	"time"

	"golang.org/x/net/proxy"
)

// A session that came through a proxy server names it, and the
// connection log says where each tunnel went.
func TestSessionThroughProxy(t *testing.T) {
	c, _ := setup(t)
	c.login()
	var raw, socks listenerView
	rawAddr, socksAddr := freeAddr(t), freeAddr(t)
	c.do("POST", "/api/listeners", map[string]any{"name": "w", "enabled": true, "proto": "raw", "addr": rawAddr}, &raw)
	c.do("POST", "/api/listeners", map[string]any{"name": "s", "enabled": true, "proto": "socks", "addr": socksAddr}, &socks)
	c.do("POST", fmt.Sprintf("/api/listeners/%d/accounts", raw.ID), map[string]any{"name": "zoe", "password": "secret"}, nil)

	d, err := proxy.SOCKS5("tcp", socksAddr, nil, proxy.Direct)
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(rawAddr)
	conn, err := d.Dial("tcp", "anyhost.example:"+port)
	if err != nil {
		t.Fatal(err)
	}
	conn.Write([]byte("zoe\r\nsecret\r\n"))
	type sess struct {
		ID       uint64
		User     string
		Proxy    string `json:"proxy"`
		ProxyUID string `json:"proxy_uid"`
	}
	var list []sess
	deadline := time.Now().Add(5 * time.Second)
	for {
		c.do("GET", fmt.Sprintf("/api/listeners/%d/sessions", raw.ID), nil, &list)
		if len(list) == 1 && list[0].User == "zoe" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("sessions %+v", list)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if list[0].Proxy != "s" || list[0].ProxyUID != socks.UID {
		t.Errorf("listed: %+v", list[0])
	}
	var one sess
	c.do("GET", fmt.Sprintf("/api/sessions/%d", list[0].ID), nil, &one)
	if one.Proxy != "s" || one.ProxyUID != socks.UID {
		t.Errorf("one: %+v", one)
	}

	type connection struct {
		Via       string `json:"via"`
		ProxyID   int64  `json:"proxy_id"`
		ReachedID int64  `json:"reached_id"`
		Outcome   string `json:"outcome"`
	}
	var rc, sc []connection
	c.do("GET", fmt.Sprintf("/api/listeners/%d/connections", raw.ID), nil, &rc)
	c.do("GET", fmt.Sprintf("/api/listeners/%d/connections", socks.ID), nil, &sc)
	if len(rc) != 1 || rc[0].Via != "proxy" || rc[0].ProxyID != socks.ID {
		t.Errorf("raw's connections: %+v", rc)
	}
	if len(sc) != 1 || sc[0].ReachedID != raw.ID {
		t.Errorf("proxy's connections: %+v", sc)
	}
	conn.Close()
	// Ended, they keep it.
	deadline = time.Now().Add(5 * time.Second)
	for {
		c.do("GET", fmt.Sprintf("/api/listeners/%d/connections", raw.ID), nil, &rc)
		c.do("GET", fmt.Sprintf("/api/listeners/%d/connections", socks.ID), nil, &sc)
		if len(rc) == 1 && rc[0].Outcome != "open" && len(sc) == 1 && sc[0].Outcome != "open" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("not ended: %+v %+v", rc, sc)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if rc[0].Via != "proxy" || rc[0].ProxyID != socks.ID || sc[0].ReachedID != raw.ID {
		t.Errorf("ended: %+v %+v", rc, sc)
	}
}
