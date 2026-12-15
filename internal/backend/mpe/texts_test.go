package mpe

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/nebuloss/pipelette/internal/cli"
	"github.com/nebuloss/pipelette/internal/termio"
)

// Every text the sources use is in res/text, and every text there is
// used.
func TestTexts(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var srcs []string
	extra := []string{"err.format", "warn.format"}
	errRE := regexp.MustCompile(`ci(Err|Warn)\((\d+)`)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		srcs = append(srcs, string(b))
		for _, m := range errRE.FindAllStringSubmatch(string(b), -1) {
			extra = append(extra, "ci"+strings.ToLower(m[1])+"."+m[2])
		}
	}
	// Built at run time: SETVAR's type errors, the read tests, the
	// reasons, HELP's texts.
	extra = append(extra, "cierr.8137", "cierr.8138", "cierr.8139")
	for _, rt := range readTests {
		extra = append(extra, rt.textKey("title"), rt.textKey("prompt"))
	}
	for r := termio.ReasonCR; r <= termio.ReasonEOF; r++ {
		extra = append(extra, reasonKey(r))
	}
	extra = append(extra, cli.HelpKeys("cmd.", commands.Names()...)...)
	extra = append(extra, cli.HelpKeys("cmd.", programNames()...)...)
	missing, unused := text.Check(srcs, extra...)
	if len(missing) > 0 {
		t.Errorf("texts used but not in res/text: %v", missing)
	}
	if len(unused) > 0 {
		t.Errorf("texts in res/text never used: %v", unused)
	}
}

func TestNames(t *testing.T) {
	for in, want := range map[string]string{
		"README.txt":            "README",
		"lines.txt":             "LINES",
		"long-name.txt":         "LONGNAME",
		"one-byte":              "ONEBYTE",
		"2fast":                 "FAST",
		"averyverylongname.txt": "AVERYVER",
		"it's.txt":              "",
		"spaces in":             "",
	} {
		if got := mpeName(in); got != want {
			t.Errorf("mpeName(%q) = %q, want %q", in, got, want)
		}
	}
	for _, tc := range []struct {
		pat, name string
		ok        bool
	}{
		{"@", "README", true},
		{"R@", "README", true},
		{"@E", "README", true},
		{"L@S", "LINES", true},
		{"F#", "F1", true},
		{"F#", "FA", false},
		{"???", "ABC", true},
		{"???", "ABCD", false},
		{"README", "README", true},
		{"READ", "README", false},
	} {
		if got := wildcard(tc.pat, tc.name); got != tc.ok {
			t.Errorf("wildcard(%q, %q) = %v", tc.pat, tc.name, got)
		}
	}
	for n, ok := range map[string]bool{"TEST": true, "T2": true, "2T": false, "TOOLONGNAME": false, "A-B": false, "": false} {
		if (checkName(n) == nil) != ok {
			t.Errorf("checkName(%q): %v", n, checkName(n))
		}
	}
}

func TestExpand(t *testing.T) {
	v := &vars{user: map[string]value{"X": intVal(5), "S": strVal("hi")}, set: map[string]value{}}
	for in, want := range map[string]string{
		"ECHO !X and !s":  "ECHO 5 and hi",
		"ECHO !!X":        "ECHO !X",
		"ECHO a ! b":      "ECHO a ! b",
		"no substitution": "no substitution",
	} {
		got, err := v.expand(in)
		if err != nil || got != want {
			t.Errorf("expand(%q) = %q %v", in, got, err)
		}
	}
	if _, err := v.expand("ECHO !NOPE"); err == nil {
		t.Error("unknown variable expanded")
	}
	for in, want := range map[string]value{
		`"a ""b"""`: strVal(`a "b"`),
		"'x'":       strVal("x"),
		"%17":       intVal(15),
		"$1F":       intVal(31),
		"-3":        intVal(-3),
		"true":      boolVal(true),
		"S":         strVal("hi"),
	} {
		got, err := v.eval(in)
		if err != nil || got != want {
			t.Errorf("eval(%q) = %+v %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "1+", "NOPE"} {
		if _, err := v.eval(bad); err == nil {
			t.Errorf("eval(%q) accepted", bad)
		}
	}
}
