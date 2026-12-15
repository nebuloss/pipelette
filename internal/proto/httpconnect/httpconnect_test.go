package httpconnect_test

import (
	"bufio"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/plugin"
	_ "github.com/nebuloss/pipelette/internal/plugins"
	"github.com/nebuloss/pipelette/internal/plugintest"
	"github.com/nebuloss/pipelette/internal/proto/httpconnect"
)

func TestOptionsDescribed(t *testing.T) {
	_, info, err := plugin.Protocols.Lookup("httpconnect")
	if err != nil {
		t.Fatal(err)
	}
	plugintest.CheckFields(t, info, httpconnect.Options{})
}

func start(t *testing.T, o httpconnect.Options) (string, int) {
	addrs := plugintest.Start(t,
		model.Listener{Proto: "httpconnect", Options: plugintest.Options(t, o)},
		model.Listener{Proto: "echo"},
	)
	_, p, _ := net.SplitHostPort(addrs["echo"])
	port, _ := strconv.Atoi(p)
	return addrs["httpconnect"], port
}

// request sends raw HTTP on c and reads the response head.
func request(t *testing.T, c net.Conn, r *bufio.Reader, req string) *http.Response {
	t.Helper()
	c.SetDeadline(time.Now().Add(plugintest.Timeout))
	io.WriteString(c, req)
	resp, err := http.ReadResponse(r, nil)
	if err != nil {
		t.Fatalf("response to %q: %v", req, err)
	}
	return resp
}

func TestConnect(t *testing.T) {
	addr, port := start(t, httpconnect.Options{})
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	r := bufio.NewReader(c)
	target := "mainframe.example:" + strconv.Itoa(port)
	// Data sent right after the request, before the 200, is not lost.
	resp := request(t, c, r, "CONNECT "+target+" HTTP/1.1\r\nHost: "+target+"\r\n\r\nping")
	if resp.StatusCode != 200 {
		t.Fatalf("CONNECT: %s", resp.Status)
	}
	b := make([]byte, 4)
	if _, err := io.ReadFull(r, b); err != nil || string(b) != "ping" {
		t.Fatalf("through the tunnel: %q %v", b, err)
	}
}

func TestRefusals(t *testing.T) {
	addr, _ := start(t, httpconnect.Options{})
	for req, want := range map[string]int{
		"GET http://example.com/ HTTP/1.1\r\nHost: example.com\r\n\r\n": 405,
		"CONNECT nowhere:1 HTTP/1.1\r\nHost: nowhere:1\r\n\r\n":         502,
		"CONNECT noport HTTP/1.1\r\nHost: noport\r\n\r\n":               400,
	} {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		if resp := request(t, c, bufio.NewReader(c), req); resp.StatusCode != want {
			t.Errorf("%q: %s, want %d", req, resp.Status, want)
		}
		c.Close()
	}
}

// With auth: password, 407 first, then the same connection retries with
// Basic credentials (as clients do).
func TestProxyAuth(t *testing.T) {
	addr, port := start(t, httpconnect.Options{Auth: "password"})
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	r := bufio.NewReader(c)
	target := "h:" + strconv.Itoa(port)
	resp := request(t, c, r, "CONNECT "+target+" HTTP/1.1\r\nHost: "+target+"\r\n\r\n")
	if resp.StatusCode != 407 || resp.Header.Get("Proxy-Authenticate") == "" {
		t.Fatalf("without credentials: %s %v", resp.Status, resp.Header)
	}
	bad := base64.StdEncoding.EncodeToString([]byte(plugintest.User + ":wrong"))
	if resp := request(t, c, r, "CONNECT "+target+" HTTP/1.1\r\nProxy-Authorization: Basic "+bad+"\r\n\r\n"); resp.StatusCode != 407 {
		t.Fatalf("wrong password: %s", resp.Status)
	}
	good := base64.StdEncoding.EncodeToString([]byte(plugintest.User + ":" + plugintest.Password))
	if resp := request(t, c, r, "CONNECT "+target+" HTTP/1.1\r\nProxy-Authorization: Basic "+good+"\r\n\r\n"); resp.StatusCode != 200 {
		t.Fatalf("good password: %s", resp.Status)
	}
	c.Write([]byte("ping"))
	b := make([]byte, 4)
	if _, err := io.ReadFull(r, b); err != nil || string(b) != "ping" {
		t.Fatalf("through the tunnel: %q %v", b, err)
	}
}

// An account without a password gets through with any password in
// Proxy-Authorization, empty included; without the header it is still
// asked (407).
func TestNoPassword(t *testing.T) {
	addr, port := start(t, httpconnect.Options{Auth: "password"})
	target := "h:" + strconv.Itoa(port)
	for _, pw := range []string{"", "anything"} {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		r := bufio.NewReader(c)
		if resp := request(t, c, r, "CONNECT "+target+" HTTP/1.1\r\n\r\n"); resp.StatusCode != 407 {
			t.Fatalf("without credentials: %s", resp.Status)
		}
		cred := base64.StdEncoding.EncodeToString([]byte(plugintest.Guest + ":" + pw))
		if resp := request(t, c, r, "CONNECT "+target+" HTTP/1.1\r\nProxy-Authorization: Basic "+cred+"\r\n\r\n"); resp.StatusCode != 200 {
			t.Fatalf("guest/%q: %s", pw, resp.Status)
		}
		c.Close()
	}
}

// A request whose header never ends is refused at the limit, not read
// until the handshake times out.
func TestHeaderBounded(t *testing.T) {
	addr, _ := start(t, httpconnect.Options{})
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(plugintest.Timeout))
	// Exactly the limit, so the server reads all of it (no reset for
	// unread bytes).
	head := "CONNECT a:22 HTTP/1.1\r\nX: "
	go io.WriteString(c, head+strings.Repeat("a", 64<<10-len(head)))
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusRequestHeaderFieldsTooLarge {
		t.Errorf("status %d", resp.StatusCode)
	}
}
