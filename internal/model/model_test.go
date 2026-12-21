package model

import (
	"strings"
	"testing"
)

func TestAddrsNormalize(t *testing.T) {
	for _, tc := range []struct {
		name        string
		in          Listener
		addr, addrs string
	}{
		{"addr alone", Listener{Addr: " :2323 "}, ":2323", ":2323"},
		{"addrs alone", Listener{Addrs: []string{":2323", " 127.0.0.1:23", ""}}, ":2323", ":2323,127.0.0.1:23"},
		{"both agree", Listener{Addr: ":1", Addrs: []string{":1", ":2"}}, ":1", ":1,:2"},
		{"neither", Listener{}, "", ""},
	} {
		l := tc.in
		l.Normalize()
		if l.Addr != tc.addr || strings.Join(l.Addrs, ",") != tc.addrs {
			t.Errorf("%s: addr %q addrs %q", tc.name, l.Addr, l.Addrs)
		}
	}
}

func TestAddrsValidate(t *testing.T) {
	for _, tc := range []struct {
		addrs []string
		addr  string
		err   string // "" for valid
	}{
		{[]string{":2323"}, "", ""},
		{[]string{":2323", "127.0.0.1:23"}, "", ""},
		{[]string{"10.0.0.1:2323", "10.0.0.2:2323"}, "", ""},
		{[]string{":0", ":0"}, "", ""}, // the system picks two ports
		{[]string{":2323", "127.0.0.1:2323"}, "", "overlap"},
		{[]string{"localhost:23", "[::1]:23"}, "", "overlap"},
		{[]string{":23", ":23"}, "", "overlap"},
		{[]string{":2323", "nope"}, "", "missing port"},
		{[]string{":70000"}, "", "0 to 65535"},
		{nil, "", "addr is required"},
		{[]string{":1", ":2"}, ":2", "not the first"},
	} {
		l := Listener{Name: "x", Proto: "raw", Addrs: tc.addrs, Addr: tc.addr, Charset: DefaultCharset}
		l.Normalize()
		err := l.Validate()
		switch {
		case tc.err == "" && err != nil:
			t.Errorf("%q: %v", tc.addrs, err)
		case tc.err != "" && (err == nil || !strings.Contains(err.Error(), tc.err)):
			t.Errorf("%q: %v, want %q", tc.addrs, err, tc.err)
		}
	}
}

func TestHostsOverlap(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"", "127.0.0.1", true},
		{"0.0.0.0", "10.0.0.1", true},
		{"::", "::1", true},
		{"[::]", "::1", true},
		{"127.0.0.1", "127.0.0.1", true},
		{"127.0.0.1", "127.0.0.2", false},
		{"localhost", "127.0.0.1", true},
		{"localhost", "::1", true},
		{"::1", "0:0:0:0:0:0:0:1", true},
		{"10.0.0.1", "10.0.0.2", false},
		{"pipelette.test", "PIPELETTE.test", true},
		{"pipelette.test", "127.0.0.1", false},
	} {
		if got := HostsOverlap(tc.a, tc.b); got != tc.want {
			t.Errorf("HostsOverlap(%q, %q) = %v", tc.a, tc.b, got)
		}
	}
}
