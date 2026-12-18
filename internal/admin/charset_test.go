package admin_test

import (
	"fmt"
	"testing"

	"github.com/nebuloss/pipelette/internal/plugintest"
)

// A server's character set and an account's own: stored by the names
// people type, shown by id; an unknown one refused; the catalog lists
// the sets with their groups; the sets have no switch; a live session
// says its set.
func TestCharsetSettings(t *testing.T) {
	c, _ := setup(t)
	c.login()
	addr := freeAddr(t)
	var l struct {
		ID      int64  `json:"id"`
		Charset string `json:"charset"`
	}
	if st := c.do("POST", "/api/listeners", map[string]any{"name": "r", "enabled": true, "proto": "raw", "addr": addr, "charset": "Latin1"}, &l); st != 201 {
		t.Fatalf("create: %d", st)
	}
	if l.Charset != "iso-8859-1" {
		t.Errorf("stored %q", l.Charset)
	}
	if st := c.do("POST", "/api/listeners", map[string]any{"name": "x", "proto": "raw", "addr": freeAddr(t), "charset": "EBCDIC"}, nil); st != 400 {
		t.Errorf("unknown set: %d", st)
	}
	var a struct {
		ID      int64  `json:"id"`
		Charset string `json:"charset"`
	}
	if st := c.do("POST", fmt.Sprintf("/api/listeners/%d/accounts", l.ID), map[string]any{"name": "a", "password": "pw-a", "charset": "CP437"}, &a); st != 201 || a.Charset != "cp437" {
		t.Fatalf("account: %d %q", st, a.Charset)
	}
	if st := c.do("PUT", fmt.Sprintf("/api/accounts/%d", a.ID), map[string]any{"charset": "koi8r"}, &a); st != 200 || a.Charset != "koi8-r" {
		t.Errorf("change: %d %q", st, a.Charset)
	}
	if st := c.do("PUT", "/api/extensions/charset/utf-8", map[string]bool{"on": false}, nil); st != 400 {
		t.Errorf("charset switched off: %d", st)
	}
	var cat []struct {
		Kind       string `json:"kind"`
		Extensions []struct {
			Name    string `json:"name"`
			Charset *struct {
				Name  string `json:"name"`
				Group string `json:"group"`
			} `json:"charset"`
		} `json:"extensions"`
		Groups []struct {
			ID string `json:"id"`
		} `json:"charset_groups"`
	}
	c.do("GET", "/api/catalog", nil, &cat)
	found := false
	for _, k := range cat {
		if k.Kind != "charset" {
			continue
		}
		for _, e := range k.Extensions {
			if e.Name == "hp-roman8" && e.Charset != nil && e.Charset.Name == "HP ROMAN8" {
				found = len(k.Groups) > 0
			}
		}
	}
	if !found {
		t.Error("the catalog has no HP ROMAN8 under a charset group")
	}

	conn := plugintest.Dial(t, addr)
	defer conn.Close()
	conn.Expect("login: ")
	conn.Send("a\r\npw-a\r\n")
	conn.Expect("$ ")
	var sessions []struct {
		Charset string `json:"charset"`
	}
	c.do("GET", fmt.Sprintf("/api/listeners/%d/sessions", l.ID), nil, &sessions)
	if len(sessions) != 1 || sessions[0].Charset != "koi8-r" {
		t.Errorf("sessions %+v", sessions)
	}
}
