package config

import (
	"strings"
	"testing"

	"github.com/nebuloss/pipelette/internal/secret"
)

func hash(t *testing.T) string {
	t.Helper()
	h, err := secret.HashIterations("pw", 10)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestEmptyIsDefaults(t *testing.T) {
	c, err := Parse(strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	if c.StateDir != DefaultStateDir || c.Files.QuotaBytes != DefaultQuota || c.Admin.SessionHours != DefaultSessionHours || c.Admin.Listen != "" {
		t.Errorf("defaults: %+v", c)
	}
}

func TestParse(t *testing.T) {
	src := "# comment\nstate_dir: /tmp/p\nlog:\n  level: debug\nadmin:\n  listen: \"127.0.0.1:8080\"\n  password: \"" + hash(t) + "\"\nfiles:\n  quota_bytes: 1024\n"
	c, err := Parse(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	if c.StateDir != "/tmp/p" || c.Log.Level != "debug" || c.Admin.Listen != "127.0.0.1:8080" || c.Files.QuotaBytes != 1024 {
		t.Errorf("parsed: %+v", c)
	}
}

func TestParseErrors(t *testing.T) {
	h := hash(t)
	cases := map[string]string{
		"unknown field":     "bogus: 1\n",
		"unknown nested":    "admin:\n  user: x\n",
		"level":             "log:\n  level: loud\n",
		"format":            "log:\n  format: xml\n",
		"quota":             "files:\n  quota_bytes: -1\n",
		"listen":            "admin:\n  listen: nope\n  password: \"" + h + "\"\n",
		"no password":       "admin:\n  listen: \"127.0.0.1:8080\"\n",
		"clear password":    "admin:\n  listen: \"127.0.0.1:8080\"\n  password: secret\n",
		"two documents":     "log: {}\n---\nlog: {}\n",
		"wrong type":        "files:\n  quota_bytes: lots\n",
		"negative sessions": "admin:\n  session_hours: -1\n",
	}
	for name, src := range cases {
		if _, err := Parse(strings.NewReader(src)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
