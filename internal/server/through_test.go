package server_test

import (
	"net"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/proxy"

	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/plugintest"
	"github.com/nebuloss/pipelette/internal/server"
)

// A tunnel says where it went: the proxy's connection names the server
// it reached, the server's connection and its session the proxy.
func TestTunnelRecords(t *testing.T) {
	srv := plugintest.NewServer(t, t.TempDir())
	var mu sync.Mutex
	var ended []server.Conn
	srv.SetOnConn(func(c server.Conn) {
		mu.Lock()
		ended = append(ended, c)
		mu.Unlock()
	})
	f := false
	raw := model.Listener{ID: 2, Name: "raw", Proto: "raw", Addr: "127.0.0.1:0",
		Options: plugintest.Options(t, map[string]any{"login": f, "account": plugintest.EchoUser})}
	plugintest.SetUsers(t, srv, raw.Name, raw.Proto, plugintest.Users(t))
	ra, err := srv.Open(raw)
	if err != nil {
		t.Fatal(err)
	}
	pa, err := srv.Open(model.Listener{ID: 1, Name: "socks", Proto: "socks", Addr: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(ra.String())
	d, err := proxy.SOCKS5("tcp", pa.String(), nil, proxy.Direct)
	if err != nil {
		t.Fatal(err)
	}
	c, err := d.Dial("tcp", "anywhere.example:"+port)
	if err != nil {
		t.Fatal(err)
	}
	// The session is there once the echo backend answers.
	c.SetDeadline(time.Now().Add(plugintest.Timeout))
	c.Write([]byte("ping"))
	b := make([]byte, 4)
	if _, err := c.Read(b); err != nil {
		t.Fatal(err)
	}
	sessions := srv.Sessions("raw")
	if len(sessions) != 1 {
		t.Fatalf("%d sessions on raw", len(sessions))
	}
	if got := srv.Through(sessions[0].ID()); got != 1 {
		t.Errorf("session came through %d, want 1", got)
	}
	open := srv.OpenConns("socks")
	if len(open) != 1 || open[0].ReachedID != 2 {
		t.Errorf("proxy's open connection: %+v", open)
	}
	open = srv.OpenConns("raw")
	if len(open) != 1 || open[0].ProxyID != 1 || open[0].Admin {
		t.Errorf("raw's open connection: %+v", open)
	}
	c.Close()
	deadline := time.Now().Add(plugintest.Timeout)
	for {
		mu.Lock()
		n := len(ended)
		mu.Unlock()
		if n == 2 || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(ended) != 2 {
		t.Fatalf("ended: %+v", ended)
	}
	for _, e := range ended {
		switch e.Listener {
		case "socks":
			if e.ReachedID != 2 || e.ProxyID != 0 {
				t.Errorf("proxy's record: %+v", e)
			}
		case "raw":
			if e.ProxyID != 1 || e.ReachedID != 0 {
				t.Errorf("raw's record: %+v", e)
			}
		}
	}
}
