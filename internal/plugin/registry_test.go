package plugin

import (
	"strings"
	"testing"
)

func TestRegistry(t *testing.T) {
	r := NewRegistry[int]("thing")
	r.Register(Info{Name: "b", Summary: "B", Reference: "none", Maturity: Stable}, 2)
	r.Register(Info{Name: "a", Summary: "A", Specs: []Spec{{ID: "RFC 1"}}, Maturity: Experimental}, 1)
	if v, info, err := r.Lookup("a"); err != nil || v != 1 || info.Summary != "A" {
		t.Errorf("Lookup: %v %v %v", v, info, err)
	}
	_, _, err := r.Lookup("c")
	if err == nil || !strings.Contains(err.Error(), "registered: a, b") {
		t.Errorf("unknown name error: %v", err)
	}
	if names := r.Names(); len(names) != 2 || names[0] != "a" {
		t.Errorf("Names %v", names)
	}
	mustPanic(t, "duplicate", func() { r.Register(Info{Name: "a", Summary: "x", Reference: "x", Maturity: Stable}, 0) })
	mustPanic(t, "bad name", func() { r.Register(Info{Name: "Bad Name", Summary: "x", Reference: "x", Maturity: Stable}, 0) })
	mustPanic(t, "no spec", func() { r.Register(Info{Name: "x", Summary: "x", Maturity: Stable}, 0) })
	mustPanic(t, "no maturity", func() { r.Register(Info{Name: "y", Summary: "x", Reference: "x"}, 0) })
}

func mustPanic(t *testing.T, name string, f func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Errorf("%s: no panic", name)
		}
	}()
	f()
}
