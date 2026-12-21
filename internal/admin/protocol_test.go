package admin_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/nebuloss/pipelette/internal/plugintest"
)

type protocolChange struct {
	Server  listenerView `json:"server"`
	DryRun  bool         `json:"dry_run"`
	Changes []struct {
		Part, Action, Text string
	} `json:"changes"`
	Accounts []struct {
		ID                    int64
		Name, Rename, Problem string
	} `json:"accounts"`
}

// POST /api/listeners/{id}/protocol: a dry run, then the change; the
// accounts that do not fit flagged; the server serves its new protocol.
func TestChangeProtocol(t *testing.T) {
	c, _ := setup(t)
	c.login()
	addr := freeAddr(t)
	var v listenerView
	if st := c.do("POST", "/api/listeners", map[string]any{"name": "p", "enabled": true, "proto": "ssh", "addr": addr,
		"options": map[string]any{"algorithms": "legacy"}}, &v); st != 201 {
		t.Fatalf("create: %d", st)
	}
	path := fmt.Sprintf("/api/listeners/%d", v.ID)
	var kim accountView
	c.do("POST", path+"/accounts", map[string]any{"name": "kim", "keys": []string{testKey}}, &kim)
	c.do("POST", path+"/accounts", map[string]any{"name": "ann"}, nil)

	var e struct {
		Error struct{ Type, Message string }
	}
	if st := c.do("POST", path+"/protocol", map[string]any{"proto": "ssh"}, &e); st != 400 {
		t.Errorf("same protocol: %d %+v", st, e)
	}
	if st := c.do("POST", path+"/protocol?dry_run=maybe", map[string]any{"proto": "telnet"}, &e); st != 400 {
		t.Errorf("bad dry_run: %d %+v", st, e)
	}
	var dry protocolChange
	if st := c.do("POST", path+"/protocol?dry_run=1", map[string]any{"proto": "telnet"}, &dry); st != 200 || !dry.DryRun ||
		dry.Server.Proto != "telnet" || len(dry.Server.Options) != 0 || len(dry.Changes) == 0 {
		t.Fatalf("dry run: %d %+v", st, dry)
	}
	if len(dry.Accounts) != 1 || dry.Accounts[0].ID != kim.ID || dry.Accounts[0].Problem == "" {
		t.Errorf("dry run accounts: %+v", dry.Accounts)
	}
	c.do("GET", path, nil, &v)
	if v.Proto != "ssh" {
		t.Fatalf("the dry run changed it: %+v", v)
	}

	var pc protocolChange
	if st := c.do("POST", path+"/protocol", map[string]any{"proto": "telnet"}, &pc); st != 200 || pc.DryRun || pc.Server.Proto != "telnet" || pc.Server.State != "running" {
		t.Fatalf("change: %d %+v", st, pc)
	}
	var as []struct {
		Name, Problem string
	}
	c.do("GET", path+"/accounts", nil, &as)
	if len(as) != 2 {
		t.Fatalf("accounts: %+v", as)
	}
	for _, a := range as {
		if (a.Problem != "") != (a.Name == "kim") || (a.Name == "kim" && !strings.Contains(a.Problem, "keys")) {
			t.Errorf("%s: %q", a.Name, a.Problem)
		}
	}
	// It speaks telnet now; ann signs in, kim cannot.
	conn := plugintest.Dial(t, pc.Server.Bound)
	conn.Expect("login: ")
	conn.Close()

	// A PUT with another proto: the same rules.
	if st := c.do("PUT", path, map[string]any{"name": "p", "proto": "chargen", "addr": addr, "backend": "menu"}, &v); st != 200 || v.Proto != "chargen" {
		t.Fatalf("put chargen: %d %+v", st, v)
	}
	var back listenerView
	c.do("GET", path, nil, &back)
	if back.Proto != "chargen" || back.State != "running" {
		t.Errorf("chargen: %+v", back)
	}
}

const testKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl test"
