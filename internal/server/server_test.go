package server_test

import (
	"strings"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/config"
	_ "github.com/nebuloss/pipelette/internal/plugins"
	"github.com/nebuloss/pipelette/internal/plugintest"
)

func TestUnknownExtensions(t *testing.T) {
	cases := map[string]config.Listener{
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
	addr := plugintest.Start(t, config.Listener{Proto: "echo", MaxConns: 1})["echo"]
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
		config.Listener{Name: "user", Proto: "raw", Options: plugintest.Options(t, map[string]any{"login": f, "user": plugintest.EchoUser})},
		config.Listener{Name: "forced", Proto: "raw", Backend: "shell", Options: plugintest.Options(t, map[string]any{"login": f, "user": plugintest.EchoUser})},
	)
	c := plugintest.Dial(t, addrs["user"])
	c.Send("ping")
	c.Expect("ping")
	d := plugintest.Dial(t, addrs["forced"])
	d.Expect("echo@pipelette:/$ ")
}
