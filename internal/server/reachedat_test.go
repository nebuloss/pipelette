package server

import (
	"net"
	"testing"
)

// A tunnelled connection's local address is where the client reached the
// proxy, with the server's port: an FTP server behind a proxy announces
// that, not the listener's 0.0.0.0.
func TestReachedAt(t *testing.T) {
	srv := &net.TCPAddr{IP: net.IPv4zero, Port: 2121}
	for _, c := range []struct {
		proxy net.Addr
		want  string
	}{
		{&net.TCPAddr{IP: net.ParseIP("10.0.50.163"), Port: 1080}, "10.0.50.163:2121"},
		{&net.TCPAddr{IP: net.ParseIP("::1"), Port: 1080}, "[::1]:2121"},
		{&net.TCPAddr{IP: net.IPv4zero, Port: 1080}, "0.0.0.0:2121"},
		{&net.UnixAddr{Name: "x", Net: "unix"}, "0.0.0.0:2121"},
	} {
		if got := reachedAt(c.proxy, srv).String(); got != c.want {
			t.Errorf("reachedAt(%v) = %s, want %s", c.proxy, got, c.want)
		}
	}
}
