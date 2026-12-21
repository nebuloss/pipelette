// Package plugintest is the test kit every extension uses: a real server
// on loopback with known accounts, and a small scripted client.
package plugintest

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/secret"
	"github.com/nebuloss/pipelette/internal/server"
	"github.com/nebuloss/pipelette/internal/term/vtscreen"
)

// Accounts every test server has.
const (
	User     = "test"
	Password = "secret"
	// Guest has no password: it logs on without one.
	Guest = "guest"
	// EchoUser logs in to the echo backend.
	EchoUser = "echo"
)

// Timeout bounds every wait in the kit.
var Timeout = 5 * time.Second

// Users returns the test accounts (cheap password hashes), which Start
// gives every listener.
func Users(t testing.TB) []model.Account {
	t.Helper()
	h, err := secret.HashIterations(Password, 10)
	if err != nil {
		t.Fatal(err)
	}
	return []model.Account{
		{Name: User, Password: h},
		{Name: Guest},
		{Name: EchoUser, Password: h, Backend: "echo"},
	}
}

// Options marshals extension options for a model.Listener.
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
func Start(t testing.TB, listeners ...model.Listener) map[string]string {
	t.Helper()
	return start(t, nil, t.TempDir(), listeners)
}

// StartWith is Start with the test accounts changed by edit (to add SSH
// keys, for example).
func StartWith(t testing.TB, edit func([]model.Account) []model.Account, listeners ...model.Listener) map[string]string {
	t.Helper()
	return start(t, edit, t.TempDir(), listeners)
}

// StartIn is Start with a given state directory (host keys survive
// between servers).
func StartIn(t testing.TB, stateDir string, listeners ...model.Listener) map[string]string {
	t.Helper()
	return start(t, nil, stateDir, listeners)
}

// SetUsers installs accounts on one of srv's listeners (by name; proto
// its protocol). Keys are dropped where the protocol takes none; names
// are written as the protocol has them (its account form's name check).
func SetUsers(t testing.TB, srv *server.Server, listener, proto string, accounts []model.Account) {
	t.Helper()
	_, info, err := plugin.Protocols.Lookup(proto)
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Auth) == 0 {
		return
	}
	var out []model.Account
	for _, a := range accounts {
		if !info.HasAuth(plugin.AuthPublicKey) {
			a.Keys = nil
		}
		a.Name = AccountName(proto, a.Name)
		out = append(out, a)
	}
	if err := srv.SetAccounts(listener, proto, out); err != nil {
		t.Fatal(err)
	}
}

// AccountName is the name a test account has on a protocol whose
// account names have a form of their own (plugin.Info.Account): as
// the protocol stores it. On NS/VT, whose accounts are MPE users, test is
// TEST. Other names stay.
func AccountName(proto, name string) string {
	info, ok := plugin.Protocols.Info(proto)
	if !ok {
		return name
	}
	if n, err := info.CheckAccountName(name); err == nil {
		return n
	}
	return name
}

// NewServer returns a server with no listener (give one its accounts
// with SetUsers before opening it),
// shut down when the test ends: for tests that open and close listeners
// themselves.
func NewServer(t testing.TB, stateDir string) *server.Server {
	t.Helper()
	tw := &testWriter{t: t}
	log := slog.New(slog.NewTextHandler(tw, &slog.HandlerOptions{Level: slog.LevelDebug}))
	srv := server.New(log, server.Options{StateDir: stateDir})
	t.Cleanup(func() {
		done := make(chan struct{})
		go func() { srv.Shutdown(); close(done) }()
		select {
		case <-done:
		case <-time.After(Timeout):
			t.Error("The server did not stop in time")
		}
		tw.stop()
	})
	return srv
}

func start(t testing.TB, edit func([]model.Account) []model.Account, stateDir string, listeners []model.Listener) map[string]string {
	t.Helper()
	srv := NewServer(t, stateDir)
	accounts := Users(t)
	if edit != nil {
		accounts = edit(accounts)
	}
	out := map[string]string{}
	for _, l := range listeners {
		if l.Addr == "" && len(l.Addrs) == 0 {
			l.Addr = "127.0.0.1:0"
		}
		if l.Name == "" {
			l.Name = l.Proto
		}
		SetUsers(t, srv, l.Name, l.Proto, accounts)
		a, err := srv.Open(l)
		if err != nil {
			t.Fatalf("listener %s: %v", l.Name, err)
		}
		out[l.Name] = a.String()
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

	// The screen the bytes draw (Emulate, ExpectScreen): fed is how much
	// of got it has, mark its Gen at the last Send.
	scr  *vtscreen.Screen
	fed  int
	mark int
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

// Send writes s. What the screen showed until now is old for
// ExpectScreen.
func (c *Conn) Send(s string) {
	c.t.Helper()
	c.mu.Lock()
	if c.scr != nil {
		c.feed(c.got.Len())
		c.mark = c.scr.Gen()
	}
	c.mu.Unlock()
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

// Emulate shows what the server sends on a terminal screen, for
// ExpectScreen; o says its size, character set, and whether telnet
// commands are stripped. Without it ExpectScreen uses an 80x24 UTF-8
// screen.
func (c *Conn) Emulate(o vtscreen.Options) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// What arrived before counts as new: it was drawn after the last
	// Send, if any, which is what ExpectScreen asks.
	c.scr, c.fed, c.mark = vtscreen.New(o), 0, 0
	c.feed(c.got.Len())
}

// feed gives the screen the bytes up to n. c.mu is held.
func (c *Conn) feed(n int) {
	if c.scr == nil {
		c.scr = vtscreen.New(vtscreen.Options{})
	}
	if n > c.fed {
		c.scr.Write(c.got.Bytes()[c.fed:n])
		c.fed = n
	}
}

// ExpectScreen waits until text is on one row of the screen with at
// least one of its cells written since the last Send (a text left from
// before the key does not count), and returns where. The texts one key
// draws may be expected in any order: the application sends the cells
// that change, top to bottom. Expect continues after the bytes seen.
func (c *Conn) ExpectScreen(text string) (row, col int) {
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
		c.feed(c.got.Len())
		if r, col, _, ok := c.scr.Find(text, c.mark); ok {
			c.seen = c.fed
			return r, col
		}
		if c.eof || time.Now().After(deadline) {
			c.t.Fatalf("expected %q on the screen (eof=%v):\n%s", text, c.eof, c.scr)
		}
		c.cond.Wait()
	}
}

// Screen is the emulated screen (Emulate), as far as it has been fed.
func (c *Conn) Screen() *vtscreen.Screen {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.feed(c.got.Len())
	return c.scr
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
// Register already refuses invalid metadata (Registry.Check: every
// backend has a Landing); this also makes sure each registry is visible
// to `pipelette list`.
func CheckRegistries(t testing.TB) {
	t.Helper()
	kinds := map[string]bool{}
	for _, l := range plugin.AllListers() {
		if kinds[l.Kind()] {
			t.Errorf("registry %q listed twice", l.Kind())
		}
		kinds[l.Kind()] = true
		for _, info := range l.Infos() {
			if err := l.Check(info); err != nil {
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

// Prepare checks listeners against a server with the test accounts,
// without opening them, and returns the error, to test option validation.
func Prepare(t testing.TB, listeners ...model.Listener) error {
	t.Helper()
	srv := server.New(slog.New(slog.DiscardHandler), server.Options{StateDir: t.TempDir()})
	var errs []error
	for _, l := range listeners {
		if err := srv.Check(l); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// CheckFields makes sure an extension's options.json describes exactly
// the JSON fields of its options struct (opts, a struct value), so the
// admin UI offers every option and nothing the extension would refuse.
func CheckFields(t testing.TB, info plugin.Info, opts any) {
	t.Helper()
	want := map[string]bool{}
	typ := reflect.TypeOf(opts)
	for i := 0; i < typ.NumField(); i++ {
		name, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
		if name != "" && name != "-" {
			want[name] = true
		}
	}
	have := map[string]bool{}
	for _, f := range info.Options {
		have[f.Name] = true
		if !want[f.Name] {
			t.Errorf("%s: options.json describes %q, which the options struct does not have", info.Name, f.Name)
		}
	}
	for n := range want {
		if !have[n] {
			t.Errorf("%s: option %q is not described in options.json", info.Name, n)
		}
	}
}
