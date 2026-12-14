package main

import "testing"

func TestLocalAddr(t *testing.T) {
	for in, want := range map[string]string{
		":8080":        "127.0.0.1:8080",
		"0.0.0.0:8080": "127.0.0.1:8080",
		"[::]:8080":    "127.0.0.1:8080",
		"10.0.0.5:80":  "10.0.0.5:80",
		"[::1]:8080":   "[::1]:8080",
	} {
		if got := localAddr(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}
