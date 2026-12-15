package mpe

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Every text the sources use is in res/text, and every text there is
// used. The logon's tests are the NS/VT host's (internal/proto/hpvt,
// logon_test.go), on a real server.
func TestTexts(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var srcs []string
	extra := []string{"err.format", "warn.format"}
	errRE := regexp.MustCompile(`(Err|Warning)\((\d+)\)`)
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
			kind := "cierr."
			if m[1] == "Warning" {
				kind = "ciwarn."
			}
			extra = append(extra, kind+m[2])
		}
	}
	missing, unused := text.Check(srcs, extra...)
	if len(missing) > 0 {
		t.Errorf("texts used but not in res/text: %v", missing)
	}
	if len(unused) > 0 {
		t.Errorf("texts in res/text never used: %v", unused)
	}
	if got := Err(1441).Error(); got != "INCORRECT PASSWORD. (CIERR 1441)" {
		t.Errorf("CIERR 1441: %q", got)
	}
	if !Known(1452, true) || Known(1452, false) || Known(975, false) {
		t.Error("Known")
	}
}

func TestNames(t *testing.T) {
	for n, ok := range map[string]bool{"TEST": true, "T2": true, "2T": false, "TOOLONGNAME": false, "A-B": false, "": false} {
		if (CheckName(n) == nil) != ok {
			t.Errorf("CheckName(%q): %v", n, CheckName(n))
		}
	}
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
		if got := FileName(in); got != want {
			t.Errorf("FileName(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string][2]string{"manager.sys": {"MANAGER", "SYS"}, " Mgr.Pipeline ": {"MGR", "PIPELINE"}} {
		u, a, err := ParseName(in)
		if err != nil || u != want[0] || a != want[1] {
			t.Errorf("ParseName(%q) = %q %q %v", in, u, a, err)
		}
	}
	for _, bad := range []string{"manager", "a.b.c", ".SYS", "MGR.", "1A.SYS", "MGR.TOOLONGNAME", "M-R.SYS"} {
		if _, _, err := ParseName(bad); err == nil {
			t.Errorf("ParseName(%q) accepted", bad)
		}
	}
	for in, want := range map[string]Identity{
		"test":        {User: "TEST", Account: "PIPELINE", Group: "PUB", Home: "PUB"},
		"Mgr.Sys":     {User: "MGR", Account: "SYS", Group: "PUB", Home: "PUB"},
		"2nd-person!": {User: "NDPERSON", Account: "PIPELINE", Group: "PUB", Home: "PUB"},
		"***":         {User: "USER", Account: "PIPELINE", Group: "PUB", Home: "PUB"},
	} {
		if got := ForName(in); got != want {
			t.Errorf("ForName(%q) = %+v", in, got)
		}
	}
}

// A host account: USER.ACCOUNT and its attributes, as stored.
func TestCheckAccount(t *testing.T) {
	for _, tc := range []struct {
		name, attrs, wantName, wantAttrs string
	}{
		{"test.pipeline", ``, "TEST.PIPELINE", ``},
		{"MGR.SYS", `{"home_group":"pub"}`, "MGR.SYS", ``},
		{"MGR.SYS", `{"home_group":"big"}`, "MGR.SYS", `{"home_group":"BIG"}`},
		{"MGR.SYS", `{"account_password":"h"}`, "MGR.SYS", `{"account_password":"h"}`},
	} {
		n, a, err := CheckAccount(tc.name, json.RawMessage(tc.attrs))
		if err != nil || n != tc.wantName || string(a) != tc.wantAttrs {
			t.Errorf("CheckAccount(%q, %s) = %q %s %v", tc.name, tc.attrs, n, a, err)
		}
	}
	for _, tc := range [][2]string{{"test", ``}, {"MGR.SYS", `{"home_group":"1X"}`}, {"MGR.SYS", `{"other":1}`}, {"MGR.SYS", `{"home_group":3}`}} {
		if _, _, err := CheckAccount(tc[0], json.RawMessage(tc[1])); err == nil {
			t.Errorf("CheckAccount(%q, %s) accepted", tc[0], tc[1])
		}
	}
}

// The log never shows a password of a HELLO.
func TestRedact(t *testing.T) {
	for in, want := range map[string]string{
		"S1,MGR/upw.SYS/apw,GRP/gpw;TERM=10": "S1,MGR/***.SYS/***,GRP/***;TERM=10",
		"MGR.SYS":                            "MGR.SYS",
	} {
		if got := redact(in); got != want {
			t.Errorf("redact(%q) = %q", in, got)
		}
	}
}
