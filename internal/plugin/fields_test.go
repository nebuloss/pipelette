package plugin

import (
	"strings"
	"testing"
)

// A choice field may describe each choice: one entry per choice, in its
// order, each with a title and a line.
func TestMustFieldsChoiceInfo(t *testing.T) {
	ok := `[{"name":"auth","label":"Sign in","type":"choice","choices":["none","password"],
		"choice_info":[{"value":"none","title":"Anyone","help":"No sign-in."},
		               {"value":"password","title":"Accounts","help":"A name and a password."}]}]`
	fs := MustFields([]byte(ok))
	if len(fs[0].ChoiceInfo) != 2 || fs[0].ChoiceInfo[1].Title != "Accounts" {
		t.Fatalf("choice_info %+v", fs[0].ChoiceInfo)
	}
	bad := map[string]string{
		"missing one": `[{"name":"a","label":"A","type":"choice","choices":["x","y"],
			"choice_info":[{"value":"x","title":"X","help":"x"}]}]`,
		"wrong order": `[{"name":"a","label":"A","type":"choice","choices":["x","y"],
			"choice_info":[{"value":"y","title":"Y","help":"y"},{"value":"x","title":"X","help":"x"}]}]`,
		"no title": `[{"name":"a","label":"A","type":"choice","choices":["x"],
			"choice_info":[{"value":"x","title":"","help":"x"}]}]`,
		"not a choice": `[{"name":"a","label":"A","type":"string",
			"choice_info":[{"value":"x","title":"X","help":"x"}]}]`,
	}
	for name, src := range bad {
		mustPanic(t, name, func() { MustFields([]byte(src)) })
	}
}

// unused_if names one of the protocol's choice or bool options, with a
// value it can take.
func TestAccountUnusedIf(t *testing.T) {
	opts := MustFields([]byte(`[{"name":"auth","label":"Sign in","type":"choice","choices":["none","password"]},
		{"name":"login","label":"Login","type":"bool"},{"name":"banner","label":"Banner","type":"string"}]`))
	info := func(unused map[string]any) Info {
		return Info{Name: "x", Summary: "X", Reference: "x", Maturity: Stable, Options: opts,
			Auth:    []AuthMethod{AuthPassword},
			Account: &AccountForm{Name: AccountName{Label: "Name"}, Password: AccountPassword{Label: "Password", None: "none"}, UnusedIf: unused},
			Server:  &ServerMeta{Title: "X", Group: ServeTerminal, Port: 23}}
	}
	for _, good := range []map[string]any{nil, {"auth": "none"}, {"login": false}} {
		if err := Protocols.Check(info(good)); err != nil {
			t.Errorf("%v refused: %v", good, err)
		}
	}
	for _, bad := range []map[string]any{{"nope": "none"}, {"auth": "open"}, {"login": "no"}, {"banner": "x"}} {
		if err := Protocols.Check(info(bad)); err == nil || !strings.Contains(err.Error(), "unused_if") {
			t.Errorf("%v: %v", bad, err)
		}
	}
}

// A proxy protocol says how a client is set to use it; only a proxy does.
func TestServerMetaProxy(t *testing.T) {
	p := ServerMeta{Title: "SOCKS proxy", Group: ServeProxy, Port: 1080, Proxy: &ProxyMeta{ClientType: "SOCKS 5"}}
	if err := p.Validate(); err != nil {
		t.Fatalf("proxy refused: %v", err)
	}
	noProxy := p
	noProxy.Proxy = nil
	notGroup := p
	notGroup.Group = ServeTerminal
	noType := p
	noType.Proxy = &ProxyMeta{}
	for name, m := range map[string]ServerMeta{"proxy group without proxy": noProxy, "proxy outside the group": notGroup, "no client type": noType} {
		if m.Validate() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	m := MustProxyMeta([]byte(`{"client_type":"HTTP","note":"tunnels only"}`))
	if m.ClientType != "HTTP" || m.Note != "tunnels only" {
		t.Errorf("parsed %+v", m)
	}
	for _, src := range []string{`{}`, `{"client_type":"HTTP","extra":1}`, `not json`} {
		mustPanic(t, src, func() { MustProxyMeta([]byte(src)) })
	}
}

// Sections group consecutive fields; a short name is short.
func TestMustFieldsSections(t *testing.T) {
	fs := MustFields([]byte(`[{"name":"a","label":"A","type":"bool"},
		{"name":"b","label":"B","type":"bool","section":"Keys","short":"Bee"},
		{"name":"c","label":"C","type":"bool","section":"Keys"},
		{"name":"d","label":"D","type":"bool","section":"Formats"}]`))
	if fs[1].Section != "Keys" || fs[1].Short != "Bee" || fs[3].Section != "Formats" {
		t.Fatalf("fields %+v", fs)
	}
	bad := map[string]string{
		"section again": `[{"name":"a","label":"A","type":"bool","section":"Keys"},
			{"name":"b","label":"B","type":"bool","section":"Formats"},
			{"name":"c","label":"C","type":"bool","section":"Keys"}]`,
		"unnamed after a section": `[{"name":"a","label":"A","type":"bool","section":"Keys"},
			{"name":"b","label":"B","type":"bool"}]`,
		"advanced in a section": `[{"name":"a","label":"A","type":"bool","advanced":true,"section":"Keys"}]`,
		"short too long":        `[{"name":"a","label":"A","type":"bool","short":"a name far too long for a card"}]`,
	}
	for name, src := range bad {
		mustPanic(t, name, func() { MustFields([]byte(src)) })
	}
}
