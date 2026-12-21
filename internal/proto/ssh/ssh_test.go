package ssh_test

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	xssh "golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"

	"github.com/nebuloss/pipelette/internal/model"
	_ "github.com/nebuloss/pipelette/internal/plugins"
	"github.com/nebuloss/pipelette/internal/plugintest"
	_ "github.com/nebuloss/pipelette/internal/proto/ssh"
)

func startSSH(t *testing.T, opts map[string]any) string {
	t.Helper()
	l := model.Listener{Proto: "ssh"}
	if opts != nil {
		l.Options = plugintest.Options(t, opts)
	}
	return plugintest.Start(t, l)["ssh"]
}

func dial(t *testing.T, addr string, cfg *xssh.ClientConfig) *xssh.Client {
	t.Helper()
	if cfg.HostKeyCallback == nil {
		cfg.HostKeyCallback = xssh.InsecureIgnoreHostKey()
	}
	cfg.Timeout = 10 * time.Second
	c, err := xssh.Dial("tcp", addr, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func password() *xssh.ClientConfig {
	return &xssh.ClientConfig{User: plugintest.User, Auth: []xssh.AuthMethod{xssh.Password(plugintest.Password)}}
}

func run(t *testing.T, c *xssh.Client, cmd string) (string, int) {
	t.Helper()
	s, err := c.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	out, err := s.CombinedOutput(cmd)
	if err != nil {
		var ee *xssh.ExitError
		if ok := asExit(err, &ee); ok {
			return string(out), ee.ExitStatus()
		}
		t.Fatalf("%s: %v", cmd, err)
	}
	return string(out), 0
}

func asExit(err error, target **xssh.ExitError) bool {
	e, ok := err.(*xssh.ExitError)
	if ok {
		*target = e
	}
	return ok
}

func TestPasswordExec(t *testing.T) {
	c := dial(t, startSSH(t, nil), password())
	out, status := run(t, c, "echo hello world")
	if out != "hello world\n" || status != 0 {
		t.Errorf("exec: %q %d", out, status)
	}
	if _, status := run(t, c, "nosuchcommand"); status != 127 {
		t.Errorf("unknown command status %d", status)
	}
	out, _ = run(t, c, "info")
	for _, want := range []string{"protocol           ssh", "ssh.kex", "ssh.cipher", "ssh.auth           password", "ssh.pty            none", "ssh.client-offer.kex"} {
		if !strings.Contains(out, want) {
			t.Errorf("info lacks %q:\n%s", want, out)
		}
	}
}

func TestAuthFailures(t *testing.T) {
	addr := startSSH(t, nil)
	cfg := &xssh.ClientConfig{User: plugintest.User, Auth: []xssh.AuthMethod{xssh.Password("wrong")},
		HostKeyCallback: xssh.InsecureIgnoreHostKey(), Timeout: 5 * time.Second}
	if c, err := xssh.Dial("tcp", addr, cfg); err == nil {
		c.Close()
		t.Error("wrong password accepted")
	}
	cfg.User = "nobody"
	if c, err := xssh.Dial("tcp", addr, cfg); err == nil {
		c.Close()
		t.Error("unknown user accepted")
	}
}

func TestNoneAndKeyboardInteractive(t *testing.T) {
	addr := startSSH(t, map[string]any{"extra_prompt": "Verification code: "})
	g := dial(t, addr, &xssh.ClientConfig{User: plugintest.Guest})
	if out, _ := run(t, g, "whoami"); out != "guest\n" {
		t.Errorf("guest: %q", out)
	}
	var questions []string
	ki := xssh.KeyboardInteractive(func(user, instr string, qs []string, echos []bool) ([]string, error) {
		questions = append(questions, qs...)
		ans := []string{plugintest.Password}
		for range qs[1:] {
			ans = append(ans, "123456")
		}
		return ans, nil
	})
	c := dial(t, addr, &xssh.ClientConfig{User: plugintest.User, Auth: []xssh.AuthMethod{ki}})
	if strings.Join(questions, "|") != "Password: |Verification code: " {
		t.Errorf("questions %q", questions)
	}
	if out, _ := run(t, c, "info"); !strings.Contains(out, "keyboard-interactive") {
		t.Errorf("auth method not recorded:\n%s", out)
	}
}

// An account without a password logs on with "none" (the client is
// asked nothing), and with any password or keyboard-interactive answer;
// one with keys and no password logs on only with a key.
func TestNoPasswordAndKeyOnly(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := xssh.NewSignerFromKey(priv)
	sshPub, _ := xssh.NewPublicKey(pub)
	addr := plugintest.StartWith(t, func(users []model.Account) []model.Account {
		return append(users, model.Account{Name: "keyonly", Keys: []model.Key{{Line: string(xssh.MarshalAuthorizedKey(sshPub))}}})
	}, model.Listener{Proto: "ssh"})["ssh"]
	ki := xssh.KeyboardInteractive(func(user, instr string, qs []string, echos []bool) ([]string, error) {
		return make([]string, len(qs)), nil
	})
	for name, auth := range map[string][]xssh.AuthMethod{
		"none":                 nil,
		"password":             {xssh.Password("anything")},
		"empty password":       {xssh.Password("")},
		"keyboard-interactive": {ki},
	} {
		c := dial(t, addr, &xssh.ClientConfig{User: plugintest.Guest, Auth: auth})
		if out, _ := run(t, c, "whoami"); out != "guest\n" {
			t.Errorf("guest by %s: %q", name, out)
		}
	}
	for name, auth := range map[string][]xssh.AuthMethod{
		"none":           nil,
		"password":       {xssh.Password("anything")},
		"empty password": {xssh.Password("")},
	} {
		cfg := &xssh.ClientConfig{User: "keyonly", Auth: auth, HostKeyCallback: xssh.InsecureIgnoreHostKey(), Timeout: 10 * time.Second}
		if c, err := xssh.Dial("tcp", addr, cfg); err == nil {
			c.Close()
			t.Errorf("key-only account let in by %s", name)
		}
	}
	c := dial(t, addr, &xssh.ClientConfig{User: "keyonly", Auth: []xssh.AuthMethod{xssh.PublicKeys(signer)}})
	if out, _ := run(t, c, "whoami"); out != "keyonly\n" {
		t.Errorf("keyonly by key: %q", out)
	}
}

func TestPtyShell(t *testing.T) {
	c := dial(t, startSSH(t, nil), password())
	s, err := c.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	modes := xssh.TerminalModes{xssh.VERASE: 8, xssh.ECHO: 1, xssh.TTY_OP_ISPEED: 38400, xssh.TTY_OP_OSPEED: 38400}
	if err := s.RequestPty("vt220", 30, 100, modes); err != nil {
		t.Fatal(err)
	}
	in, _ := s.StdinPipe()
	var out syncBuf
	s.Stdout = &out
	if err := s.Shell(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, &out, "test@pipelette:/$ ")
	io.WriteString(in, "stty\r")
	waitFor(t, &out, "erase = ^H")
	if err := s.WindowChange(40, 132); err != nil {
		t.Fatal(err)
	}
	// Requests and data travel separately: give the resize a moment.
	time.Sleep(100 * time.Millisecond)
	io.WriteString(in, "info\r")
	got := waitFor(t, &out, "132 columns x 40 rows")
	if !strings.Contains(got, "TERM               vt220") || !strings.Contains(got, "38400 / 38400 bps") {
		t.Errorf("info:\n%s", got)
	}
	// Echo and CR LF output come from the pty modes.
	io.WriteString(in, "echo hi\r")
	waitFor(t, &out, "echo hi\r\nhi\r\n")
	io.WriteString(in, "exit\r")
	if err := s.Wait(); err != nil {
		t.Errorf("exit: %v", err)
	}
}

func TestPublicKeyAndAgent(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := xssh.NewSignerFromKey(priv)
	sshPub, _ := xssh.NewPublicKey(pub)
	l := model.Listener{Proto: "ssh"}
	addr := plugintest.StartWith(t, func(users []model.Account) []model.Account {
		users[0].Keys = []model.Key{{Line: string(xssh.MarshalAuthorizedKey(sshPub))}}
		return users
	}, l)["ssh"]
	c := dial(t, addr, &xssh.ClientConfig{User: plugintest.User, Auth: []xssh.AuthMethod{xssh.PublicKeys(signer)}})

	ring := agent.NewKeyring()
	ring.Add(agent.AddedKey{PrivateKey: priv, Comment: "test-agent-key"})
	if err := agent.ForwardToAgent(c, ring); err != nil {
		t.Fatal(err)
	}
	s, _ := c.NewSession()
	if err := agent.RequestAgentForwarding(s); err != nil {
		t.Fatal(err)
	}
	s.Close()
	deadline := time.Now().Add(5 * time.Second)
	for {
		out, _ := run(t, c, "info")
		if strings.Contains(out, "1 keys: ssh-ed25519 test-agent-key") {
			if !strings.Contains(out, "publickey") || !strings.Contains(out, "SHA256:") {
				t.Errorf("key auth not recorded:\n%s", out)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("agent keys never listed:\n%s", out)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestLocalForwardInProcess(t *testing.T) {
	c := dial(t, startSSH(t, nil), password())
	conn, err := c.Dial("tcp", "anything.example:7")
	if err != nil {
		t.Fatal(err)
	}
	conn.Write([]byte("ping"))
	buf := make([]byte, 4)
	if _, err := io.ReadFull(conn, buf); err != nil || string(buf) != "ping" {
		t.Errorf("echo through the tunnel: %q %v", buf, err)
	}
	conn.Close()
	// Port 23 is telnet by default: its negotiation (IAC DO/WILL) comes first.
	tn, err := c.Dial("tcp", "localhost:23")
	if err != nil {
		t.Fatal(err)
	}
	tn.SetReadDeadline(time.Now().Add(5 * time.Second))
	b := make([]byte, 3)
	if _, err := io.ReadFull(tn, b); err != nil || b[0] != 255 || (b[1] != 251 && b[1] != 253) {
		t.Errorf("telnet through the tunnel: % x %v", b, err)
	}
	tn.Close()
	if _, err := c.Dial("tcp", "10.0.0.1:22"); err == nil {
		t.Error("forward to a real address accepted")
	}
}

func TestRemoteForward(t *testing.T) {
	c := dial(t, startSSH(t, nil), password())
	l, err := c.Listen("tcp", "127.0.0.1:8080")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	conn, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(conn)
	if !strings.Contains(string(b), "remote forward works") {
		t.Errorf("greeting %q", b)
	}
}

func TestLegacyProfile(t *testing.T) {
	old := &xssh.ClientConfig{
		User: plugintest.User, Auth: []xssh.AuthMethod{xssh.Password(plugintest.Password)},
		Config:            xssh.Config{KeyExchanges: []string{xssh.InsecureKeyExchangeDH1SHA1}, Ciphers: []string{xssh.InsecureCipherTripleDESCBC}},
		HostKeyAlgorithms: []string{xssh.KeyAlgoRSA},
		HostKeyCallback:   xssh.InsecureIgnoreHostKey(), Timeout: 10 * time.Second,
	}
	modern := startSSH(t, nil)
	if c, err := xssh.Dial("tcp", modern, old); err == nil {
		c.Close()
		t.Error("modern listener accepted diffie-hellman-group1-sha1")
	}
	legacy := startSSH(t, map[string]any{"algorithms": "legacy"})
	c := dial(t, legacy, old)
	out, _ := run(t, c, "info")
	for _, want := range []string{"diffie-hellman-group1-sha1", "3des-cbc", "ssh-rsa"} {
		if !strings.Contains(out, want) {
			t.Errorf("legacy info lacks %s:\n%s", want, out)
		}
	}
}

func TestHostKeysPersistAndKeySets(t *testing.T) {
	state := t.TempDir()
	get := func(set string) xssh.PublicKey {
		var key xssh.PublicKey
		addr := plugintest.StartIn(t, state, model.Listener{Proto: "ssh", Options: plugintest.Options(t, map[string]any{"key_set": set})})["ssh"]
		cfg := password()
		cfg.HostKeyCallback = func(_ string, _ net.Addr, k xssh.PublicKey) error { key = k; return nil }
		cfg.HostKeyAlgorithms = []string{xssh.KeyAlgoED25519}
		dial(t, addr, cfg)
		return key
	}
	a, b := get("default"), get("default")
	if !bytes.Equal(a.Marshal(), b.Marshal()) {
		t.Error("host key changed between runs")
	}
	if bytes.Equal(a.Marshal(), get("rotated").Marshal()) {
		t.Error("another key set has the same key")
	}
	st, err := os.Stat(filepath.Join(state, "ssh", "default", "ssh_host_ed25519_key"))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("key file: %v %v", st, err)
	}
}

func TestOptionErrors(t *testing.T) {
	for _, o := range []map[string]any{
		{"algorithms": "ancient"},
		{"algorithms": "custom"},
		{"algorithms": "custom", "custom": map[string]any{"ciphers": []string{"blowfish-cbc"}}},
		{"key_set": "../escape"},
		{"host_key_types": []string{"dsa"}},
		{"server_version": "SSH-1.5-old"},
		{"forward_ports": map[string]string{"7": "gopher"}},
		{"bogus": true},
	} {
		if err := plugintest.Prepare(t, model.Listener{Proto: "ssh", Addr: "127.0.0.1:0", Options: plugintest.Options(t, o)}); err == nil {
			t.Errorf("%v accepted", o)
		}
	}
	// A rejected server leaves the defaults as they were.
	if err := plugintest.Prepare(t, model.Listener{Proto: "ssh", Addr: "127.0.0.1:0"}); err != nil {
		t.Errorf("defaults changed by a rejected server: %v", err)
	}
}

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func waitFor(t *testing.T, b *syncBuf, want string) string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(b.String(), want) {
		if time.Now().After(deadline) {
			t.Fatalf("never saw %q in %q", want, b.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
	return b.String()
}

// gatedConn stops reading from the server while gate is closed. What a
// read already waiting when the gate closes gets is held too, until the
// gate opens: the library's reader is always in a Read, so a check
// before it alone let the server's close through now and then.
type gatedConn struct {
	net.Conn
	mu   sync.Mutex
	gate chan struct{} // nil: reads pass
}

func (g *gatedConn) wait() {
	g.mu.Lock()
	gate := g.gate
	g.mu.Unlock()
	if gate != nil {
		<-gate
	}
}

func (g *gatedConn) Read(p []byte) (int, error) {
	g.wait()
	n, err := g.Conn.Read(p)
	g.wait()
	return n, err
}

// A client that goes on sending channel requests after its command
// ended, without reading the server's close, must not freeze the
// connection: the library blocks its reader when a channel's requests
// are not taken.
func TestRequestsAfterExit(t *testing.T) {
	addr := startSSH(t, nil)
	nc, err := net.DialTimeout("tcp", addr, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	g := &gatedConn{Conn: nc}
	cfg := password()
	cfg.HostKeyCallback = xssh.InsecureIgnoreHostKey()
	sc, chans, reqs, err := xssh.NewClientConn(g, addr, cfg)
	if err != nil {
		t.Fatal(err)
	}
	c := xssh.NewClient(sc, chans, reqs)
	defer c.Close()
	ch, creqs, err := c.OpenChannel("session", nil)
	if err != nil {
		t.Fatal(err)
	}
	go xssh.DiscardRequests(creqs)
	g.mu.Lock()
	g.gate = make(chan struct{})
	g.mu.Unlock()
	if _, err := ch.SendRequest("exec", false, xssh.Marshal(struct{ Cmd string }{"true"})); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond) // the command ends, its close is not read
	for range 40 {
		if _, err := ch.SendRequest("env", false, xssh.Marshal(struct{ Name, Value string }{"A", "b"})); err != nil {
			t.Fatal(err)
		}
	}
	g.mu.Lock()
	close(g.gate)
	g.gate = nil
	g.mu.Unlock()
	done := make(chan string, 1)
	go func() {
		s, err := c.NewSession()
		if err != nil {
			done <- err.Error()
			return
		}
		defer s.Close()
		out, _ := s.Output("echo alive")
		done <- string(out)
	}()
	select {
	case out := <-done:
		if out != "alive\n" {
			t.Errorf("after the requests: %q", out)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the connection froze")
	}
}

// "env" requests are bounded per channel: the ones past the limit are
// refused, not kept.
func TestEnvBounded(t *testing.T) {
	c := dial(t, startSSH(t, nil), password())
	ch, reqs, err := c.OpenChannel("session", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ch.Close()
	go xssh.DiscardRequests(reqs)
	refused := 0
	for i := range 100 {
		ok, err := ch.SendRequest("env", true, xssh.Marshal(struct{ Name, Value string }{fmt.Sprintf("V%d", i), "x"}))
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			refused++
		}
	}
	if refused != 100-64 {
		t.Errorf("%d env requests refused, want %d", refused, 100-64)
	}
}
