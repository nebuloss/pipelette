package plugin

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestServerMetaValidate(t *testing.T) {
	ok := ServerMeta{Title: "HP NS/VT", Group: ServeTerminal, Port: 1570, Emulation: true, Term: "hp2392"}
	if err := ok.Validate(); err != nil {
		t.Fatalf("valid metadata refused: %v", err)
	}
	bad := map[string]func(m *ServerMeta){
		"no title":          func(m *ServerMeta) { m.Title = " " },
		"group":             func(m *ServerMeta) { m.Group = "games" },
		"no group":          func(m *ServerMeta) { m.Group = "" },
		"port 0":            func(m *ServerMeta) { m.Port = 0 },
		"port high":         func(m *ServerMeta) { m.Port = 65536 },
		"term":              func(m *ServerMeta) { m.Term = "HP 2392" },
		"term, no sessions": func(m *ServerMeta) { m.Emulation = false },
		"reports, no sessions": func(m *ServerMeta) {
			m.Term, m.Emulation, m.ReportsTerm = "", false, true
		},
		"terminal, no sessions": func(m *ServerMeta) {
			m.Term, m.Emulation, m.Terminal = "", false, true
		},
		"hint, no terminal": func(m *ServerMeta) { m.TerminalHint = "keys" },
	}
	for name, f := range bad {
		m := ok
		f(&m)
		if m.Validate() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestServerGroups(t *testing.T) {
	seen := map[ServerGroup]bool{}
	for _, g := range ServerGroups {
		if seen[g.ID] || g.Title == "" || g.Summary == "" {
			t.Errorf("group %+v: duplicate or incomplete", g)
		}
		seen[g.ID] = true
	}
	want := []ServerGroup{ServeTerminal, ServeFile, ServeProxy, ServeService}
	if len(ServerGroups) != len(want) {
		t.Fatalf("groups %+v", ServerGroups)
	}
	for i, g := range want {
		if ServerGroups[i].ID != g {
			t.Errorf("group %d is %q, want %q", i, ServerGroups[i].ID, g)
		}
	}
}

// The protocols' registry refuses a protocol without server metadata, or
// with invalid metadata.
func TestProtocolsRequireServer(t *testing.T) {
	info := Info{Name: "x", Summary: "X", Reference: "x", Maturity: Stable}
	if err := Protocols.Check(info); err == nil || !strings.Contains(err.Error(), "server metadata") {
		t.Errorf("protocol without metadata: %v", err)
	}
	info.Server = &ServerMeta{Title: "X", Group: ServeService, Port: 7}
	if err := Protocols.Check(info); err != nil {
		t.Errorf("protocol with metadata: %v", err)
	}
	info.Server.Port = -1
	if err := Protocols.Check(info); err == nil {
		t.Error("invalid metadata accepted")
	}
}

// The JSON the admin UI reads.
func TestServerMetaJSON(t *testing.T) {
	b, err := json.Marshal(Info{Name: "telnet", Server: &ServerMeta{Title: "Telnet", Group: ServeTerminal, Port: 2323, Emulation: true, ReportsTerm: true}})
	if err != nil {
		t.Fatal(err)
	}
	want := `"server":{"title":"Telnet","group":"terminal","port":2323,"emulation":true,"reports_term":true}`
	if !strings.Contains(string(b), want) {
		t.Errorf("JSON %s, want %s", b, want)
	}
}
