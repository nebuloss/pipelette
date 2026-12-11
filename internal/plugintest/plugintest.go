// Package plugintest is the test kit every extension uses: a real server
// on loopback with known accounts, and a small scripted client.
package plugintest

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/config"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/secret"
	"github.com/nebuloss/pipelette/internal/server"
)

// Accounts every test server has.
const (
	User     = "test"
	Password = "secret"
	Guest    = "guest"
	// EchoUser logs in to the echo backend.
	EchoUser = "echo"
)

// Timeout bounds every wait in the kit.
var Timeout = 5 * time.Second

// Users returns the test accounts (cheap password hashes).
func Users(t testing.TB) []config.User {
	t.Helper()
	h, err := secret.HashIterations(Password, 10)
	if err != nil {
		t.Fatal(err)
	}
	return []config.User{
		{Name: User, Password: h},
		{Name: Guest, Guest: true},
		{Name: EchoUser, Password: h, Backend: "echo"},
	}
}

// Options marshals extension options for a config.Listener.
func Options(t testing.TB, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Start runs a server with the given listeners on 127.0.0.1 (an empty
// Addr gets a free port) and returns their addresses by listener name.
// The server stops when the test ends.
func Start(t testing.TB, listeners ...config.Listener) map[string]string {
	t.Helper()
	return start(t, nil, t.TempDir(), listeners)
}

// StartWith is Start with the test accounts changed by edit (to add SSH
// keys, for example).
func StartWith(t testing.TB, edit func([]config.User) []config.User, listeners ...config.Listener) map[string]string {
	t.Helper()
	return start(t, edit, t.TempDir(), listeners)
}

// StartIn is Start with a given state directory (host keys survive
// between servers).
func StartIn(t testing.TB, stateDir string, listeners ...config.Listener) map[string]string {
	t.Helper()
	return start(t, nil, stateDir, listeners)
}

func start(t testing.TB, edit func([]config.User) []config.User, stateDir string, listeners []config.Listener) map[string]string {
	t.Helper()
	for i := range listeners {
		if listeners[i].Addr == "" {
			listeners[i].Addr = "127.0.0.1:0"
		}
		if listeners[i].Name == "" {
			listeners[i].Name = listeners[i].Proto
		}
	}
	users := Users(t)
	if edit != nil {
		users = edit(users)
	}
	cfg := &config.Config{Version: config.Version, Users: users, Listeners: listeners}
	if err := cfg.Finish(); err != nil {
		t.Fatal(err)
	}
	tw := &testWriter{t: t}
	log := slog.New(slog.NewTextHandler(tw, &slog.HandlerOptions{Level: slog.LevelDebug}))
	srv, err := server.New(cfg, log, server.Options{StateDir: stateDir})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan server.Addrs, 1)
	done := make(chan error, 1)
	go func() { done <- srv.Run(ctx, ready) }()
	var addrs server.Addrs
	select {
	case addrs = <-ready:
	case err := <-done:
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(Timeout):
			t.Error("server did not stop")
		}
		tw.stop()
	})
	out := map[string]string{}
	for name, a := range addrs {
		out[name] = a.String()
	}
	return out
}

// testWriter sends logs to the test, and drops them once the test is
// over (a connection goroutine may still log while closing).
type testWriter struct {
	mu      sync.Mutex
	t       testing.TB
	stopped bool
}

func (w *testWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.stopped {
		w.t.Log(strings.TrimRight(string(p), "\n"))
	}
	return len(p), nil
}

func (w *testWriter) stop() {
	w.mu.Lock()
	w.stopped = true
	w.mu.Unlock()
}

// Conn is a scripted client connection.
type Conn struct {
	net.Conn
	t    testing.TB
	mu   sync.Mutex
	got  bytes.Buffer
	seen int
	eof  bool
	cond *sync.Cond
}

// Dial connects and starts collecting what the server sends.
func Dial(t testing.TB, addr string) *Conn {
	t.Helper()
	nc, err := net.DialTimeout("tcp", addr, Timeout)
	if err != nil {
		t.Fatal(err)
	}
	c := &Conn{Conn: nc, t: t}
	c.cond = sync.NewCond(&c.mu)
	t.Cleanup(func() { nc.Close() })
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := nc.Read(buf)
			c.mu.Lock()
			c.got.Write(buf[:n])
			if err != nil {
				c.eof = true
			}
			c.cond.Broadcast()
			c.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	return c
}

// Send writes s.
func (c *Conn) Send(s string) {
	c.t.Helper()
	if _, err := io.WriteString(c.Conn, s); err != nil {
		c.t.Fatal(err)
	}
}

// Expect waits until s appears in what the server sent after the
// previous Expect, and returns the text up to and including it.
func (c *Conn) Expect(s string) string {
	c.t.Helper()
	timer := time.AfterFunc(Timeout, func() {
		c.mu.Lock()
		c.cond.Broadcast()
		c.mu.Unlock()
	})
	defer timer.Stop()
	deadline := time.Now().Add(Timeout)
	c.mu.Lock()
	defer c.mu.Unlock()
	for {
		rest := c.got.Bytes()[c.seen:]
		if i := bytes.Index(rest, []byte(s)); i >= 0 {
			out := string(rest[:i+len(s)])
			c.seen += i + len(s)
			return out
		}
		if c.eof || time.Now().After(deadline) {
			c.t.Fatalf("expected %q, got %q (eof=%v)", s, string(rest), c.eof)
		}
		c.cond.Wait()
	}
}

// ExpectClosed waits for the server to close the connection and returns
// what it sent since the last Expect.
func (c *Conn) ExpectClosed() string {
	c.t.Helper()
	deadline := time.Now().Add(Timeout)
	timer := time.AfterFunc(Timeout, func() {
		c.mu.Lock()
		c.cond.Broadcast()
		c.mu.Unlock()
	})
	defer timer.Stop()
	c.mu.Lock()
	defer c.mu.Unlock()
	for !c.eof {
		if time.Now().After(deadline) {
			c.t.Fatalf("connection still open; got %q", c.got.String()[c.seen:])
		}
		c.cond.Wait()
	}
	out := c.got.String()[c.seen:]
	c.seen = c.got.Len()
	return out
}

// CheckRegistries verifies the metadata of every registered extension.
// Register already refuses invalid metadata; this also makes sure each
// registry is visible to `pipelette list`.
func CheckRegistries(t testing.TB) {
	t.Helper()
	kinds := map[string]bool{}
	for _, l := range plugin.AllListers() {
		if kinds[l.Kind()] {
			t.Errorf("registry %q listed twice", l.Kind())
		}
		kinds[l.Kind()] = true
		for _, info := range l.Infos() {
			if err := info.Validate(); err != nil {
				t.Errorf("%s: %v", l.Kind(), err)
			}
		}
	}
	for _, want := range []string{"transport", "protocol", "backend"} {
		if !kinds[want] {
			t.Errorf("registry %q missing", want)
		}
	}
}

// Prepare builds a server for the listeners without starting it, and
// returns the error, to test option validation.
func Prepare(t testing.TB, listeners ...config.Listener) error {
	t.Helper()
	cfg := &config.Config{Version: config.Version, Users: Users(t), Listeners: listeners}
	if err := cfg.Finish(); err != nil {
		return err
	}
	_, err := server.New(cfg, slog.New(slog.DiscardHandler), server.Options{StateDir: t.TempDir()})
	return err
}
