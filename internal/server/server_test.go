package server_test

import (
	"strings"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/model"
	_ "github.com/nebuloss/pipelette/internal/plugins"
	"github.com/nebuloss/pipelette/internal/plugintest"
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

func TestUserBackendAndListenerOverride(t *testing.T) {
	f := false
	addrs := plugintest.Start(t,
		model.Listener{Name: "user", Proto: "raw", Options: plugintest.Options(t, map[string]any{"login": f, "user": plugintest.EchoUser})},
		model.Listener{Name: "forced", Proto: "raw", Backend: "shell", Options: plugintest.Options(t, map[string]any{"login": f, "user": plugintest.EchoUser})},
	)
	c := plugintest.Dial(t, addrs["user"])
	c.Send("ping")
	c.Expect("ping")
	d := plugintest.Dial(t, addrs["forced"])
	d.Expect("echo@pipelette:/$ ")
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
	f := false
	a, err := srv.Open(model.Listener{Name: "r", Proto: "raw", Addr: "127.0.0.1:0",
		Options: plugintest.Options(t, map[string]any{"login": f, "user": plugintest.EchoUser})})
	if err != nil {
		t.Fatal(err)
	}
	c := plugintest.Dial(t, a.String())
	c.Send("ping")
	c.Expect("ping")
	c.Close()
	// The account is removed: the listener refuses until it is changed.
	if err := srv.SetAccounts(plugintest.Users(t)[:2]); err != nil {
		t.Fatal(err)
	}
	d := plugintest.Dial(t, a.String())
	d.ExpectClosed()
	if err := srv.SetAccounts([]model.Account{{Name: "x", Backend: "no-such-backend"}}); err == nil {
		t.Error("unknown backend accepted")
	}
}
