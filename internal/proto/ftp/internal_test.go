package ftp

import (
	"bufio"
	"bytes"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/vfs"
)

func TestParsePorts(t *testing.T) {
	for in, want := range map[string][2]int{"": {0, 0}, "40000-40100": {40000, 40100}, "2121": {2121, 2121}, " 1 - 2 ": {1, 2}} {
		lo, hi, err := parsePorts(in)
		if err != nil || lo != want[0] || hi != want[1] {
			t.Errorf("%q: %d %d %v", in, lo, hi, err)
		}
	}
	for _, in := range []string{"0", "65536", "2-1", "x", "1-", "-"} {
		if _, _, err := parsePorts(in); err == nil {
			t.Errorf("%q accepted", in)
		}
	}
}

func TestSplitListArgs(t *testing.T) {
	for in, want := range map[string][2]string{
		"":               {"", ""},
		"-la":            {"la", ""},
		"-l -a /x":       {"la", "/x"},
		"/with spaces":   {"", "/with spaces"},
		"-a with spaces": {"a", "with spaces"},
	} {
		o, p := splitListArgs(in)
		if o != want[0] || p != want[1] {
			t.Errorf("%q: %q %q", in, o, p)
		}
	}
}

func TestLsLine(t *testing.T) {
	f := vfs.New(0)
	f.WriteFile("/a", []byte("hello"), 0o640)
	mod := time.Date(2026, 3, 4, 5, 6, 0, 0, time.UTC)
	f.Chtimes("/a", mod)
	st, _ := f.Stat("/a")
	if got := lsLine(st, "a", mod.Add(time.Hour)); got != "-rw-r-----   1 ftp      ftp             5 Mar  4 05:06 a" {
		t.Errorf("recent: %q", got)
	}
	if got := lsLine(st, "a", mod.AddDate(1, 0, 0)); got != "-rw-r-----   1 ftp      ftp             5 Mar  4  2026 a" {
		t.Errorf("old: %q", got)
	}
}

// RFC 959 3.1.1.1: in TYPE A, end of line is CR LF on the wire.
func TestASCII(t *testing.T) {
	for in, want := range map[string]string{
		"":             "",
		"a\nb\n":       "a\r\nb\r\n",
		"a\r\nb":       "a\r\nb",
		"\n\n":         "\r\n\r\n",
		"cr\ronly\r\n": "cr\ronly\r\n",
	} {
		var t1 toCRLF
		if got := string(t1.conv(nil, []byte(in))); got != want {
			t.Errorf("to CR LF %q: %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"a\r\nb\r\n": "a\nb\n",
		"a\rb":       "a\rb",
		"a\r":        "a\r",
		"\r\r\n":     "\r\n",
		"a\nb":       "a\nb",
	} {
		var f fromCRLF
		if got := string(f.flush(f.conv(nil, []byte(in)))); got != want {
			t.Errorf("from CR LF %q: %q, want %q", in, got, want)
		}
	}
}

// split converts in pieces cut at every position, which must not change
// the result.
func FuzzASCII(f *testing.F) {
	for _, s := range []string{"a\nb", "a\r\nb\r", "\r\r\n\n", ""} {
		f.Add([]byte(s), 1)
	}
	f.Fuzz(func(t *testing.T, in []byte, cut int) {
		if cut < 0 || cut > len(in) {
			cut = len(in) / 2
		}
		var a, b toCRLF
		whole := a.conv(nil, in)
		parts := b.conv(b.conv(nil, in[:cut]), in[cut:])
		if !bytes.Equal(whole, parts) {
			t.Fatalf("to CR LF depends on the cut: %q %q", whole, parts)
		}
		var c, d fromCRLF
		back := c.flush(c.conv(nil, whole))
		backParts := d.flush(d.conv(d.conv(nil, whole[:min(cut, len(whole))]), whole[min(cut, len(whole)):]))
		if !bytes.Equal(back, backParts) {
			t.Fatalf("from CR LF depends on the cut: %q %q", back, backParts)
		}
		if !bytes.Contains(in, []byte("\r")) && !bytes.Equal(back, in) {
			t.Fatalf("round trip of %q gave %q", in, back)
		}
	})
}

// Every TYPE A restart marker resumes the wire stream exactly there.
func FuzzASCIIOffset(f *testing.F) {
	f.Add([]byte("one\ntwo\r\nthree\n"))
	f.Add([]byte("\n\n\r"))
	f.Fuzz(func(t *testing.T, in []byte) {
		fs := vfs.New(0)
		if err := fs.WriteFile("/f", in, 0o644); err != nil {
			t.Fatal(err)
		}
		var c toCRLF
		wire := c.conv(nil, in)
		if n, err := asciiSize(fs, "/f", int64(len(in))); err != nil || n != int64(len(wire)) {
			t.Fatalf("asciiSize %d %v, want %d", n, err, len(wire))
		}
		for k := 0; k <= len(wire)+1; k++ {
			off, mid, err := asciiOffset(fs, "/f", int64(len(in)), int64(k))
			if err != nil {
				t.Fatal(err)
			}
			if k > len(wire) {
				if off <= int64(len(in)) {
					t.Fatalf("marker %d past the end gave %d", k, off)
				}
				continue
			}
			r := toCRLF{prevCR: mid}
			if got := r.conv(nil, in[off:]); !bytes.Equal(got, wire[k:]) {
				t.Fatalf("marker %d: offset %d mid %v gives %q, want %q", k, off, mid, got, wire[k:])
			}
		}
	})
}

// The control connection reader: any bytes, no panic, lines bounded.
func FuzzReadLine(f *testing.F) {
	f.Add([]byte("USER x\r\n"))
	f.Add([]byte("\xff\xfd\x01\xff\xf4\xff\xf2ABOR\r\n"))
	f.Add([]byte("A\xff\xffB\n"))
	f.Fuzz(func(t *testing.T, in []byte) {
		r := bufio.NewReader(bytes.NewReader(in))
		for {
			l, err := readLine(r, func(byte, byte) {})
			if err != nil {
				return
			}
			if len(l.text) > maxLine {
				t.Fatalf("line of %d bytes", len(l.text))
			}
		}
	})
}

func TestReadLine(t *testing.T) {
	var refused [][2]byte
	r := bufio.NewReader(strings.NewReader("NO\xff\xffOP\r\n\xff\xfb\x18\xff\xf4\xffABOR\r\nLF only\n"))
	refuse := func(v, o byte) { refused = append(refused, [2]byte{v, o}) }
	for _, want := range []string{"NO\xffOP", "ABOR", "LF only"} {
		l, err := readLine(r, refuse)
		if err != nil || l.text != want {
			t.Errorf("got %q %v, want %q", l.text, err, want)
		}
	}
	if len(refused) != 1 || refused[0] != [2]byte{will, 0x18} {
		t.Errorf("negotiation seen: %v", refused)
	}
}

// Commands sent during a transfer wait in memory up to maxPending; the
// others wait in the connection.
func TestPendingBounded(t *testing.T) {
	ctl, peer := net.Pipe()
	defer ctl.Close()
	defer peer.Close()
	go io.Copy(io.Discard, peer)
	dc, dpeer := net.Pipe()
	defer dpeer.Close()
	c := &conn{c: ctl, lines: make(chan line, 16), pasv: &passive{ch: make(chan accepted, 1)}}
	c.pasv.ch <- accepted{c: dc}
	sent := make(chan struct{})
	go func() {
		defer close(sent)
		for range 10 * maxPending {
			c.lines <- line{text: "NOOP"}
		}
	}()
	release := make(chan struct{})
	go func() {
		select {
		case <-sent:
		case <-time.After(500 * time.Millisecond):
		}
		close(release)
	}()
	c.transfer("mark", func(io.ReadWriter, *transfer) error {
		<-release
		return nil
	})
	if len(c.pending) > maxPending {
		t.Errorf("%d commands kept during the transfer, more than %d", len(c.pending), maxPending)
	}
	go func() {
		for range c.lines {
		}
	}()
}
