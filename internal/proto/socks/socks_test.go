package socks_test

import (
	"bufio"
	"crypto/tls"
	"encoding/binary"
	"io"
	"net"
	"strconv"
	"testing"
	"time"

	"golang.org/x/net/proxy"

	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/plugin"
	_ "github.com/nebuloss/pipelette/internal/plugins"
	"github.com/nebuloss/pipelette/internal/plugintest"
	"github.com/nebuloss/pipelette/internal/proto/socks"
)

func TestOptionsDescribed(t *testing.T) {
	_, info, err := plugin.Protocols.Lookup("socks")
	if err != nil {
		t.Fatal(err)
	}
	plugintest.CheckFields(t, info, socks.Options{})
}

// start runs a SOCKS server and an echo server; it returns their
// addresses and the echo server's port.
func start(t *testing.T, o socks.Options) (string, int) {
	addrs := plugintest.Start(t,
		model.Listener{Proto: "socks", Options: plugintest.Options(t, o)},
		model.Listener{Proto: "echo"},
	)
	_, p, _ := net.SplitHostPort(addrs["echo"])
	port, _ := strconv.Atoi(p)
	return addrs["socks"], port
}

func echoes(t *testing.T, c net.Conn) {
	t.Helper()
	c.SetDeadline(time.Now().Add(plugintest.Timeout))
	c.Write([]byte("ping"))
	b := make([]byte, 4)
	if _, err := io.ReadFull(c, b); err != nil || string(b) != "ping" {
		t.Fatalf("through the tunnel: %q %v", b, err)
	}
}

// SOCKS5 (x/net/proxy's client): any host name, the port picks the
// pipelette server; a port with no server is refused.
func TestSOCKS5(t *testing.T) {
	addr, port := start(t, socks.Options{})
	d, err := proxy.SOCKS5("tcp", addr, nil, proxy.Direct)
	if err != nil {
		t.Fatal(err)
	}
	c, err := d.Dial("tcp", "mainframe.example:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	echoes(t, c)
	c.Close()
	if c, err := d.Dial("tcp", "10.0.0.1:1"); err == nil {
		c.Close()
		t.Error("a port with no pipelette server was reached")
	}
}

// With auth: password, RFC 1929 credentials are checked against the
// accounts, and SOCKS4 (no password) is refused.
func TestSOCKS5Password(t *testing.T) {
	addr, port := start(t, socks.Options{Auth: "password"})
	target := "h:" + strconv.Itoa(port)
	bad, _ := proxy.SOCKS5("tcp", addr, &proxy.Auth{User: plugintest.User, Password: "wrong"}, proxy.Direct)
	if c, err := bad.Dial("tcp", target); err == nil {
		c.Close()
		t.Error("wrong password let through")
	}
	none, _ := proxy.SOCKS5("tcp", addr, nil, proxy.Direct)
	if c, err := none.Dial("tcp", target); err == nil {
		c.Close()
		t.Error("no credentials let through")
	}
	good, _ := proxy.SOCKS5("tcp", addr, &proxy.Auth{User: plugintest.User, Password: plugintest.Password}, proxy.Direct)
	c, err := good.Dial("tcp", target)
	if err != nil {
		t.Fatal(err)
	}
	echoes(t, c)
	c.Close()
	if code := socks4(t, addr, port, "test", ""); code != 0x5B {
		t.Errorf("SOCKS4 with auth password: reply %#x", code)
	}
}

// With auth: password, an account without a password gets through with
// any password, empty included, and as a SOCKS4 user id; an account
// with a password still needs it.
func TestNoPassword(t *testing.T) {
	addr, port := start(t, socks.Options{Auth: "password"})
	target := "h:" + strconv.Itoa(port)
	for _, pw := range []string{"", "anything"} {
		d, _ := proxy.SOCKS5("tcp", addr, &proxy.Auth{User: plugintest.Guest, Password: pw}, proxy.Direct)
		c, err := d.Dial("tcp", target)
		if err != nil {
			t.Fatalf("guest/%q: %v", pw, err)
		}
		echoes(t, c)
		c.Close()
	}
	if code := socks4(t, addr, port, plugintest.Guest, ""); code != 0x5A {
		t.Errorf("SOCKS4 as guest: reply %#x", code)
	}
	if code := socks4(t, addr, port, "nobody", ""); code != 0x5B {
		t.Errorf("SOCKS4 as nobody: reply %#x", code)
	}
	bad, _ := proxy.SOCKS5("tcp", addr, &proxy.Auth{User: plugintest.User, Password: ""}, proxy.Direct)
	if c, err := bad.Dial("tcp", target); err == nil {
		c.Close()
		t.Error("test without its password let through")
	}
}

// socks4 sends a SOCKS4 (or, with host, SOCKS4A) CONNECT and returns the
// reply code; on 0x5A the tunnel is checked.
func socks4(t *testing.T, addr string, port int, user, host string) byte {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	req := []byte{4, 1, 0, 0, 127, 0, 0, 1}
	binary.BigEndian.PutUint16(req[2:], uint16(port))
	if host != "" {
		copy(req[4:], []byte{0, 0, 0, 1})
	}
	req = append(append(req, user...), 0)
	if host != "" {
		req = append(append(req, host...), 0)
	}
	c.SetDeadline(time.Now().Add(plugintest.Timeout))
	c.Write(req)
	var rep [8]byte
	if _, err := io.ReadFull(bufio.NewReader(c), rep[:]); err != nil {
		t.Fatalf("SOCKS4 reply: %v", err)
	}
	if rep[0] != 0 {
		t.Errorf("SOCKS4 reply VN %d, want 0", rep[0])
	}
	if rep[1] == 0x5A {
		echoes(t, c)
	}
	return rep[1]
}

func TestSOCKS4And4A(t *testing.T) {
	addr, port := start(t, socks.Options{})
	if code := socks4(t, addr, port, "tterm", ""); code != 0x5A {
		t.Errorf("SOCKS4: %#x", code)
	}
	if code := socks4(t, addr, port, "", "mainframe.example"); code != 0x5A {
		t.Errorf("SOCKS4A: %#x", code)
	}
	if code := socks4(t, addr, 1, "", ""); code != 0x5B {
		t.Errorf("SOCKS4 to no server: %#x", code)
	}
}

// BIND and UDP ASSOCIATE are answered "command not supported".
func TestSOCKS5Bind(t *testing.T) {
	addr, _ := start(t, socks.Options{})
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(plugintest.Timeout))
	c.Write([]byte{5, 1, 0})
	var m [2]byte
	io.ReadFull(c, m[:])
	c.Write([]byte{5, 2, 0, 1, 127, 0, 0, 1, 0, 80})
	var rep [10]byte
	if _, err := io.ReadFull(c, rep[:]); err != nil || m != [2]byte{5, 0} || rep[1] != 7 {
		t.Errorf("BIND: method % x reply % x %v", m, rep, err)
	}
}

// A proxy cannot reach itself.
func TestNotItself(t *testing.T) {
	addr, _ := start(t, socks.Options{})
	_, p, _ := net.SplitHostPort(addr)
	port, _ := strconv.Atoi(p)
	if code := socks4(t, addr, port, "", ""); code != 0x5B {
		t.Errorf("SOCKS4 to itself: %#x", code)
	}
}

// A tunnel to a TLS server gets TLS, as a direct client does.
func TestTunnelToTLS(t *testing.T) {
	addrs := plugintest.StartIn(t, t.TempDir(),
		model.Listener{Proto: "socks", Options: plugintest.Options(t, socks.Options{})},
		model.Listener{Proto: "echo", Transport: "tls"},
	)
	_, p, _ := net.SplitHostPort(addrs["echo"])
	d, err := proxy.SOCKS5("tcp", addrs["socks"], nil, proxy.Direct)
	if err != nil {
		t.Fatal(err)
	}
	c, err := d.Dial("tcp", "localhost:"+p)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	tc := tls.Client(c, &tls.Config{InsecureSkipVerify: true})
	echoes(t, tc)
	if v := tc.ConnectionState().Version; v == 0 {
		t.Error("no TLS through the tunnel")
	}
}
