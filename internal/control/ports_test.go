package control

import "testing"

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
		if got := hostsOverlap(tc.a, tc.b); got != tc.want {
			t.Errorf("hostsOverlap(%q, %q) = %v", tc.a, tc.b, got)
		}
	}
}
