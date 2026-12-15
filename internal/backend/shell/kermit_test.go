package shell

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/kermit"
	"github.com/nebuloss/pipelette/internal/ldisc"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/vfs"
)

// client is the terminal emulator's side of the session: it reads what
// the shell writes and types into the session. A Kermit runs on it.
type client struct {
	s   *session.Session
	out *syncBuf
	mu  sync.Mutex
	dl  time.Time
	all bytes.Buffer // everything the shell wrote, for the result line
	buf []byte
}

func (c *client) SetReadDeadline(t time.Time) error {
	c.mu.Lock()
	c.dl = t
	c.mu.Unlock()
	return nil
}

func (c *client) Read(p []byte) (int, error) {
	for len(c.buf) == 0 {
		if s := c.out.take(); s != "" {
			c.all.WriteString(s)
			c.buf = []byte(s)
			break
		}
		c.mu.Lock()
		dl := c.dl
		c.mu.Unlock()
		if !dl.IsZero() && time.Now().After(dl) {
			return 0, os.ErrDeadlineExceeded
		}
		time.Sleep(time.Millisecond)
	}
	n := copy(p, c.buf)
	c.buf = c.buf[n:]
	return n, nil
}

func (c *client) Write(p []byte) (int, error) {
	c.s.Input(bytes.Clone(p))
	return len(p), nil
}

// rest collects what the shell writes until it is quiet.
func (c *client) rest() string {
	time.Sleep(50 * time.Millisecond)
	c.all.Write(c.buf)
	c.buf = nil
	c.all.WriteString(c.out.take())
	return c.all.String()
}

// fastKermit shortens the protocol's timeouts for a test.
func fastKermit(t *testing.T) {
	saved := kermitConfig
	kermitConfig = kermit.Config{Timeout: 200 * time.Millisecond, Quiet: 20 * time.Millisecond}
	t.Cleanup(func() { kermitConfig = saved })
}

func newKermitShell(t *testing.T, quota int64) (*Shell, *client) {
	out := &syncBuf{}
	s := session.New(session.Params{Protocol: "test", Output: out, Files: vfs.Seed().Clone(quota), Term: "vt100"})
	s.SetUser("test")
	t.Cleanup(func() { s.Close("end") })
	return New(s, ""), &client{s: s, out: out}
}

// runAsync runs a command line in the shell; the status comes on the
// channel.
func runAsync(sh *Shell, line string) <-chan int {
	ch := make(chan int, 1)
	go func() { ch <- sh.Exec(context.Background(), line) }()
	return ch
}

func everyByte() []byte {
	b := make([]byte, 0, 256*3)
	for i := range 256 {
		b = append(b, byte(i))
	}
	for i := range 256 {
		b = append(b, byte(255-i), byte(255-i)) // pairs, for repeat counts
	}
	return b
}

type memSink struct{ files map[string][]byte }

func (m *memSink) Create(name string) (string, error) { return name, nil }
func (m *memSink) Room() int64                        { return 1 << 30 }
func (m *memSink) Store(name string, data []byte, _ time.Time) error {
	m.files[name] = bytes.Clone(data)
	return nil
}

// kermit -s: the files reach the client's Kermit whole, the shell's
// modes come back, and a result line follows.
func TestKermitSend(t *testing.T) {
	fastKermit(t)
	sh, cl := newKermitShell(t, 1<<20)
	data := everyByte()
	big := bytes.Repeat(data, 30) // long packets
	sh.S.Files().WriteFile("/upload/every-byte", data, 0o644)
	sh.S.Files().WriteFile("/upload/big", big, 0o644)
	sh.Cwd = "/upload"
	before := sh.S.LD().Modes()
	status := runAsync(sh, "kermit -is every-byte big")
	sink := &memSink{files: map[string][]byte{}}
	res := kermit.Receive(cl, kermit.Config{Timeout: time.Second, Quiet: -1}, sink)
	if res.Err != nil {
		t.Fatalf("client: %v", res.Err)
	}
	if st := <-status; st != 0 {
		t.Errorf("status %d", st)
	}
	if !bytes.Equal(sink.files["every-byte"], data) || !bytes.Equal(sink.files["big"], big) {
		t.Errorf("content differs: %d %d bytes", len(sink.files["every-byte"]), len(sink.files["big"]))
	}
	out := cl.rest()
	if !strings.HasPrefix(out, "Return to your local Kermit and give a RECEIVE command.\r\n") {
		t.Errorf("start %.80q", out)
	}
	if want := "kermit: sent 2 files (" + itoa(len(data)+len(big)) + " bytes)\r\n"; !strings.HasSuffix(out, want) {
		t.Errorf("end %q, want %q", out[max(len(out)-80, 0):], want)
	}
	if sh.S.LD().Modes() != before {
		t.Error("modes not restored")
	}

	// -a: under another name.
	status = runAsync(sh, "kermit -s /README.txt -a other.txt")
	if res := kermit.Receive(cl, kermit.Config{Timeout: time.Second, Quiet: -1}, sink); res.Err != nil {
		t.Fatal(res.Err)
	}
	<-status
	if _, ok := sink.files["other.txt"]; !ok {
		t.Errorf("files %v", len(sink.files))
	}
}

// kermit -r: what the client's Kermit sends lands in the current
// directory; what the client typed right after the command line (the
// S packet, sent at once by C-Kermit's autoupload) is not lost.
func TestKermitReceive(t *testing.T) {
	fastKermit(t)
	out := &syncBuf{}
	s := session.New(session.Params{Protocol: "test", Output: out, Files: vfs.Seed().Clone(1 << 20), Term: "xterm"})
	s.SetUser("test")
	t.Cleanup(func() { s.Close("end") })
	b := &Backend{o: Options{Hostname: "h"}}
	go b.Run(context.Background(), s)
	cl := &client{s: s, out: out}
	data := everyByte()
	big := bytes.Repeat(data, 30)
	waitFor(t, cl, "$ ")
	s.Input([]byte("cd /upload\r"))
	waitFor(t, cl, "/upload$ ")
	// The command and the transfer in one burst.
	cl.buf = nil
	res := kermit.Send(&typedFirst{client: cl, first: "kermit -ir\r"}, kermit.Config{Timeout: time.Second, Quiet: -1}, []kermit.Source{
		memSource("every-byte", data), memSource("big", big), memSource("../../escape", []byte("x")),
	})
	if res.Err != nil {
		t.Fatalf("client: %v", res.Err)
	}
	for name, want := range map[string][]byte{"/upload/every-byte": data, "/upload/big": big, "/upload/escape": []byte("x")} {
		got, err := s.Files().ReadFile(name, 0)
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s: %v, %d bytes", name, err, len(got))
		}
	}
	waitFor(t, cl, "kermit: received 3 files ("+itoa(len(data)+len(big)+1)+" bytes)\r\n")
	waitFor(t, cl, "/upload$ ")
}

// typedFirst types a command line, then is the client's port.
type typedFirst struct {
	*client
	first string
}

func (t *typedFirst) Write(p []byte) (int, error) {
	if t.first != "" {
		p = append([]byte(t.first), p...)
		t.first = ""
	}
	return t.client.Write(p)
}

func memSource(name string, data []byte) kermit.Source {
	return kermit.Source{Name: name, Size: int64(len(data)), ModTime: time.Now(), ReadAt: func(p []byte, off int64) (int, error) {
		if off >= int64(len(data)) {
			return 0, io.EOF
		}
		return copy(p, data[off:]), nil
	}}
}

func waitFor(t *testing.T, c *client, want string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(c.all.String(), want) {
		if time.Now().After(deadline) {
			t.Fatalf("no %q in %q", want, c.all.String())
		}
		time.Sleep(time.Millisecond)
		c.all.WriteString(c.out.take())
	}
}

// Ctrl-C twice cancels a transfer; the shell is back with a result line
// and its modes.
func TestKermitCancel(t *testing.T) {
	fastKermit(t)
	sh, cl := newKermitShell(t, 1<<20)
	before := sh.S.LD().Modes()
	status := runAsync(sh, "kermit -r")
	waitFor(t, cl, "KERMIT READY TO RECEIVE")
	time.Sleep(50 * time.Millisecond) // the modes are raw just after
	cl.Write([]byte("\x03\x03"))
	select {
	case st := <-status:
		if st != 1 {
			t.Errorf("status %d", st)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("not cancelled")
	}
	if out := cl.rest(); !strings.Contains(out, "kermit: cancelled by the other Kermit (Ctrl-C Ctrl-C); 0 files transferred (0 bytes)\r\n") {
		t.Errorf("output %q", out)
	}
	if sh.S.LD().Modes() != before {
		t.Error("modes not restored")
	}
	// The line discipline is usable again, without a deadline.
	go sh.S.Input([]byte("x"))
	buf := make([]byte, 4)
	m := sh.S.LD().Modes()
	sh.S.LD().SetModes(ldisc.MakeRaw(m))
	if n, err := sh.S.Read(buf); err != nil || n != 1 {
		t.Errorf("read after: %d %v", n, err)
	}
}

// Nobody answers: the transfer times out and says so.
func TestKermitTimeout(t *testing.T) {
	fastKermit(t)
	kermitConfig.Retries = 2
	sh, cl := newKermitShell(t, 1<<20)
	if st := sh.Exec(context.Background(), "kermit -s /README.txt"); st != 1 {
		t.Errorf("status %d", st)
	}
	out := cl.rest()
	if !strings.Contains(out, "kermit: timed out: too many retries; 0 files transferred (0 bytes)\r\n") {
		t.Errorf("output %q", out[max(len(out)-100, 0):])
	}
}

// A file over the quota is refused, by its length, before its data.
func TestKermitReceiveQuota(t *testing.T) {
	fastKermit(t)
	sh, cl := newKermitShell(t, 1<<20)
	sh.Cwd = "/upload"
	room := sh.S.Files().Quota() - sh.S.Files().Used()
	status := runAsync(sh, "kermit -r")
	res := kermit.Send(cl, kermit.Config{Timeout: time.Second, Quiet: -1}, []kermit.Source{
		memSource("huge", make([]byte, room+1)), memSource("small", []byte("ok")),
	})
	if res.Err != nil || res.Files[0].Err == nil || res.Files[1].Err != nil {
		t.Fatalf("client: %+v", res)
	}
	if st := <-status; st != 1 {
		t.Errorf("status %d", st)
	}
	if _, err := sh.S.Files().Stat("/upload/huge"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("huge: %v", err)
	}
	out := cl.rest()
	if !strings.Contains(out, "kermit: huge: ") || !strings.Contains(out, "kermit: received 1 file (2 bytes)") {
		t.Errorf("output %q", out[max(len(out)-200, 0):])
	}
}

func TestKermitUsage(t *testing.T) {
	sh, out := newShell(t)
	if got, st := run(t, sh, out, "kermit -h"); st != 0 || !strings.Contains(got, "kermit [-i] -s file") {
		t.Errorf("%d %q", st, got)
	}
	for _, bad := range []string{"kermit", "kermit -s", "kermit -x", "kermit file", "kermit -s /nope", "kermit -s /upload", "kermit -s a b -a c", "kermit -s -r /README.txt"} {
		if _, st := run(t, sh, out, bad); st == 0 {
			t.Errorf("%q: status 0", bad)
		}
	}
}

func itoa(n int) string { return strconv.Itoa(n) }
