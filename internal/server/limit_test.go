package server_test

import (
	"errors"
	"net"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/plugintest"
	"github.com/nebuloss/pipelette/internal/server"
)

// waitConns waits until the servers have open connections together.
func waitConns(t *testing.T, srv *server.Server, open int) {
	t.Helper()
	deadline := time.Now().Add(plugintest.Timeout)
	for {
		n, _ := srv.Conns()
		if n == open {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d open, want %d", n, open)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// The global limit counts every server's connections together: over
// it, a second server refuses too, and counts the refusal; raised live,
// connections come in without reopening anything; lowered, the open
// ones stay.
func TestGlobalLimit(t *testing.T) {
	srv := plugintest.NewServer(t, t.TempDir())
	srv.SetMaxConns(2)
	a, err := srv.Open(model.Listener{Name: "a", Proto: "echo", Addr: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := srv.Open(model.Listener{Name: "b", Proto: "echo", Addr: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	c1 := plugintest.Dial(t, a.String())
	c1.Send("1")
	c1.Expect("1")
	c2 := plugintest.Dial(t, b.String())
	c2.Send("2")
	c2.Expect("2")
	if open, max := srv.Conns(); open != 2 || max != 2 {
		t.Fatalf("conns %d of %d", open, max)
	}
	plugintest.Dial(t, a.String()).ExpectClosed()
	plugintest.Dial(t, b.String()).ExpectClosed()
	if st := status(t, srv, "b"); st.Refused != 1 || st.Conns != 1 {
		t.Errorf("b: %+v", st)
	}

	srv.SetMaxConns(3)
	c3 := plugintest.Dial(t, b.String())
	c3.Send("3")
	c3.Expect("3")

	// Lowered under what is open: nothing closes, nothing new comes in.
	srv.SetMaxConns(1)
	c1.Send("still")
	c1.Expect("still")
	plugintest.Dial(t, a.String()).ExpectClosed()
	c1.Close()
	c2.Close()
	waitConns(t, srv, 1)
	plugintest.Dial(t, a.String()).ExpectClosed()
	c3.Close()
	waitConns(t, srv, 0)
	c4 := plugintest.Dial(t, a.String())
	c4.Send("4")
	c4.Expect("4")
}

// A server's own max_conns applies under the global limit; a refusal
// by it gives back the global place it took; 0 is no limit of its own.
func TestServerLimitUnderGlobal(t *testing.T) {
	srv := plugintest.NewServer(t, t.TempDir())
	srv.SetMaxConns(3)
	one, err := srv.Open(model.Listener{Name: "one", Proto: "echo", Addr: "127.0.0.1:0", MaxConns: 1})
	if err != nil {
		t.Fatal(err)
	}
	free, err := srv.Open(model.Listener{Name: "free", Proto: "echo", Addr: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	c := plugintest.Dial(t, one.String())
	c.Send("x")
	c.Expect("x")
	for range 3 {
		plugintest.Dial(t, one.String()).ExpectClosed()
	}
	if open, _ := srv.Conns(); open != 1 {
		t.Errorf("refusals kept global places: %d open", open)
	}
	for _, s := range []string{"a", "b"} {
		d := plugintest.Dial(t, free.String())
		d.Send(s)
		d.Expect(s)
	}
	plugintest.Dial(t, free.String()).ExpectClosed()
}

// The admin terminal's Connect respects both limits, saying which.
func TestConnectLimits(t *testing.T) {
	srv := plugintest.NewServer(t, t.TempDir())
	srv.SetMaxConns(2)
	if _, err := srv.Open(model.Listener{Name: "one", Proto: "echo", Addr: "127.0.0.1:0", MaxConns: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.Open(model.Listener{Name: "free", Proto: "echo", Addr: "127.0.0.1:0"}); err != nil {
		t.Fatal(err)
	}
	remote := &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1}
	c, err := srv.Connect("one", remote)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := srv.Connect("one", remote); !errors.Is(err, server.ErrFull) {
		t.Errorf("over the server's limit: %v", err)
	}
	d, err := srv.Connect("free", remote)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := srv.Connect("free", remote); !errors.Is(err, server.ErrAllFull) {
		t.Errorf("over the global limit: %v", err)
	}
}
