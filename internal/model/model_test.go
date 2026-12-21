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

// max_conns 0 means no limit of the server's own: Normalize keeps it, as
// it keeps a stored 32; a negative one is refused.
func TestMaxConnsZeroIsNone(t *testing.T) {
	for _, n := range []int{0, 32} {
		l := Listener{Proto: "telnet", Addr: ":2323", MaxConns: n}
		l.Normalize()
		if l.MaxConns != n {
			t.Errorf("max_conns %d normalized to %d", n, l.MaxConns)
		}
		if err := l.Validate(); err != nil {
			t.Errorf("max_conns %d: %v", n, err)
		}
	}
	l := Listener{Proto: "telnet", Addr: ":2323", MaxConns: -1}
	l.Normalize()
	if l.Validate() == nil {
		t.Error("max_conns -1 accepted")
	}
}

func TestCheckMaxConnsAll(t *testing.T) {
	for n, ok := range map[int]bool{0: false, -1: false, 1: true, DefaultMaxConnsAll: true, MaxMaxConnsAll: true, MaxMaxConnsAll + 1: false} {
		if err := CheckMaxConnsAll(n); (err == nil) != ok {
			t.Errorf("%d: %v", n, err)
		}
	}
}
