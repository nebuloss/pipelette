package scp

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/vfs"
)

// buffer is an unbounded pipe: the server never blocks writing to it, so
// a test that stops reading after an error cannot hang the server.
type buffer struct {
	mu     sync.Mutex
	cond   *sync.Cond
	b      []byte
	closed bool
}

func newBuffer() *buffer {
	b := &buffer{}
	b.cond = sync.NewCond(&b.mu)
	return b
}

func (b *buffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.b = append(b.b, p...)
	b.cond.Broadcast()
	return len(p), nil
}

func (b *buffer) Read(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for len(b.b) == 0 && !b.closed {
		b.cond.Wait()
	}
	if len(b.b) == 0 {
		return 0, io.EOF
	}
	n := copy(p, b.b)
	b.b = b.b[n:]
	return n, nil
}

func (b *buffer) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
	b.cond.Broadcast()
	return nil
}

type duplex struct {
	io.Reader
	io.Writer
}

// peer plays the scp client on the other end of the channel.
type peer struct {
	t      *testing.T
	fsys   *vfs.FS
	in     *bufio.Reader
	w      *io.PipeWriter
	status chan int
}

func start(t *testing.T, fsys *vfs.FS, cwd string, cmd string) *peer {
	t.Helper()
	sr, cw := io.Pipe()
	out := newBuffer()
	p := &peer{t: t, fsys: fsys, in: bufio.NewReader(out), w: cw, status: make(chan int, 1)}
	log := slog.New(slog.DiscardHandler)
	if testing.Verbose() {
		log = slog.New(slog.NewTextHandler(testWriter{t}, nil))
	}
	go func() {
		st := Run(context.Background(), strings.Fields(cmd), duplex{sr, out}, fsys, cwd, log)
		sr.CloseWithError(io.ErrClosedPipe)
		out.Close()
		p.status <- st
	}()
	t.Cleanup(func() { cw.Close() })
	return p
}

type testWriter struct{ t *testing.T }

func (w testWriter) Write(p []byte) (int, error) { w.t.Log(string(p)); return len(p), nil }

func seeded(quota int64) *vfs.FS { return vfs.Seed().Clone(quota) }

func (p *peer) send(s string) {
	p.t.Helper()
	if _, err := io.WriteString(p.w, s); err != nil {
		p.t.Fatalf("send %q: %v", s, err)
	}
}

// ack expects a 0 status byte.
func (p *peer) ack() {
	p.t.Helper()
	b, err := p.in.ReadByte()
	if err != nil {
		p.t.Fatalf("waiting for ack: %v", err)
	}
	if b != 0 {
		line, _ := p.in.ReadString('\n')
		p.t.Fatalf("got %d %q, want ack", b, line)
	}
}

// warning expects a 0x01 record and returns its text.
func (p *peer) warning() string {
	p.t.Helper()
	b, err := p.in.ReadByte()
	if err != nil {
		p.t.Fatalf("waiting for warning: %v", err)
	}
	line, _ := p.in.ReadString('\n')
	if b != 1 {
		p.t.Fatalf("got %d %q, want warning", b, line)
	}
	if !strings.HasPrefix(line, "scp: ") || !strings.HasSuffix(line, "\n") {
		p.t.Errorf("warning %q is not \"scp: ...\\n\"", line)
	}
	return strings.TrimSuffix(strings.TrimPrefix(line, "scp: "), "\n")
}

func (p *peer) wantWarning(substr string) {
	p.t.Helper()
	if got := p.warning(); !strings.Contains(got, substr) {
		p.t.Errorf("warning %q, want %q", got, substr)
	}
}

// exit closes the client's side and returns the exit status.
func (p *peer) exit() int {
	p.t.Helper()
	p.w.Close()
	return p.wait()
}

func (p *peer) wait() int {
	p.t.Helper()
	select {
	case st := <-p.status:
		return st
	case <-time.After(5 * time.Second):
		p.t.Fatal("scp did not exit")
	}
	return -1
}

func (p *peer) upload(rec, data string) {
	p.t.Helper()
	p.send(rec)
	p.ack()
	p.send(data + "\x00")
	p.ack()
}

func readFile(t *testing.T, fsys *vfs.FS, p string) string {
	t.Helper()
	b, err := fsys.ReadFile(p, 0)
	if err != nil {
		t.Fatalf("%s: %v", p, err)
	}
	return string(b)
}

func modeOf(t *testing.T, fsys *vfs.FS, p string) fs.FileMode {
	t.Helper()
	st, err := fsys.Stat(p)
	if err != nil {
		t.Fatalf("%s: %v", p, err)
	}
	return st.Mode()
}

func TestUploadFile(t *testing.T) {
	fsys := seeded(1 << 20)
	p := start(t, fsys, "/", "scp -t /upload")
	p.ack()
	p.upload("C0644 5 a.txt\n", "hello")
	p.upload("C0600 0 empty\n", "")
	if st := p.exit(); st != 0 {
		t.Errorf("exit %d", st)
	}
	if got := readFile(t, fsys, "/upload/a.txt"); got != "hello" {
		t.Errorf("content %q", got)
	}
	if m := modeOf(t, fsys, "/upload/a.txt"); m != 0o644 {
		t.Errorf("mode %v", m)
	}
	if got := readFile(t, fsys, "/upload/empty"); got != "" {
		t.Errorf("empty: %q", got)
	}
}

func TestUploadRelativeAndRenaming(t *testing.T) {
	fsys := seeded(1 << 20)
	// A target that does not exist names the file itself.
	p := start(t, fsys, "/upload", "scp -t renamed.txt")
	p.ack()
	p.upload("C0644 2 whatever\n", "hi")
	if st := p.exit(); st != 0 {
		t.Errorf("exit %d", st)
	}
	if got := readFile(t, fsys, "/upload/renamed.txt"); got != "hi" {
		t.Errorf("content %q", got)
	}
}

func TestAmbiguousTarget(t *testing.T) {
	p := start(t, seeded(0), "/", "scp -t /upload /tmp")
	p.wantWarning("ambiguous target")
	if st := p.wait(); st != 1 {
		t.Errorf("exit %d", st)
	}
}

func TestUploadUmaskAndExisting(t *testing.T) {
	fsys := seeded(1 << 20)
	fsys.WriteFile("/upload/old", []byte("previous content"), 0o600)
	p := start(t, fsys, "/", "scp -t /upload")
	p.ack()
	p.upload("C0777 1 x\n", "x")
	p.upload("C0644 3 old\n", "new")
	p.exit()
	if m := modeOf(t, fsys, "/upload/x"); m != 0o755 {
		t.Errorf("umask not applied: %v", m)
	}
	// Without -p an existing file keeps its mode; its content is replaced.
	if m := modeOf(t, fsys, "/upload/old"); m != 0o600 {
		t.Errorf("existing mode changed: %v", m)
	}
	if got := readFile(t, fsys, "/upload/old"); got != "new" {
		t.Errorf("content %q", got)
	}
}

func TestUploadTreePreserve(t *testing.T) {
	fsys := seeded(1 << 20)
	p := start(t, fsys, "/", "scp -r -p -d -t /upload")
	p.ack()
	t1 := time.Date(2000, 1, 2, 3, 4, 5, 0, time.UTC).Unix()
	t2 := time.Date(2010, 6, 7, 8, 9, 10, 0, time.UTC).Unix()
	p.send(fmt.Sprintf("T%d 0 %d 0\n", t1, t1))
	p.ack()
	p.send("D0750 0 tree\n")
	p.ack()
	p.send(fmt.Sprintf("T%d 0 %d 0\n", t2, t2))
	p.ack()
	p.upload("C0600 3 f.txt\n", "abc")
	p.send("D0500 0 ro\n")
	p.ack()
	p.upload("C0444 4 inside\n", "data")
	p.send("E\n")
	p.ack()
	p.send("E\n")
	p.ack()
	if st := p.exit(); st != 0 {
		t.Errorf("exit %d", st)
	}
	for path, want := range map[string]fs.FileMode{
		"/upload/tree":           fs.ModeDir | 0o750,
		"/upload/tree/f.txt":     0o600,
		"/upload/tree/ro":        fs.ModeDir | 0o500,
		"/upload/tree/ro/inside": 0o444,
	} {
		if m := modeOf(t, fsys, path); m != want {
			t.Errorf("%s: mode %v, want %v", path, m, want)
		}
	}
	if got := readFile(t, fsys, "/upload/tree/ro/inside"); got != "data" {
		t.Errorf("inside: %q", got)
	}
	st, _ := fsys.Stat("/upload/tree")
	if st.ModTime().Unix() != t1 {
		t.Errorf("dir mtime %v", st.ModTime())
	}
	st, _ = fsys.Stat("/upload/tree/f.txt")
	if st.ModTime().Unix() != t2 {
		t.Errorf("file mtime %v", st.ModTime())
	}
}

func TestUploadErrors(t *testing.T) {
	t.Run("read-only directory", func(t *testing.T) {
		fsys := seeded(1 << 20)
		p := start(t, fsys, "/", "scp -t /readonly")
		p.ack()
		p.send("C0644 1 x\n")
		p.wantWarning("/readonly/x: Permission denied")
		// The client skips the data and goes on with the next file.
		p.send("C0644 1 locked.txt\n")
		p.wantWarning("/readonly/locked.txt: Permission denied")
		if st := p.exit(); st != 1 {
			t.Errorf("exit %d", st)
		}
	})
	t.Run("quota", func(t *testing.T) {
		fsys := seeded(100)
		p := start(t, fsys, "/", "scp -t /upload")
		p.ack()
		p.send("C0644 1000 big\n")
		p.wantWarning("/upload/big: Disk quota exceeded")
		p.send("C0644 9223372036854775807 huge\n")
		p.wantWarning("quota exceeded")
		p.upload("C0644 2 small\n", "ok")
		if st := p.exit(); st != 1 {
			t.Errorf("exit %d", st)
		}
		if got := readFile(t, fsys, "/upload/small"); got != "ok" {
			t.Errorf("small: %q", got)
		}
	})
	t.Run("directory in the way", func(t *testing.T) {
		fsys := seeded(1 << 20)
		p := start(t, fsys, "/", "scp -r -t /")
		p.ack()
		p.send("C0644 1 upload\n")
		p.wantWarning("/upload: Is a directory")
		p.send("D0755 0 README.txt\n")
		p.wantWarning("/README.txt: Not a directory")
		if st := p.exit(); st != 1 {
			t.Errorf("exit %d", st)
		}
	})
	t.Run("target must be a directory", func(t *testing.T) {
		p := start(t, seeded(0), "/", "scp -d -t /README.txt")
		p.wantWarning("/README.txt: Not a directory")
		if st := p.wait(); st != 1 {
			t.Errorf("exit %d", st)
		}
	})
	t.Run("peer error then fatal", func(t *testing.T) {
		fsys := seeded(1 << 20)
		p := start(t, fsys, "/", "scp -t /upload")
		p.ack()
		p.send("\x01scp: something odd\n")
		p.upload("C0644 1 a\n", "a")
		p.send("\x02scp: giving up\n")
		if st := p.wait(); st != 1 {
			t.Errorf("exit %d", st)
		}
	})
	t.Run("lost connection in data", func(t *testing.T) {
		p := start(t, seeded(1<<20), "/", "scp -t /upload")
		p.ack()
		p.send("C0644 10 a\n")
		p.ack()
		p.send("abc")
		if st := p.exit(); st != 1 {
			t.Errorf("exit %d", st)
		}
	})
	t.Run("deep nesting", func(t *testing.T) {
		p := start(t, seeded(0), "/", "scp -r -t /upload")
		p.ack()
		for range maxDepth {
			p.send("D0755 0 d\n")
			p.ack()
		}
		p.send("D0755 0 d\n")
		p.wantWarning("protocol error: directory nesting too deep")
		if st := p.wait(); st != 1 {
			t.Errorf("exit %d", st)
		}
	})
}

// Every malformed record ends the transfer with a 0x01 message, as
// scp.c's SCREWUP and its file name check do.
func TestUploadFatalRecords(t *testing.T) {
	for _, tc := range []struct {
		args, rec, want string
	}{
		{"-r -t", "C0644 1 ../evil\n", "error: unexpected filename: ../evil"},
		{"-r -t", "C0644 1 ..\n", "error: unexpected filename: .."},
		{"-r -t", "C0644 1 .\n", "error: unexpected filename: ."},
		{"-r -t", "C0644 1 \n", "error: unexpected filename: "},
		{"-r -t", "C0644 1 a/b\n", "error: unexpected filename: a/b"},
		{"-t", "D0755 0 dir\n", "protocol error: received directory without -r"},
		{"-r -t", "C0x44 1 a\n", "protocol error: bad mode"},
		{"-r -t", "C0644 a\n", "protocol error: size not present"},
		{"-r -t", "C0644 99999999999999999999 a\n", "protocol error: size out of range"},
		{"-r -t", "\n", "protocol error: unexpected <newline>"},
		{"-r -t", "T1 0 1\n", "protocol error: atime.sec not delimited"},
		{"-r -t", "garbage from a broken client\n", "garbage from a broken client"},
		{"-r -t", strings.Repeat("x", maxLine+10) + "\n", "protocol error: line too long"},
	} {
		p := start(t, seeded(1<<20), "/", "scp "+tc.args+" /upload")
		p.ack()
		go io.WriteString(p.w, tc.rec)
		if got := p.warning(); got != tc.want {
			t.Errorf("%q: %q, want %q", tc.rec, got, tc.want)
		}
		if st := p.wait(); st != 1 {
			t.Errorf("%q: exit %d", tc.rec, st)
		}
	}
	// After a first good record, a bad one is "expected control record".
	p := start(t, seeded(1<<20), "/", "scp -t /upload")
	p.ack()
	p.upload("C0644 1 a\n", "a")
	go io.WriteString(p.w, "Xyz\n")
	p.wantWarning("protocol error: expected control record")
	p.wait()
}

// download plays scp.c's sink against "scp -f": it acks every record and
// returns the files received, keyed by path, and the warnings.
func (p *peer) download() (map[string]string, map[string]fs.FileMode, map[string]int64, []string) {
	p.t.Helper()
	files := map[string]string{}
	modes := map[string]fs.FileMode{}
	times := map[string]int64{}
	var warnings []string
	var dirs []string
	var mtime int64 = -1
	p.send("\x00")
	for {
		c, err := p.in.ReadByte()
		if err == io.EOF {
			break
		}
		if err != nil {
			p.t.Fatal(err)
		}
		line, err := p.in.ReadString('\n')
		if err != nil {
			p.t.Fatalf("record: %v", err)
		}
		line = string(c) + strings.TrimSuffix(line, "\n")
		if c == 1 {
			warnings = append(warnings, strings.TrimPrefix(line[1:], "scp: "))
			continue
		}
		rec, err := parseRecord(line)
		if err != nil {
			p.t.Fatalf("record %q: %v", line, err)
		}
		where := strings.Join(append(append([]string{}, dirs...), rec.name), "/")
		switch rec.kind {
		case 'T':
			mtime = rec.mtime
			p.send("\x00")
		case 'D':
			dirs = append(dirs, rec.name)
			modes[where] = rec.mode | fs.ModeDir
			times[where] = mtime
			p.send("\x00")
		case 'E':
			dirs = dirs[:len(dirs)-1]
			p.send("\x00")
		case 'C':
			p.send("\x00")
			data := make([]byte, rec.size)
			if _, err := io.ReadFull(p.in, data); err != nil {
				p.t.Fatal(err)
			}
			if b, _ := p.in.ReadByte(); b != 0 {
				line, _ := p.in.ReadString('\n')
				warnings = append(warnings, strings.TrimPrefix(strings.TrimSuffix(line, "\n"), "scp: "))
			}
			files[where] = string(data)
			modes[where] = rec.mode
			times[where] = mtime
			p.send("\x00")
		}
		if rec.kind != 'T' {
			mtime = -1
		}
	}
	return files, modes, times, warnings
}

func TestDownloadFile(t *testing.T) {
	fsys := seeded(0)
	p := start(t, fsys, "/", "scp -f /README.txt /one-byte")
	files, modes, _, warnings := p.download()
	if st := p.wait(); st != 0 || len(warnings) > 0 {
		t.Fatalf("exit %d, warnings %q", st, warnings)
	}
	if files["README.txt"] != readFile(t, fsys, "/README.txt") || len(files["one-byte"]) != 1 {
		t.Errorf("files %q", files)
	}
	if modes["README.txt"] != 0o644 {
		t.Errorf("mode %v", modes["README.txt"])
	}
}

// The exact bytes of a download, as scp.c's source sends them.
func TestDownloadWire(t *testing.T) {
	fsys := vfs.New(0)
	fsys.WriteFile("/f", []byte("hi"), 0o640)
	fsys.Chtimes("/f", time.Unix(1234567890, 0))
	p := start(t, fsys, "/", "scp -p -f f")
	p.send("\x00")
	for _, want := range []string{"T1234567890 0 1234567890 0\n", "C0640 2 f\n", "hi\x00"} {
		got := make([]byte, len(want))
		if _, err := io.ReadFull(p.in, got); err != nil || string(got) != want {
			t.Fatalf("got %q (%v), want %q", got, err, want)
		}
		p.send("\x00")
	}
	if st := p.exit(); st != 0 {
		t.Errorf("exit %d", st)
	}
}

func TestDownloadRecursivePreserve(t *testing.T) {
	fsys := seeded(0)
	p := start(t, fsys, "/", "scp -r -p -f /names /deep")
	files, modes, times, warnings := p.download()
	if st := p.wait(); st != 0 || len(warnings) > 0 {
		t.Fatalf("exit %d, warnings %q", st, warnings)
	}
	list, _ := fsys.List("/names")
	for _, e := range list {
		if got := files["names/"+e.Name()]; got != readFile(t, fsys, "/names/"+e.Name()) {
			t.Errorf("%s: %q", e.Name(), got)
		}
	}
	const bottom = "deep/1/2/3/4/5/6/7/8/9/10/11/12/13/14/15/16/bottom.txt"
	if files[bottom] != readFile(t, fsys, "/"+bottom) {
		t.Errorf("bottom: %q", files[bottom])
	}
	seed := time.Date(1978, 8, 1, 12, 0, 0, 0, time.UTC).Unix()
	if times[bottom] != seed || times["deep/1"] != seed {
		t.Errorf("times %d %d", times[bottom], times["deep/1"])
	}
	if modes["deep"] != fs.ModeDir|0o755 {
		t.Errorf("deep mode %v", modes["deep"])
	}
}

func TestDownloadBig(t *testing.T) {
	fsys := seeded(0)
	p := start(t, fsys, "/big", "scp -f 10MiB.bin")
	files, _, _, _ := p.download()
	p.wait()
	want := make([]byte, 10<<20)
	vfs.BinaryPattern(0, want)
	if !bytes.Equal([]byte(files["10MiB.bin"]), want) {
		t.Errorf("10MiB.bin differs (%d bytes)", len(files["10MiB.bin"]))
	}
}

func TestDownloadErrors(t *testing.T) {
	fsys := seeded(0)
	fsys.WriteFile("/upload/secret", []byte("x"), 0o200)
	fsys.WriteFile("/upload/new\nline", []byte("x"), 0o644)
	fsys.Mkdir("/upload/closed", 0o300)
	// The operands are given by hand: one holds a newline.
	sr, cw := io.Pipe()
	out := newBuffer()
	done := make(chan int, 1)
	args := []string{"scp", "-f", "/nope", "/big", "/upload/secret", "/upload/new\nline", "/README.txt"}
	go func() {
		done <- Run(context.Background(), args, duplex{sr, out}, fsys, "/", nil)
		out.Close()
	}()
	q := &peer{t: t, fsys: fsys, in: bufio.NewReader(out), w: cw, status: done}
	files, _, _, warnings := q.download()
	want := []string{
		"/nope: No such file or directory",
		"/big: not a regular file",
		"/upload/secret: Permission denied",
		"/upload/new\nline: skipping, filename contains a newline",
	}
	want[3] = strings.ReplaceAll(want[3], "\n", " ")
	if fmt.Sprint(warnings) != fmt.Sprint(want) {
		t.Errorf("warnings\n got %q\nwant %q", warnings, want)
	}
	if _, ok := files["README.txt"]; !ok {
		t.Error("the good operand was not sent")
	}
	if st := q.wait(); st != 1 {
		t.Errorf("exit %d", st)
	}

	p := start(t, fsys, "/", "scp -r -f /upload/closed")
	_, _, _, warnings = p.download()
	if len(warnings) != 1 || warnings[0] != "/upload/closed: Permission denied" {
		t.Errorf("unreadable dir: %q", warnings)
	}
}

// A client refusing a file (0x01 after C) makes the server skip it.
func TestDownloadPeerRefuses(t *testing.T) {
	p := start(t, seeded(0), "/", "scp -f /lines.txt /one-byte")
	p.send("\x00")
	line, _ := p.in.ReadString('\n')
	if !strings.HasPrefix(line, "C0644 ") {
		t.Fatalf("record %q", line)
	}
	p.send("\x01scp: no thanks\n")
	line, _ = p.in.ReadString('\n')
	if line != "C0644 1 one-byte\n" {
		t.Fatalf("next record %q", line)
	}
	p.send("\x00")
	b := make([]byte, 2)
	io.ReadFull(p.in, b)
	p.send("\x00")
	if st := p.exit(); st != 1 {
		t.Errorf("exit %d", st)
	}
}

func TestDownloadGlob(t *testing.T) {
	fsys := seeded(0)
	p := start(t, fsys, "/names", "scp -f *.txt /unicode/[cr]*")
	files, _, _, warnings := p.download()
	if len(warnings) > 0 {
		t.Fatal(warnings)
	}
	var names []string
	for n := range files {
		names = append(names, n)
	}
	list, _ := fsys.List("/names")
	n := 0
	for _, e := range list {
		if strings.HasSuffix(e.Name(), ".txt") && !strings.HasPrefix(e.Name(), ".") {
			n++
			if _, ok := files[e.Name()]; !ok {
				t.Errorf("%s not sent", e.Name())
			}
		}
	}
	if len(files) != n+2 || files["combining-é.txt"] == "" || files["rtl-עברית.txt"] == "" {
		t.Errorf("sent %q", names)
	}
	p.wait()

	// No match: the pattern is kept, and reported missing.
	p = start(t, fsys, "/", "scp -f /names/*.none")
	_, _, _, warnings = p.download()
	if len(warnings) != 1 || warnings[0] != "/names/*.none: No such file or directory" {
		t.Errorf("warnings %q", warnings)
	}
}

func TestUsage(t *testing.T) {
	for cmd, want := range map[string]string{
		"scp /x":       "usage: scp",
		"scp -z -t /x": "unknown option -- z",
		"scp":          "usage: scp",
	} {
		p := start(t, seeded(0), "/", cmd)
		p.wantWarning(want)
		if st := p.wait(); st != 1 {
			t.Errorf("%s: exit %d", cmd, st)
		}
	}
}

func TestContextCancel(t *testing.T) {
	sr, cw := io.Pipe()
	defer cw.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() {
		done <- Run(ctx, []string{"scp", "-t", "/upload"}, closer{duplex{sr, io.Discard}, sr}, seeded(0), "/", nil)
	}()
	cancel()
	select {
	case st := <-done:
		if st != 0 && st != 1 {
			t.Errorf("exit %d", st)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run ignored the context")
	}
}

type closer struct {
	io.ReadWriter
	r *io.PipeReader
}

func (c closer) Close() error { return c.r.Close() }

func TestParseRecord(t *testing.T) {
	for _, tc := range []struct {
		line string
		want record
		err  string
	}{
		{"C0644 12 a b.txt", record{kind: 'C', mode: 0o644, size: 12, name: "a b.txt"}, ""},
		{"D0755 0 dir", record{kind: 'D', mode: 0o755, name: "dir"}, ""},
		{"C7777 0 x", record{kind: 'C', mode: 0o7777, name: "x"}, ""},
		{"E", record{kind: 'E'}, ""},
		{"T1 2 3 4", record{kind: 'T', mtime: 1, atime: 3, timesOK: true}, ""},
		{"T99999999999999999999 0 1 0", record{kind: 'T', mtime: math.MaxInt64, atime: 1}, ""},
		{"T1 1000000 3 4", record{}, "protocol error: mtime.usec not delimited"},
		{"T 1 2 3", record{}, "protocol error: mtime.sec not present"},
		{"T1 2 3 4 ", record{}, "protocol error: atime.usec not delimited"},
		{"C064 1 a", record{}, "protocol error: bad mode"},
		{"C06440 1 a", record{}, "protocol error: mode not delimited"},
		{"C0644 1a", record{}, "protocol error: size not delimited"},
		{"C0644 -1 a", record{}, "protocol error: size not present"},
		{"C0644 1 ", record{}, "error: unexpected filename: "},
		{"X", record{}, "protocol error: expected control record"},
		{"", record{}, "protocol error: expected control record"},
	} {
		got, err := parseRecord(tc.line)
		if tc.err != "" {
			if err == nil || err.Error() != tc.err {
				t.Errorf("%q: %v, want %s", tc.line, err, tc.err)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("%q: %+v %v, want %+v", tc.line, got, err, tc.want)
		}
	}
}

func FuzzParseRecord(f *testing.F) {
	for _, s := range []string{"C0644 12 a", "D0755 0 d", "E", "T1 0 2 0", "C0644 1 ..", "T1 1 1", "C9"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, line string) {
		r, err := parseRecord(line)
		if err != nil {
			return
		}
		switch r.kind {
		case 'C', 'D':
			if r.name == "" || r.name == "." || r.name == ".." || strings.Contains(r.name, "/") {
				t.Fatalf("accepted name %q", r.name)
			}
			if r.size < 0 || r.mode > 0o7777 {
				t.Fatalf("size %d mode %o", r.size, r.mode)
			}
			// What parses formats back to the same line.
			back := fmt.Sprintf("%c%04o %s %s", r.kind, r.mode, strconv.FormatInt(r.size, 10), r.name)
			if back != line && !strings.HasPrefix(line[6:], "0") {
				t.Fatalf("%q reformats as %q", line, back)
			}
		case 'E', 'T':
		default:
			t.Fatalf("kind %q", r.kind)
		}
	})
}

// FuzzSink feeds arbitrary bytes to "scp -r -t": no panic, no hang,
// and nothing written outside the target directory.
func FuzzSink(f *testing.F) {
	f.Add([]byte("C0644 5 a.txt\nhello\x00"))
	f.Add([]byte("D0755 0 d\nT1 0 1 0\nC0600 1 x\nx\x00E\nE\n"))
	f.Add([]byte("C0644 1 ../x\n"))
	f.Add([]byte("\x01scp: oops\n\x02x\n"))
	seed := vfs.Seed()
	f.Fuzz(func(t *testing.T, in []byte) {
		fsys := seed.Clone(1 << 16)
		Run(context.Background(), []string{"scp", "-r", "-p", "-t", "/upload"}, duplex{bytes.NewReader(in), io.Discard}, fsys, "/", nil)
		root, _ := fsys.List("/")
		before, _ := seed.List("/")
		if len(root) != len(before) {
			t.Fatalf("entries created outside /upload")
		}
	})
}

func TestSourceWinsAndTrailingSlash(t *testing.T) {
	// scp.c tests -f before -t; operands lose their trailing slashes.
	p := start(t, seeded(0), "/", "scp -t -r -f /deep/1/2/3/")
	files, modes, _, warnings := p.download()
	if st := p.wait(); st != 0 || len(warnings) > 0 {
		t.Fatalf("exit %d %q", st, warnings)
	}
	if modes["3"] != fs.ModeDir|0o755 || len(files) != 1 {
		t.Errorf("modes %v files %d", modes, len(files))
	}
}

func TestUploadExistingDirMode(t *testing.T) {
	for _, preserve := range []bool{false, true} {
		fsys := seeded(1 << 20)
		fsys.Mkdir("/upload/d", 0o700)
		cmd := "scp -r -t /upload"
		want := fs.ModeDir | 0o700
		if preserve {
			cmd = "scp -r -p -t /upload"
			want = fs.ModeDir | 0o751
		}
		p := start(t, fsys, "/", cmd)
		p.ack()
		p.send("D0751 0 d\n")
		p.ack()
		p.send("E\n")
		p.ack()
		p.exit()
		if m := modeOf(t, fsys, "/upload/d"); m != want {
			t.Errorf("-p=%v: mode %v, want %v", preserve, m, want)
		}
	}
}
