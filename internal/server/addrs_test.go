package server_test

import (
	"io"
	"net"
	"testing"
	"time"

	"golang.org/x/net/proxy"

	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/plugintest"
	"github.com/nebuloss/pipelette/internal/server"
)

// status is the named listener's Status.
func status(t *testing.T, srv *server.Server, name string) server.Status {
	t.Helper()
	for _, st := range srv.Running() {
		if st.Name == name {
			return st
		}
	}
	t.Fatalf("%s not running", name)
	return server.Status{}
}

func echoes(t *testing.T, c net.Conn, what string) {
	t.Helper()
	defer c.Close()
	c.SetDeadline(time.Now().Add(plugintest.Timeout))
	c.Write([]byte(what))
	b := make([]byte, len(what))
	if _, err := io.ReadFull(c, b); err != nil || string(b) != what {
		t.Fatalf("%q: %q %v", what, b, err)
	}
}

// One server on two addresses: both accept, counted together against
// max_conns; a proxy reaches it by either port; closing it closes both.
func TestTwoAddresses(t *testing.T) {
	srv := plugintest.NewServer(t, t.TempDir())
	first, err := srv.Open(model.Listener{Name: "e", Proto: "echo", Addrs: []string{"127.0.0.1:0", "127.0.0.1:0"}, MaxConns: 2})
	if err != nil {
		t.Fatal(err)
	}
	st := status(t, srv, "e")
	if len(st.Addrs) != 2 || st.Addrs[0].Bound != first.String() || st.Addrs[1].Bound == "" || st.Addrs[1].Error != "" {
		t.Fatalf("status: %+v", st)
	}
	second := st.Addrs[1].Bound
	a := plugintest.Dial(t, first.String())
	a.Send("one")
	a.Expect("one")
	b := plugintest.Dial(t, second)
	b.Send("two")
	b.Expect("two")
	// max_conns is the server's, not each address's.
	plugintest.Dial(t, second).ExpectClosed()
	a.Close()
	b.Close()

	p, err := srv.Open(model.Listener{Name: "socks", Proto: "socks", Addr: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	d, err := proxy.SOCKS5("tcp", p.String(), nil, proxy.Direct)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond) // the slots of a and b free
	for _, at := range []string{first.String(), second} {
		_, port, _ := net.SplitHostPort(at)
		c, err := d.Dial("tcp", "host.example:"+port)
		if err != nil {
			t.Fatalf("through the proxy to %s: %v", at, err)
		}
		echoes(t, c, "via "+port)
	}

	srv.Close("e")
	for _, at := range []string{first.String(), second} {
		if c, err := net.DialTimeout("tcp", at, time.Second); err == nil {
			c.Close()
			t.Errorf("%s still accepts after Close", at)
		}
	}
}

// An address that cannot open leaves the others running, its error in
// the status; none opening is Open's error.
func TestOneAddressFails(t *testing.T) {
	srv := plugintest.NewServer(t, t.TempDir())
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	got, err := srv.Open(model.Listener{Name: "half", Proto: "echo", Addrs: []string{busy.Addr().String(), "127.0.0.1:0"}})
	if err != nil {
		t.Fatal(err)
	}
	st := status(t, srv, "half")
	if st.Addr != got.String() || st.Addrs[0].Error == "" || st.Addrs[0].Bound != "" || st.Addrs[1].Bound != got.String() {
		t.Errorf("status: %+v", st)
	}
	c := plugintest.Dial(t, got.String())
	c.Send("up")
	c.Expect("up")
	c.Close()
	if _, err := srv.Open(model.Listener{Name: "none", Proto: "echo", Addrs: []string{busy.Addr().String()}}); err == nil {
		t.Error("opened with no address")
	}
	if _, ok := srv.Addr("none"); ok {
		t.Error("none runs")
	}
}
