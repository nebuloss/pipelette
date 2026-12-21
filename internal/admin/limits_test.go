package admin_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/plugintest"
)

type limitsView struct {
	MaxConns int `json:"max_conns"`
	Conns    int `json:"conns"`
}

type apiError struct {
	Error struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

// The global limit reads 256 on a new database, takes 1 to 100000, is
// refused otherwise, and is what the overview says.
func TestLimits(t *testing.T) {
	c, ctl := setup(t)
	c.login()
	var l limitsView
	if st := c.do("GET", "/api/limits", nil, &l); st != 200 || l.MaxConns != 256 {
		t.Fatalf("get: %d %+v", st, l)
	}
	for _, bad := range []any{map[string]int{"max_conns": 0}, map[string]int{"max_conns": 100001}, map[string]int{"max_conns": -3}, map[string]any{}, map[string]string{"max_conns": "10"}} {
		var e apiError
		if st := c.do("PUT", "/api/limits", bad, &e); st != 400 {
			t.Errorf("%v: %d %+v", bad, st, e)
		}
	}
	for _, n := range []int{1, 100000, 40} {
		if st := c.do("PUT", "/api/limits", map[string]int{"max_conns": n}, &l); st != 200 || l.MaxConns != n {
			t.Errorf("set %d: %d %+v", n, st, l)
		}
	}
	var o struct {
		MaxConns int `json:"max_conns"`
	}
	if c.do("GET", "/api/overview", nil, &o); o.MaxConns != 40 {
		t.Errorf("overview max_conns %d", o.MaxConns)
	}
	if got := ctl.Limits(); got.MaxConns != 40 {
		t.Errorf("control: %+v", got)
	}
}

// An admin terminal counts against the global limit: with the one
// connection allowed taken by a client, the terminal is refused saying
// which limit; raised, it opens.
func TestTerminalRespectsTheGlobalLimit(t *testing.T) {
	c, _ := setup(t)
	c.login()
	addr := freeAddr(t)
	var v listenerView
	c.do("POST", "/api/listeners", map[string]any{"name": "r", "enabled": true, "proto": "raw", "addr": addr}, &v)
	if v.State != "running" {
		t.Fatalf("%+v", v)
	}
	if st := c.do("PUT", "/api/limits", map[string]int{"max_conns": 1}, nil); st != 200 {
		t.Fatalf("set: %d", st)
	}
	held := plugintest.Dial(t, addr)
	held.Expect("login: ")
	var l limitsView
	if c.do("GET", "/api/limits", nil, &l); l.Conns != 1 {
		t.Errorf("open: %+v", l)
	}
	var e apiError
	if st := c.do("POST", fmt.Sprintf("/api/listeners/%d/terminals", v.ID), map[string]any{}, &e); st != 409 || !strings.Contains(e.Error.Message, "all servers together") {
		t.Errorf("terminal over the global limit: %d %+v", st, e)
	}
	c.do("PUT", "/api/limits", map[string]int{"max_conns": 2}, nil)
	if _, err := c.terminal(v.ID, c.base); err != nil {
		t.Errorf("terminal after raising the limit: %v", err)
	}
	time.Sleep(50 * time.Millisecond)
	if c.do("GET", "/api/limits", nil, &l); l.Conns != 2 {
		t.Errorf("open: %+v", l)
	}
}
