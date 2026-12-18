package session

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/nebuloss/pipelette/internal/charset"
	"github.com/nebuloss/pipelette/internal/ldisc"
	"github.com/nebuloss/pipelette/internal/termio"
)

type lockedBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func set(t *testing.T, name string) *charset.Set {
	t.Helper()
	cs, ok := charset.Lookup(name)
	if !ok {
		t.Fatalf("no set %s", name)
	}
	return cs
}

// Output goes out in the set, input comes in as UTF-8; the watchers see
// UTF-8.
func TestTranslation(t *testing.T) {
	out := &lockedBuf{}
	s := New(Params{Protocol: "test", Output: out, Charset: set(t, "iso-8859-15")})
	if _, err := s.Write([]byte("Crème œuvre 25 € ☺\n")); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "Cr\xe8me \xbduvre 25 \xa4 ?\r\n" {
		t.Errorf("wire %q", got)
	}
	if past, _, stop := s.Watch(); !strings.Contains(string(past), "Crème œuvre 25 €") {
		t.Errorf("watchers saw %q", past)
	} else {
		stop()
	}
	s.Input([]byte("\xe9\xbd\n"))
	line, err := s.ReadLine()
	if err != nil || line != "éœ" {
		t.Errorf("read %q, %v", line, err)
	}
	if missing, undefined := s.CharsetCounts(); missing != 1 || undefined != 0 {
		t.Errorf("counts %d %d", missing, undefined)
	}
}

// ERASE removes one character, one byte on the wire, whatever IUTF8:
// what a tty without IUTF8 does on a single-byte set.
func TestEraseInSingleByteSet(t *testing.T) {
	out := &lockedBuf{}
	s := New(Params{Protocol: "test", Output: out, Charset: set(t, "iso-8859-1")})
	s.Input([]byte("caf\xe9\x7f\x7fx\n"))
	line, _ := s.ReadLine()
	if line != "cax" {
		t.Errorf("line %q", line)
	}
	// The echo: é as one byte, each erase one backspace-space-backspace.
	if got := out.String(); !strings.Contains(got, "caf\xe9\b \b\b \bx") {
		t.Errorf("echo %q", got)
	}
}

func TestUndefinedBytes(t *testing.T) {
	s := New(Params{Protocol: "test", Output: &lockedBuf{}, Charset: set(t, "cp1252")})
	s.Input([]byte("a\x81\n"))
	line, _ := s.ReadLine()
	if line != "a\uFFFD" {
		t.Errorf("line %q", line)
	}
	if _, undefined := s.CharsetCounts(); undefined != 1 {
		t.Errorf("undefined %d", undefined)
	}
}

// The wire's own bytes, untranslated, while a program asks for them.
func TestWireBytes(t *testing.T) {
	out := &lockedBuf{}
	s := New(Params{Protocol: "test", Output: out, Charset: set(t, "iso-8859-1")})
	s.LD().SetModes(ldisc.MakeRaw(s.LD().Modes()))
	s.SetWireInput(true)
	s.SetWireOutput(true)
	s.Input([]byte{0xc3, 0xa9})
	buf := make([]byte, 8)
	n, _ := s.Read(buf)
	if !bytes.Equal(buf[:n], []byte{0xc3, 0xa9}) {
		t.Errorf("read % x", buf[:n])
	}
	s.Write([]byte("é"))
	if got := out.String(); got != "\xc3\xa9" {
		t.Errorf("wrote %q", got)
	}
}

// A character split between two writes is sent whole.
func TestSplitWrites(t *testing.T) {
	out := &lockedBuf{}
	s := New(Params{Protocol: "test", Output: out, Charset: set(t, "cp437")})
	b := []byte("┌")
	s.Write(b[:1])
	s.Write(b[1:])
	if got := out.String(); got != "\xda" {
		t.Errorf("wrote %q", got)
	}
}

type recDriver struct {
	written []byte
	reads   [][]byte
}

func (d *recDriver) ReadRecord(ctx context.Context, o termio.ReadOpts) (termio.Record, error) {
	r := d.reads[0]
	d.reads = d.reads[1:]
	return termio.Record{Data: r}, nil
}

func (d *recDriver) WriteRecord(data []byte, cc termio.CarriageControl) error {
	d.written = append(d.written, data...)
	return nil
}

// A protocol that reads records (NS/VT) gets them in the set too.
func TestRecordDriver(t *testing.T) {
	d := &recDriver{reads: [][]byte{[]byte("caf\xe9"), []byte("\xe9")}}
	s := New(Params{Protocol: "test", Output: &lockedBuf{}, Driver: d, Charset: set(t, "hp-roman8")})
	if err := s.WriteRecord([]byte("é"), termio.CarriageControl(0)); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(d.written, []byte{0xc5}) {
		t.Errorf("record % x", d.written)
	}
	rec, _ := s.ReadRecord(context.Background(), termio.ReadOpts{})
	if string(rec.Data) != "cafÕ" {
		t.Errorf("read %q", rec.Data)
	}
	rec, _ = s.ReadRecord(context.Background(), termio.ReadOpts{Binary: true})
	if !bytes.Equal(rec.Data, []byte{0xe9}) {
		t.Errorf("binary read % x", rec.Data)
	}
}

func TestSetCharsetTells(t *testing.T) {
	var got []string
	s := New(Params{Protocol: "test", Output: &lockedBuf{}, OnCharset: func(cs *charset.Set) { got = append(got, cs.ID) }})
	s.SetCharset(set(t, "koi8-r"))
	if strings.Join(got, ",") != "utf-8,koi8-r" || s.Charset().ID != "koi8-r" {
		t.Errorf("told %v", got)
	}
}
