package catalog

import (
	"reflect"
	"testing"
	"testing/fstest"
)

func TestParseAndMsg(t *testing.T) {
	c, err := Parse("t", "# comment\nhello: Hello, {name}.\nlong: first\n  second\nnl: a\\nb\n")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ got, want string }{
		{c.Msg("hello", "name", "Ada"), "Hello, Ada."},
		{c.Msg("long"), "first\nsecond"},
		{c.Msg("nl"), "a\nb"},
		{c.Msg("absent"), "absent"},
	} {
		if tc.got != tc.want {
			t.Errorf("got %q, want %q", tc.got, tc.want)
		}
	}
}

func TestParseErrors(t *testing.T) {
	for _, s := range []string{"no colon\n", "Upper: x\n", "a: 1\na: 2\n", "  orphan\n"} {
		if _, err := Parse("t", s); err == nil {
			t.Errorf("%q: no error", s)
		}
	}
}

func TestLoadMergesAndRefusesDuplicates(t *testing.T) {
	fsys := fstest.MapFS{"text/a.txt": {Data: []byte("a: 1\n")}, "text/b.txt": {Data: []byte("b: 2\n")}}
	c, err := Load(fsys, "text/*.txt")
	if err != nil || c.Msg("a")+c.Msg("b") != "12" {
		t.Fatalf("%v %q", err, c.Msg("a")+c.Msg("b"))
	}
	fsys["text/c.txt"] = &fstest.MapFile{Data: []byte("a: 3\n")}
	if _, err := Load(fsys, "text/*.txt"); err == nil {
		t.Error("duplicate key across files accepted")
	}
	if _, err := Load(fsys, "none/*.txt"); err == nil {
		t.Error("empty pattern accepted")
	}
}

func TestCheck(t *testing.T) {
	c, _ := Parse("t", "used: x\nruntime: y\nidle: z\n")
	missing, unused := c.Check([]string{`msg("used") + M("gone", "a", b)`}, "runtime")
	if !reflect.DeepEqual(missing, []string{"gone"}) || !reflect.DeepEqual(unused, []string{"idle"}) {
		t.Errorf("missing %v unused %v", missing, unused)
	}
}
