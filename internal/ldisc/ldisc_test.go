package ldisc

import (
	"bytes"
	"errors"
	"io"
	"os"
	"runtime"
	"sync"
	"testing"
	"time"
)

type buf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *buf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *buf) take() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.b.String()
	b.b.Reset()
	return s
}

func newSane(t *testing.T) (*Discipline, *buf, *[]Signal) {
	t.Helper()
	out := &buf{}
	var sigs []Signal
	l := New(out, Sane(), func(s Signal) { sigs = append(sigs, s) })
	return l, out, &sigs
}

func read(t *testing.T, l *Discipline) (string, error) {
	t.Helper()
	p := make([]byte, 8192)
	n, err := l.Read(p)
	return string(p[:n]), err
}

func TestCanonicalLineAndEcho(t *testing.T) {
	l, out, _ := newSane(t)
	l.Input([]byte("ls -l\r"))
	if got, err := read(t, l); got != "ls -l\n" || err != nil {
		t.Fatalf("read %q %v", got, err)
	}
	if got := out.take(); got != "ls -l\r\n" {
		t.Errorf("echo %q", got)
	}
}

func TestOneLinePerRead(t *testing.T) {
	l, _, _ := newSane(t)
	l.Input([]byte("one\rtwo\r"))
	a, _ := read(t, l)
	b, _ := read(t, l)
	if a != "one\n" || b != "two\n" {
		t.Errorf("got %q then %q", a, b)
	}
}

func TestEraseDELAndCaret(t *testing.T) {
	l, out, _ := newSane(t)
	l.Input([]byte("ab\x01\x7f\x7fc\r"))
	got, _ := read(t, l)
	if got != "ac\n" {
		t.Errorf("line %q", got)
	}
	// ^A echoes as two columns, so its erase takes two "\b \b".
	if e := out.take(); e != "ab^A\b \b\b \b\b \bc\r\n" {
		t.Errorf("echo %q", e)
	}
}

func TestEraseUTF8(t *testing.T) {
	l, out, _ := newSane(t)
	l.Input([]byte("é\x7f\r"))
	if got, _ := read(t, l); got != "\n" {
		t.Errorf("IUTF8 erase left %q", got)
	}
	out.take()
	m := l.Modes()
	m.Set(IUTF8, false)
	l.SetModes(m)
	l.Input([]byte("é\x7f\r"))
	if got, _ := read(t, l); got != "\xc3\n" {
		t.Errorf("byte erase left %q", got)
	}
}

func TestEraseCharFromClient(t *testing.T) {
	// A client announcing VERASE=^H (SSH pty-req): DEL is then a normal
	// character, the common backspace mismatch.
	l, _, _ := newSane(t)
	m := l.Modes()
	m.CC[VERASE] = 0x08
	l.SetModes(m)
	l.Input([]byte("ab\x08\x7f\r"))
	if got, _ := read(t, l); got != "a\x7f\n" {
		t.Errorf("got %q", got)
	}
}

func TestWordEraseAndKill(t *testing.T) {
	l, _, _ := newSane(t)
	l.Input([]byte("echo hello  \x17world\r"))
	if got, _ := read(t, l); got != "echo world\n" {
		t.Errorf("werase: %q", got)
	}
	l.Input([]byte("garbage\x15ok\r"))
	if got, _ := read(t, l); got != "ok\n" {
		t.Errorf("kill: %q", got)
	}
}

func TestEOF(t *testing.T) {
	l, _, _ := newSane(t)
	l.Input([]byte("abc\x04"))
	if got, err := read(t, l); got != "abc" || err != nil {
		t.Errorf("EOF on partial line: %q %v", got, err)
	}
	l.Input([]byte{0x04})
	if _, err := read(t, l); err != io.EOF {
		t.Errorf("EOF on empty line: %v", err)
	}
	l.Input([]byte("again\r"))
	if got, _ := read(t, l); got != "again\n" {
		t.Errorf("after EOF: %q", got)
	}
}

func TestInterrupt(t *testing.T) {
	l, out, sigs := newSane(t)
	l.Input([]byte("half\x03"))
	if _, err := read(t, l); !errors.Is(err, ErrInterrupted) {
		t.Fatalf("want ErrInterrupted, got %v", err)
	}
	if len(*sigs) != 1 || (*sigs)[0] != SIGINT {
		t.Errorf("signals %v", *sigs)
	}
	if e := out.take(); e != "half^C" {
		t.Errorf("echo %q", e)
	}
	l.Input([]byte("next\r"))
	if got, _ := read(t, l); got != "next\n" {
		t.Errorf("line after ^C kept old input: %q", got)
	}
	m := l.Modes()
	m.Set(ISIG, false)
	l.SetModes(m)
	l.Input([]byte("\x03\r"))
	if got, _ := read(t, l); got != "\x03\n" {
		t.Errorf("-isig: %q", got)
	}
}

func TestLiteralNext(t *testing.T) {
	l, _, _ := newSane(t)
	l.Input([]byte("a\x16\x03\x16\x7fb\r"))
	if got, _ := read(t, l); got != "a\x03\x7fb\n" {
		t.Errorf("got %q", got)
	}
}

func TestReprint(t *testing.T) {
	l, out, _ := newSane(t)
	l.Input([]byte("abc\x12"))
	if e := out.take(); e != "abc^R\r\nabc" {
		t.Errorf("echo %q", e)
	}
}

func TestRawMode(t *testing.T) {
	l, out, sigs := newSane(t)
	l.SetModes(MakeRaw(l.Modes()))
	l.Input([]byte("a\r\x03\x7f"))
	if got, _ := read(t, l); got != "a\r\x03\x7f" {
		t.Errorf("raw read %q", got)
	}
	if e := out.take(); e != "" {
		t.Errorf("raw echoed %q", e)
	}
	if len(*sigs) != 0 {
		t.Errorf("raw signalled %v", *sigs)
	}
	if _, err := l.Write([]byte("x\ny")); err != nil || out.take() != "x\ny" {
		t.Error("raw output was processed")
	}
}

func TestCanonicalToRawKeepsPartialLine(t *testing.T) {
	l, _, _ := newSane(t)
	l.Input([]byte("par"))
	l.SetModes(MakeRaw(l.Modes()))
	if got, _ := read(t, l); got != "par" {
		t.Errorf("got %q", got)
	}
}

func TestServerEchoOff(t *testing.T) {
	l, out, _ := newSane(t)
	l.SetServerEcho(false)
	l.Input([]byte("secret\r"))
	read(t, l)
	if e := out.take(); e != "" {
		t.Errorf("echoed %q", e)
	}
}

func TestEchoNL(t *testing.T) {
	l, out, _ := newSane(t)
	m := l.Modes()
	m.Set(ECHO, false)
	m.Set(ECHONL, true)
	l.SetModes(m)
	l.Input([]byte("pw\r"))
	if e := out.take(); e != "\r\n" {
		t.Errorf("ECHONL echo %q", e)
	}
}

func TestInputMapping(t *testing.T) {
	l, _, _ := newSane(t)
	m := MakeRaw(Sane())
	m.Set(IGNCR, true)
	l.SetModes(m)
	l.Input([]byte("a\r\nb"))
	if got, _ := read(t, l); got != "a\nb" {
		t.Errorf("IGNCR: %q", got)
	}
	m = MakeRaw(Sane())
	m.Set(INLCR, true)
	l.SetModes(m)
	l.Input([]byte("\n"))
	if got, _ := read(t, l); got != "\r" {
		t.Errorf("INLCR: %q", got)
	}
	m.Set(ISTRIP, true)
	l.SetModes(m)
	l.Input([]byte{0xe1})
	if got, _ := read(t, l); got != "a" {
		t.Errorf("ISTRIP: %q", got)
	}
}

func TestOutputProcessing(t *testing.T) {
	l, out, _ := newSane(t)
	l.Write([]byte("a\nb\r"))
	if got := out.take(); got != "a\r\nb\r" {
		t.Errorf("ONLCR: %q", got)
	}
	m := l.Modes()
	m.Set(ONLCR, false)
	m.Set(OCRNL, true)
	l.SetModes(m)
	l.Write([]byte("a\r"))
	if got := out.take(); got != "a\n" {
		t.Errorf("OCRNL: %q", got)
	}
	l, out, _ = newSane(t)
	m = l.Modes()
	m.Set(ONOCR, true)
	l.SetModes(m)
	l.Write([]byte("\rx\r"))
	if got := out.take(); got != "x\r" {
		t.Errorf("ONOCR: %q", got)
	}
}

func TestFlowControl(t *testing.T) {
	l, out, _ := newSane(t)
	l.Input([]byte{0x13}) // ^S
	done := make(chan struct{})
	go func() {
		l.Write([]byte("held"))
		close(done)
	}()
	select {
	case <-done:
		t.Fatal("write went through while stopped")
	case <-time.After(50 * time.Millisecond):
	}
	l.Input([]byte{0x11}) // ^Q
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("write still blocked after ^Q")
	}
	if got := out.take(); got != "held" {
		t.Errorf("output %q", got)
	}
}

func TestDiscard(t *testing.T) {
	l, out, _ := newSane(t)
	l.Input([]byte{0x0f})
	l.Write([]byte("dropped"))
	l.Input([]byte{0x0f})
	l.Write([]byte("kept"))
	if got := out.take(); got != "kept" {
		t.Errorf("got %q", got)
	}
}

func TestCloseWakesReader(t *testing.T) {
	l, _, _ := newSane(t)
	errc := make(chan error)
	go func() {
		_, err := read(t, l)
		errc <- err
	}()
	time.Sleep(20 * time.Millisecond)
	l.Close()
	if err := <-errc; err != io.EOF {
		t.Errorf("got %v", err)
	}
	if _, err := l.Write([]byte("x")); err == nil {
		t.Error("write after close succeeded")
	}
}

func TestLineLimitAndOverrun(t *testing.T) {
	l, _, _ := newSane(t)
	l.SetServerEcho(false)
	l.Input(bytes.Repeat([]byte("x"), MaxLine+100))
	l.Input([]byte("\r"))
	if got, _ := read(t, l); len(got) != MaxLine+1 {
		t.Errorf("line length %d", len(got))
	}
	l.SetModes(MakeRaw(l.Modes()))
	l.Input(make([]byte, MaxQueued+10))
	if l.Overruns() != 0 {
		// The first MaxQueued fit only if delivered as one chunk.
		t.Logf("overruns %d", l.Overruns())
	}
	l.Input(make([]byte, 10))
	if l.Overruns() == 0 {
		t.Error("no overrun counted past MaxQueued")
	}
}

func TestModesString(t *testing.T) {
	s := Sane().String()
	for _, want := range []string{"intr = ^C", "erase = ^?", "eol = <undef>", " icanon", "-igncr"} {
		if !bytes.Contains([]byte(s), []byte(want)) {
			t.Errorf("missing %q in %s", want, s)
		}
	}
	if f, ok := FlagByName("echoctl"); !ok || f != ECHOCTL || f.Name() != "echoctl" {
		t.Error("FlagByName")
	}
	if c, ok := CCByName("werase"); !ok || c != VWERASE {
		t.Error("CCByName")
	}
}

func TestCloseInputKeepsOutput(t *testing.T) {
	l, out, _ := newSane(t)
	l.Input([]byte("last\r"))
	l.CloseInput()
	if got, _ := read(t, l); got != "last\n" {
		t.Errorf("queued line lost: %q", got)
	}
	if _, err := read(t, l); err != io.EOF {
		t.Errorf("after CloseInput: %v", err)
	}
	out.take()
	if _, err := l.Write([]byte("still\n")); err != nil || out.take() != "still\r\n" {
		t.Error("output stopped after CloseInput")
	}
}

// Raw input hands bytes over untouched — no echo, no CR translation, no
// signal — and a telnet EC as the erase character; the modes stay as set.
func TestRawInput(t *testing.T) {
	l, out, sigs := newSane(t)
	l.SetRawInput(true)
	l.Input([]byte("a\r\x03"))
	l.Special(VERASE)
	var got string
	for len(got) < 4 {
		s, err := read(t, l)
		if err != nil {
			t.Fatal(err)
		}
		got += s
	}
	if got != "a\r\x03\x7f" {
		t.Errorf("read %q", got)
	}
	if e := out.take(); e != "" {
		t.Errorf("echoed %q", e)
	}
	if len(*sigs) != 0 {
		t.Errorf("signals %v", *sigs)
	}
	if m := l.Modes(); !m.Has(ICANON) || !m.Has(ECHO) {
		t.Errorf("modes changed: %+v", m)
	}
	l.SetRawInput(false)
	l.Input([]byte("b\r"))
	if s, _ := read(t, l); s != "b\n" {
		t.Errorf("canonical again: %q", s)
	}
}

// Keys typed while a command runs (canonical mode, echoed) are not lost
// when a program then reads raw: the partial line comes first, then
// what follows (a line editor started after the output, type-ahead
// kept as a real tty keeps it).
func TestRawInputKeepsTypeAhead(t *testing.T) {
	l, out, _ := newSane(t)
	l.Input([]byte("e"))
	if e := out.take(); e != "e" {
		t.Errorf("echo %q", e)
	}
	l.SetRawInput(true)
	l.Input([]byte("xit\r"))
	var got string
	for len(got) < 5 {
		s, err := read(t, l)
		if err != nil {
			t.Fatal(err)
		}
		got += s
	}
	if got != "exit\r" {
		t.Errorf("read %q, want the e typed ahead first", got)
	}
	if e := out.take(); e != "" {
		t.Errorf("echoed in raw input %q", e)
	}
}

// A read deadline ends a waiting Read; queued input is still returned
// first; the zero time waits again.
func TestReadDeadline(t *testing.T) {
	l, _, _ := newSane(t)
	m := MakeRaw(l.Modes())
	l.SetModes(m)
	start := time.Now()
	l.SetReadDeadline(time.Now().Add(30 * time.Millisecond))
	if _, err := read(t, l); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("read past the deadline: %v", err)
	}
	if d := time.Since(start); d < 25*time.Millisecond {
		t.Errorf("returned after %v", d)
	}
	l.Input([]byte("x"))
	if got, err := read(t, l); got != "x" || err != nil {
		t.Errorf("queued input past the deadline: %q %v", got, err)
	}
	l.SetReadDeadline(time.Time{})
	done := make(chan string)
	go func() { s, _ := read(t, l); done <- s }()
	select {
	case s := <-done:
		t.Fatalf("read returned %q without a deadline", s)
	case <-time.After(50 * time.Millisecond):
	}
	l.Input([]byte("y"))
	if s := <-done; s != "y" {
		t.Errorf("got %q", s)
	}
}

// A program that reads the line and answers writes after the line's
// echo, as on a tty (the login's "Password: " after "test\r\n"); the
// same for a function carried as a command (telnet IP: "^C").
func TestEchoBeforeReader(t *testing.T) {
	// The window is between Input's unlock and its write: many tries.
	for i := range 4000 {
		special := i%2 == 1
		out := &buf{}
		l := New(out, Sane(), nil)
		done := make(chan struct{})
		go func() {
			defer close(done)
			l.Read(make([]byte, 16)) // a line, or ErrInterrupted
			l.Write([]byte("P"))
		}()
		for !l.Waiting() {
			runtime.Gosched()
		}
		if special {
			l.Special(VINTR)
		} else {
			l.Input([]byte("ab\r"))
		}
		<-done
		got := out.take()
		if len(got) < 2 || got[len(got)-1] != 'P' || (!special && got != "ab\r\nP") {
			t.Fatalf("try %d: output %q: the echo first, then P", i, got)
		}
	}
}
