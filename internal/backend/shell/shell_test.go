package shell

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/ldisc"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/vfs"
)

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuf) take() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.b.String()
	b.b.Reset()
	return s
}

func newShell(t *testing.T) (*Shell, *syncBuf) {
	out := &syncBuf{}
	s := session.New(session.Params{Protocol: "test", Output: out, Files: vfs.Seed().Clone(1 << 20), Term: "vt100"})
	s.SetUser("test")
	return New(s, ""), out
}

func run(t *testing.T, sh *Shell, out *syncBuf, line string) (string, int) {
	t.Helper()
	status := sh.Exec(context.Background(), line)
	return out.take(), status
}

func TestSplit(t *testing.T) {
	cases := map[string][]string{
		`a  b	c`:                      {"a", "b", "c"},
		`'it''s' "x y"`:               {"its", "x y"},
		`"a \"q\" \n"`:                {`a "q" \n`},
		`back\ slash`:                 {"back slash"},
		`ls "/names/it's quoted.txt"`: {"ls", "/names/it's quoted.txt"},
		``:                            nil,
	}
	for in, want := range cases {
		got, err := Split(in)
		if err != nil || strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("Split(%q) = %q, %v", in, got, err)
		}
	}
	for _, bad := range []string{`'open`, `"open`, `trail\`} {
		if _, err := Split(bad); err == nil {
			t.Errorf("Split(%q) accepted", bad)
		}
	}
}

func TestFilesCommands(t *testing.T) {
	sh, out := newShell(t)
	if got, _ := run(t, sh, out, "ls /"); !strings.Contains(got, "README.txt\r\n") || strings.Contains(got, ".hidden") {
		t.Errorf("ls /: %q", got)
	}
	if got, _ := run(t, sh, out, "ls -a /names"); !strings.Contains(got, ".hidden") {
		t.Errorf("ls -a: %q", got)
	}
	if got, _ := run(t, sh, out, "cd /upload"); got != "" || sh.Cwd != "/upload" {
		t.Errorf("cd: %q %s", got, sh.Cwd)
	}
	run(t, sh, out, "mkdir d")
	run(t, sh, out, "mv /one-byte d")
	if got, _ := run(t, sh, out, "cat d/one-byte"); got != "x" {
		t.Errorf("cat: %q", got)
	}
	if got, st := run(t, sh, out, "cat /nope"); st != 1 || !strings.Contains(got, "not exist") {
		t.Errorf("cat missing: %q %d", got, st)
	}
	if _, st := run(t, sh, out, "mkdir /readonly/x"); st != 1 {
		t.Error("mkdir in read-only directory succeeded")
	}
	if got, _ := run(t, sh, out, "ls -l /readonly"); !strings.Contains(got, "-r--r--r--") {
		t.Errorf("ls -l: %q", got)
	}
	if _, st := run(t, sh, out, "cd /empty"); st != 1 {
		t.Error("cd into a file succeeded")
	}
	if got, _ := run(t, sh, out, "pwd"); got != "/upload\r\n" {
		t.Errorf("pwd: %q", got)
	}
}

func TestStty(t *testing.T) {
	sh, out := newShell(t)
	run(t, sh, out, "stty -echo erase ^H intr undef")
	m := sh.S.LD().Modes()
	if m.Has(ldisc.ECHO) || m.CC[ldisc.VERASE] != 0x08 || m.CC[ldisc.VINTR] != ldisc.Disabled {
		t.Errorf("modes %s", m)
	}
	if got, _ := run(t, sh, out, "stty"); !strings.Contains(got, "erase = ^H") || !strings.Contains(got, "-echo ") {
		t.Errorf("stty: %q", got)
	}
	run(t, sh, out, "stty sane")
	if m := sh.S.LD().Modes(); !m.Has(ldisc.ECHO) || m.CC[ldisc.VERASE] != 0x08 {
		t.Error("sane must restore flags and keep characters")
	}
	if _, st := run(t, sh, out, "stty bogus"); st != 1 {
		t.Error("bad flag accepted")
	}
	if _, st := run(t, sh, out, "stty erase"); st != 1 {
		t.Error("missing value accepted")
	}
}

func TestChargenCount(t *testing.T) {
	sh, out := newShell(t)
	got, _ := run(t, sh, out, "chargen 3")
	lines := strings.Split(strings.TrimSuffix(got, "\r\n"), "\r\n")
	if len(lines) != 3 || len(lines[0]) != 72 || lines[1][0] != '!' {
		t.Errorf("chargen: %q", got)
	}
}

func TestInfoHelpUnknownExit(t *testing.T) {
	sh, out := newShell(t)
	sh.S.SetFact("telnet.naws", "yes")
	got, _ := run(t, sh, out, "info")
	for _, want := range []string{"protocol           test", "TERM               vt100", "80 columns x 24 rows", "telnet.naws        yes"} {
		if !strings.Contains(got, want) {
			t.Errorf("info lacks %q:\n%s", want, got)
		}
	}
	if got, _ := run(t, sh, out, "help"); !strings.Contains(got, "chargen") {
		t.Errorf("help: %q", got)
	}
	if got, _ := run(t, sh, out, "help ls"); !strings.Contains(got, "ls [-l]") {
		t.Errorf("help ls: %q", got)
	}
	if got, st := run(t, sh, out, "frobnicate"); st != 127 || !strings.Contains(got, "command not found") {
		t.Errorf("unknown: %q %d", got, st)
	}
	if _, st := run(t, sh, out, "exit 3"); st != 3 || !sh.exit {
		t.Error("exit")
	}
}

func TestInteractiveLoop(t *testing.T) {
	out := &syncBuf{}
	s := session.New(session.Params{Protocol: "test", Output: out, Files: vfs.New(0)})
	s.SetUser("test")
	b := &Backend{o: Options{Hostname: "h"}}
	done := make(chan error)
	go func() { done <- b.Run(context.Background(), s) }()
	var all strings.Builder
	wait := func(n int) {
		deadline := time.Now().Add(5 * time.Second)
		for strings.Count(all.String(), "$ ") < n {
			if time.Now().After(deadline) {
				t.Fatalf("no prompt %d in %q", n, all.String())
			}
			time.Sleep(time.Millisecond)
			all.WriteString(out.take())
		}
	}
	wait(1)
	s.Input([]byte("echo hi\r"))
	wait(2)
	s.Input([]byte("half\x03"))
	wait(3)
	s.Input([]byte{0x04})
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	all.WriteString(out.take())
	got := all.String()
	for _, want := range []string{"test@h:/$ echo hi\r\nhi\r\n", "half^C\r\ntest@h:/$ ", "logout\r\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
}

// The line editor: Tab completes a command, then a path (listing the
// candidates on a second Tab), ↑ brings the last line back, ← and
// Backspace edit in the middle, CR LF is one Enter.
func TestLineEditor(t *testing.T) {
	out := &syncBuf{}
	s := session.New(session.Params{Protocol: "test", Output: out, Files: vfs.Seed().Clone(1 << 20), Term: "xterm"})
	s.SetUser("test")
	b := &Backend{o: Options{Hostname: "h"}}
	done := make(chan error)
	go func() { done <- b.Run(context.Background(), s) }()
	var all strings.Builder
	wait := func(want string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for !strings.Contains(all.String(), want) {
			if time.Now().After(deadline) {
				t.Fatalf("no %q in %q", want, all.String())
			}
			time.Sleep(time.Millisecond)
			all.WriteString(out.take())
		}
	}
	prompts := func(n int) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for strings.Count(all.String(), "$ ") < n {
			if time.Now().After(deadline) {
				t.Fatalf("no prompt %d in %q", n, all.String())
			}
			time.Sleep(time.Millisecond)
			all.WriteString(out.take())
		}
	}
	prompts(1)
	// "whoa" + Tab → "whoami ": the command runs.
	s.Input([]byte("whoa\t\r\n"))
	wait("whoami \r\ntest\r\n")
	prompts(2) // CR LF was one Enter: no empty line between
	// ↑ brings it back.
	s.Input([]byte("\x1b[A\r"))
	prompts(3)
	if strings.Count(all.String(), "\r\ntest\r\n") != 2 {
		t.Errorf("history: %q", all.String())
	}
	// A path: "ls /em" + Tab → "/empty".
	s.Input([]byte("ls /em\t"))
	wait("ls /empty")
	s.Input([]byte("\x15")) // ^U
	// Editing in the middle: "eXcho hi", ← × 6, Backspace → "echo hi".
	s.Input([]byte("eXcho hi\x1b[D\x1b[D\x1b[D\x1b[D\x1b[D\x1b[D\x7f\r"))
	wait("\r\nhi\r\n")
	s.Input([]byte{0x04})
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// A key typed while a command still runs is type-ahead, kept as a tty
// keeps it: "e" typed during the command, "xit" and Enter at the next
// prompt make "exit" (a terminal sending one key at a time: NS/VT,
// telnet in character mode).
func TestTypeAheadDuringCommand(t *testing.T) {
	out := &syncBuf{}
	s := session.New(session.Params{Protocol: "test", Output: out, Files: vfs.New(0), Term: "xterm"})
	s.SetUser("test")
	b := &Backend{o: Options{Hostname: "h"}}
	done := make(chan error, 1)
	go func() { done <- b.Run(context.Background(), s) }()
	t.Cleanup(func() { s.Close("end") })
	var all strings.Builder
	wait := func(want string, n int) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for strings.Count(all.String(), want) < n {
			if time.Now().After(deadline) {
				t.Fatalf("no %q (%d) in %q", want, n, all.String())
			}
			time.Sleep(time.Millisecond)
			all.WriteString(out.take())
		}
	}
	wait("$ ", 1)
	s.Input([]byte("sleep 1\r"))
	wait("sleep 1\r\n", 1)
	s.Input([]byte("e")) // echoed by the line discipline, the command running
	wait("sleep 1\r\ne", 1)
	wait("$ ", 2)
	s.Input([]byte("xit\r"))
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		all.WriteString(out.take())
		t.Fatalf("exit lost its e: %q", all.String())
	}
	all.WriteString(out.take())
	if strings.Contains(all.String(), "not found") {
		t.Errorf("type-ahead lost: %q", all.String())
	}
}

// A line longer than a canonical terminal's is cut there, with a bell.
func TestLineEditorMaxLine(t *testing.T) {
	out := &syncBuf{}
	s := session.New(session.Params{Protocol: "test", Output: out, Files: vfs.Seed().Clone(1 << 20), Term: "xterm"})
	s.SetUser("test")
	b := &Backend{o: Options{Hostname: "h"}}
	go b.Run(context.Background(), s)
	t.Cleanup(func() { s.Close("end") })
	var all strings.Builder
	wait := func(want string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for !strings.Contains(all.String(), want) {
			if time.Now().After(deadline) {
				t.Fatalf("no %q in %.200q", want, all.String())
			}
			time.Sleep(time.Millisecond)
			all.WriteString(out.take())
		}
	}
	wait("$ ")
	s.Input([]byte(strings.Repeat("x", ldisc.MaxLine+50) + "\r"))
	wait("pipelette: " + strings.Repeat("x", ldisc.MaxLine) + ": command not found")
	if !strings.Contains(all.String(), "\a") {
		t.Error("no bell past the limit")
	}
}
