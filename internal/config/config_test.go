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

func TestParseDefaults(t *testing.T) {
	src := `{"version":1,
	  "users":[{"name":"test","password":"` + hash(t) + `"},{"name":"guest","guest":true}],
	  "listeners":[{"proto":"raw","addr":":5000","options":{"echo":true}}]}`
	c, err := Parse(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	l := c.Listeners[0]
	if l.Transport != "tcp" || l.Name != "raw@:5000" || l.MaxConns != DefaultMaxConns || l.Term.Default != DefaultTerm {
		t.Errorf("defaults not applied: %+v", l)
	}
	if c.Files.QuotaBytes != DefaultQuota {
		t.Errorf("quota default: %d", c.Files.QuotaBytes)
	}
	var opts struct{ Echo bool }
	if err := Decode(l.Options, &opts); err != nil || !opts.Echo {
		t.Errorf("Decode options: %v %+v", err, opts)
	}
}

func TestParseErrors(t *testing.T) {
	h := hash(t)
	cases := map[string]string{
		"unknown field":   `{"version":1,"listeners":[{"proto":"raw","addr":":1"}],"bogus":1}`,
		"version":         `{"version":2,"listeners":[{"proto":"raw","addr":":1"}]}`,
		"no listeners":    `{"version":1}`,
		"clear password":  `{"version":1,"users":[{"name":"a","password":"secret"}],"listeners":[{"proto":"raw","addr":":1"}]}`,
		"guest+password":  `{"version":1,"users":[{"name":"a","guest":true,"password":"` + h + `"}],"listeners":[{"proto":"raw","addr":":1"}]}`,
		"no credential":   `{"version":1,"users":[{"name":"a"}],"listeners":[{"proto":"raw","addr":":1"}]}`,
		"duplicate user":  `{"version":1,"users":[{"name":"a","guest":true},{"name":"a","guest":true}],"listeners":[{"proto":"raw","addr":":1"}]}`,
		"duplicate name":  `{"version":1,"listeners":[{"proto":"raw","addr":":1"},{"proto":"raw","addr":":1"}]}`,
		"missing proto":   `{"version":1,"listeners":[{"addr":":1"}]}`,
		"options array":   `{"version":1,"listeners":[{"proto":"raw","addr":":1","options":[1]}]}`,
		"bad level":       `{"version":1,"log":{"level":"loud"},"listeners":[{"proto":"raw","addr":":1"}]}`,
		"trailing object": `{"version":1,"listeners":[{"proto":"raw","addr":":1"}]} {}`,
	}
	for name, src := range cases {
		if _, err := Parse(strings.NewReader(src)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestDecodeStrict(t *testing.T) {
	var v struct{ A int }
	if err := Decode([]byte(`{"B":1}`), &v); err == nil {
		t.Error("unknown option accepted")
	}
	v.A = 7
	if err := Decode(nil, &v); err != nil || v.A != 7 {
		t.Error("empty options changed the defaults")
	}
}
