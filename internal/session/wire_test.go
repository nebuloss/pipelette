package session_test

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	xssh "golang.org/x/crypto/ssh"

	"github.com/nebuloss/pipelette/internal/model"
	_ "github.com/nebuloss/pipelette/internal/plugins"
	"github.com/nebuloss/pipelette/internal/plugintest"
)

// The server's character set on the wire, end to end: telnet, raw TCP
// and SSH carry the set's bytes both ways; the shell and the echo
// backend stay UTF-8 inside.

func loginOff(t *testing.T, proto, cs, backend string) *plugintest.Conn {
	t.Helper()
	opts := `{"login":false,"account":"test"}`
	if proto == "telnet" {
		opts = `{"offer":[],"login":false,"account":"test"}`
	}
	addr := plugintest.Start(t, model.Listener{Proto: proto, Charset: cs, Backend: backend, Options: json.RawMessage(opts)})[proto]
	return plugintest.Dial(t, addr)
}

func TestTelnetShellInISO88591(t *testing.T) {
	c := loginOff(t, "telnet", "iso-8859-1", "")
	c.Expect("test@pipelette:/$ ")
	// Typed in Latin-1, echoed and printed in Latin-1.
	c.Send("echo caf\xe9\r")
	c.Expect("\r\ncaf\xe9\r\n")
	// Erase removes the one byte é was.
	c.Send("echo X\xe9\x7fY\r")
	c.Expect("\r\nXY\r\n")
	// What the set lacks goes out as ?.
	c.Send("charset\r")
	c.Expect("Server's character set: ISO-8859-1, Latin-1, Western Europe")
	c.Expect("Sample : Cr\xe8me br\xfbl\xe9e, gar\xe7on, ?uvre, 25 ?")
	c.Expect("Bytes  : \xe8=e8 \xfb=fb \xe9=e9 \xe7=e7 ?=? ?=?")
	c.Expect("Not in ISO-8859-1, sent as ?: ? ?")
	c.Send("info\r")
	c.Expect("charset            ISO-8859-1 (Latin-1, Western Europe); ")
	c.Expect(" received not in the set")
}

func TestRawEchoInCP437(t *testing.T) {
	c := loginOff(t, "raw", "cp437", "echo")
	// Every byte comes back as itself: decoded, echoed, encoded.
	all := make([]byte, 0, 128)
	for b := 0x80; b < 0x100; b++ {
		all = append(all, byte(b))
	}
	c.Send(string(all))
	c.Expect(string(all))
}

func TestRawShellBoxCharacters(t *testing.T) {
	c := loginOff(t, "raw", "cp437", "")
	c.Expect("test@pipelette:/$ ")
	c.Send("charset lines\n")
	// (a) and (b) are VT100 line drawing, (c) and (d) the set's own box
	// characters: CP437 DA C4 BF, C9 CD BB.
	c.Expect("\x1b(0lqqqqqqqqqqqqk\x1b(B")
	c.Expect("\x1b)0\x0elqqqqqqqqqqqqk\x0f")
	c.Expect("\xda" + strings.Repeat("\xc4", 12) + "\xbf")
	c.Expect("\xc9" + strings.Repeat("\xcd", 12) + "\xbb")
}

func TestRawEchoHexShowsWireBytes(t *testing.T) {
	addr := plugintest.Start(t, model.Listener{Proto: "raw", Charset: "iso-8859-1", Backend: "echo",
		BackendOptions: json.RawMessage(`{"hex":true}`), Options: json.RawMessage(`{"login":false,"account":"test"}`)})["raw"]
	c := plugintest.Dial(t, addr)
	c.Expect("quit.")
	c.Send("\xe9")
	c.Expect("e9 ")
	c.Expect("e9 = \xe9  LATIN SMALL LETTER E WITH ACUTE (U+00E9, ISO-8859-1)")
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

func waitFor(t *testing.T, b *syncBuf, want string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(b.String(), want) {
		if time.Now().After(deadline) {
			t.Fatalf("never saw %q in %q", want, b.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// SSH: the pty's bytes are the set's; an account's set wins over the
// server's.
func TestSSHAccountCharset(t *testing.T) {
	addr := plugintest.StartWith(t, func(as []model.Account) []model.Account {
		for i := range as {
			if as[i].Name == plugintest.User {
				as[i].Charset = "koi8-r"
			}
		}
		return as
	}, model.Listener{Proto: "ssh", Charset: "iso-8859-5"})["ssh"]
	cfg := &xssh.ClientConfig{User: plugintest.User, Auth: []xssh.AuthMethod{xssh.Password(plugintest.Password)},
		HostKeyCallback: xssh.InsecureIgnoreHostKey(), Timeout: 10 * time.Second}
	client, err := xssh.Dial("tcp", addr, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	s, err := client.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RequestPty("xterm", 24, 80, xssh.TerminalModes{xssh.ECHO: 1}); err != nil {
		t.Fatal(err)
	}
	in, _ := s.StdinPipe()
	var out syncBuf
	s.Stdout = &out
	if err := s.Shell(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, &out, "test@pipelette:/$ ")
	// KOI8-R: Д is 0xE4.
	io.WriteString(in, "echo \xe4\r")
	waitFor(t, &out, "\r\n\xe4\r\n")
	io.WriteString(in, "info\r")
	waitFor(t, &out, "KOI8-R (Cyrillic, Russian, with box drawing)")
	io.WriteString(in, "exit\r")
	s.Wait()
}
