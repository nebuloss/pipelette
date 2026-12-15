package raw_test

import (
	"strings"
	"testing"

	"github.com/nebuloss/pipelette/internal/model"
	_ "github.com/nebuloss/pipelette/internal/plugins"
	"github.com/nebuloss/pipelette/internal/plugintest"
	"github.com/nebuloss/pipelette/internal/proto/raw"
)

func TestLoginAndShell(t *testing.T) {
	addr := plugintest.Start(t, model.Listener{Proto: "raw", Options: plugintest.Options(t, raw.Options{Banner: "hi\n"})})["raw"]
	c := plugintest.Dial(t, addr)
	c.Expect("hi\r\nlogin: ")
	c.Send("test\r\n")
	// The server does not echo by default: the raw client echoes.
	if got := c.Expect("Password: "); strings.Contains(got, "test") {
		t.Errorf("server echoed the name: %q", got)
	}
	c.Send(plugintest.Password + "\r\n")
	c.Expect("test@pipelette:/$ ")
	c.Send("echo one two\r\n")
	c.Expect("one two\r\n")
	// A bare LF ends a line too (netcat).
	c.Send("whoami\n")
	c.Expect("test\r\n")
	c.Send("exit\r\n")
	c.ExpectClosed()
}

// An account without a password: login: and no Password:, as login(1)
// for an empty password.
func TestLoginNoPassword(t *testing.T) {
	addr := plugintest.Start(t, model.Listener{Proto: "raw", Options: plugintest.Options(t, raw.Options{Echo: true})})["raw"]
	c := plugintest.Dial(t, addr)
	c.Expect("login: ")
	c.Send(plugintest.Guest + "\r\n")
	if got := c.Expect("guest@pipelette:/$ "); strings.Contains(got, "Password") {
		t.Errorf("a password asked: %q", got)
	}
}

func TestBadPassword(t *testing.T) {
	addr := plugintest.Start(t, model.Listener{Proto: "raw"})["raw"]
	c := plugintest.Dial(t, addr)
	c.Expect("login: ")
	c.Send("test\r\nwrong\r\n")
	c.Expect("Login incorrect")
}

func TestNoLoginEcho(t *testing.T) {
	f := false
	addr := plugintest.Start(t, model.Listener{
		Proto:   "raw",
		Backend: "echo",
		Options: plugintest.Options(t, raw.Options{Login: &f, Account: plugintest.Guest}),
	})["raw"]
	c := plugintest.Dial(t, addr)
	// Typeahead before the backend switches to raw mode is still line
	// processed, as on a real tty: synchronise first.
	c.Send("x")
	c.Expect("x")
	// Raw mode: exact bytes back, CR LF included.
	c.Send("a\r\nb\x1b[A")
	c.Expect("a\r\nb\x1b[A")
}

func TestServerEchoOption(t *testing.T) {
	addr := plugintest.Start(t, model.Listener{Proto: "raw", Options: plugintest.Options(t, raw.Options{Echo: true})})["raw"]
	c := plugintest.Dial(t, addr)
	c.Expect("login: ")
	c.Send("test\r\n")
	c.Expect("test\r\nPassword: ")
}

func TestOptionErrors(t *testing.T) {
	f := false
	cases := []any{
		map[string]any{"bogus": 1},
		raw.Options{Account: plugintest.User}, // an account without login: false
		raw.Options{Login: new(bool)},         // login off without an account
	}
	for _, o := range cases {
		cfg := model.Listener{Proto: "raw", Addr: "127.0.0.1:0", Options: plugintest.Options(t, o)}
		if err := plugintest.Prepare(t, cfg); err == nil {
			t.Errorf("options %+v accepted", o)
		}
	}
	// Whether the server has the account is the admin's check.
	for _, o := range []raw.Options{{Login: &f, Account: plugintest.User}, {Login: &f, Account: "nobody"}} {
		cfg := model.Listener{Proto: "raw", Addr: "127.0.0.1:0", Options: plugintest.Options(t, o)}
		if err := plugintest.Prepare(t, cfg); err != nil {
			t.Errorf("options %+v: %v", o, err)
		}
	}
}
