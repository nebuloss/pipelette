package server_test

import (
	"strings"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/model"
	_ "github.com/nebuloss/pipelette/internal/plugins"
	"github.com/nebuloss/pipelette/internal/plugintest"
	"github.com/nebuloss/pipelette/internal/server"
)

func TestUnknownExtensions(t *testing.T) {
	cases := map[string]model.Listener{
		"protocol":  {Proto: "gopher", Addr: "127.0.0.1:0"},
		"transport": {Proto: "raw", Transport: "carrier-pigeon", Addr: "127.0.0.1:0"},
		"backend":   {Proto: "raw", Backend: "real-shell", Addr: "127.0.0.1:0"},
	}
	for kind, l := range cases {
		err := plugintest.Prepare(t, l)
		if err == nil || !strings.Contains(err.Error(), "unknown "+kind) || !strings.Contains(err.Error(), "registered:") {
			t.Errorf("%s: %v", kind, err)
		}
	}
}

func TestMaxConns(t *testing.T) {
	addr := plugintest.Start(t, model.Listener{Proto: "echo", MaxConns: 1})["echo"]
	first := plugintest.Dial(t, addr)
	first.Send("x")
	first.Expect("x")
	second := plugintest.Dial(t, addr)
	second.ExpectClosed()
	first.Close()
	time.Sleep(50 * time.Millisecond)
	third := plugintest.Dial(t, addr)
	third.Send("y")
	third.Expect("y")
}

// Without login, a session runs as the server's "account": in the
// listener's backend, else the account's, else the default one.
func TestNoLoginBackend(t *testing.T) {
	f := false
	addrs := plugintest.Start(t,
		model.Listener{Name: "forced", Proto: "raw", Backend: "echo", Options: plugintest.Options(t, map[string]any{"login": f, "account": plugintest.Guest})},
		model.Listener{Name: "test", Proto: "raw", Options: plugintest.Options(t, map[string]any{"login": f, "account": plugintest.User})},
		model.Listener{Name: "echo", Proto: "raw", Options: plugintest.Options(t, map[string]any{"login": f, "account": plugintest.EchoUser})},
		model.Listener{Name: "gone", Proto: "raw", Options: plugintest.Options(t, map[string]any{"login": f, "account": "nobody"})},
	)
	c := plugintest.Dial(t, addrs["forced"])
	c.Send("ping")
	c.Expect("ping")
	d := plugintest.Dial(t, addrs["test"])
	d.Expect("test@pipelette:/$ ")
	e := plugintest.Dial(t, addrs["echo"])
	e.Send("pong")
	e.Expect("pong")
	// An account that is not there (control keeps it from happening):
	// the connection is closed.
	g := plugintest.Dial(t, addrs["gone"])
	g.ExpectClosed()
}

// The "account" option is required with login off, and only then.
func TestNoLoginNeedsAccount(t *testing.T) {
	f, tr := false, true
	srv := plugintest.NewServer(t, t.TempDir())
	for _, o := range []map[string]any{{"login": f}, {"login": tr, "account": "test"}, {"account": "test"}} {
		if err := srv.Check(model.Listener{Name: "x", Proto: "raw", Addr: "127.0.0.1:0", Options: plugintest.Options(t, o)}); err == nil {
			t.Errorf("%v accepted", o)
		}
	}
}

func TestLiveOpenReplaceClose(t *testing.T) {
	srv := plugintest.NewServer(t, t.TempDir())
	a, err := srv.Open(model.Listener{Name: "x", Proto: "echo", Addr: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	c := plugintest.Dial(t, a.String())
	c.Send("one")
	c.Expect("one")

	// Replacing it closes its connections and opens the new settings.
	b, err := srv.Open(model.Listener{Name: "x", Proto: "chargen", Addr: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	c.ExpectClosed()
	d := plugintest.Dial(t, b.String())
	d.Expect("!\"#$%")
	d.Close()

	if st := srv.Running(); len(st) != 1 || st[0].Name != "x" || st[0].Total != 1 {
		t.Errorf("running: %+v", st)
	}
	if !srv.Close("x") || srv.Close("x") {
		t.Error("Close should report once")
	}
	if len(srv.Running()) != 0 {
		t.Error("still running")
	}
}

func TestOpenFailureKeepsOld(t *testing.T) {
	srv := plugintest.NewServer(t, t.TempDir())
	busy, err := srv.Open(model.Listener{Name: "busy", Proto: "echo", Addr: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	// x needs a fixed address to come back to: take a free port.
	probe, err := srv.Open(model.Listener{Name: "probe", Proto: "echo", Addr: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	srv.Close("probe")
	a, err := srv.Open(model.Listener{Name: "x", Proto: "echo", Addr: probe.String()})
	if err != nil {
		t.Fatal(err)
	}
	// Moving x onto busy's address fails; x comes back where it was.
	if _, err := srv.Open(model.Listener{Name: "x", Proto: "echo", Addr: busy.String()}); err == nil {
		t.Fatal("bound a busy address")
	}
	if got, ok := srv.Addr("x"); !ok || got.String() != a.String() {
		t.Errorf("x after failure: %v %v (was %v)", got, ok, a)
	}
}

func TestAccountsSwapLive(t *testing.T) {
	srv := plugintest.NewServer(t, t.TempDir())
	plugintest.SetUsers(t, srv, "r", "raw", plugintest.Users(t))
	plugintest.SetUsers(t, srv, "r2", "raw", plugintest.Users(t))
	a, err := srv.Open(model.Listener{Name: "r", Proto: "raw", Addr: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	login := func() *plugintest.Conn {
		c := plugintest.Dial(t, a.String())
		c.Expect("login: ")
		c.Send(plugintest.User + "\r\n" + plugintest.Password + "\r\n")
		return c
	}
	c := login()
	c.Expect("$ ")
	c.Close()
	// r loses "test": its next login fails; r2, another server, keeps it.
	plugintest.SetUsers(t, srv, "r", "raw", []model.Account{{Name: "other"}})
	if _, ok := srv.Users("r").Lookup(plugintest.User); ok {
		t.Fatal("test still an account of r")
	}
	if _, ok := srv.Users("r2").Lookup(plugintest.User); !ok {
		t.Fatal("r2 lost test too")
	}
	d := login()
	d.Expect("Login incorrect")
	d.Close()
	if err := srv.SetAccounts("r", "raw", []model.Account{{Name: "x", Backend: "no-such-backend"}}); err == nil {
		t.Error("unknown backend accepted")
	}
	key := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl test"
	if err := srv.SetAccounts("r", "raw", []model.Account{{Name: "x", Keys: []model.Key{{Line: key}}}}); err == nil {
		t.Error("keys on a raw server accepted")
	}
	if err := srv.CheckAccount("echo", model.Account{Name: "x"}); err == nil {
		t.Error("account on a server type without accounts accepted")
	}
}

// A connection that does not sign in within the login timeout is closed,
// freeing its slot; one that signs in keeps going past it; a protocol
// without sign-in has no timeout.
func TestLoginTimeout(t *testing.T) {
	old := server.LoginTimeout
	server.LoginTimeout = 300 * time.Millisecond
	t.Cleanup(func() { server.LoginTimeout = old })
	f := false
	addrs := plugintest.Start(t,
		model.Listener{Name: "login", Proto: "raw", MaxConns: 1},
		model.Listener{Name: "open", Proto: "raw", Options: plugintest.Options(t, map[string]any{"login": f, "account": plugintest.User})},
		model.Listener{Name: "echo", Proto: "echo"},
	)
	silent := plugintest.Dial(t, addrs["login"])
	silent.ExpectClosed()
	// Its slot is free again.
	next := plugintest.Dial(t, addrs["login"])
	next.Expect("login: ")

	signed := plugintest.Dial(t, addrs["open"])
	signed.Expect("test@pipelette:/$ ")
	time.Sleep(500 * time.Millisecond)
	signed.Send("pwd\r")
	signed.Expect("/\r\n")

	e := plugintest.Dial(t, addrs["echo"])
	time.Sleep(500 * time.Millisecond)
	e.Send("still")
	e.Expect("still")
}
