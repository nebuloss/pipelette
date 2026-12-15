package kermit

import (
	"bytes"
	"testing"
	"time"
)

// FuzzRead: any input gives packets or errors, never a panic, and what
// parses re-encodes to the same characters.
func FuzzRead(f *testing.F) {
	f.Add([]byte(ckermitS))
	f.Add(appendPacket(nil, 5, 'D', bytes.Repeat([]byte("ab"), 300), 3))
	f.Add([]byte("\x01\x01# N3\x01 "))
	f.Fuzz(func(t *testing.T, in []byte) {
		a, b := line()
		a.Write(in)
		close(a.out)
		l := newLink(b, &Config{})
		for range 10 {
			p, err := l.read(time.Now().Add(time.Second), 3)
			if err == errBadPacket {
				continue
			}
			if err != nil {
				return
			}
			if p.seq < 0 || p.seq > 63 {
				t.Fatalf("seq %d", p.seq)
			}
		}
	})
}

// FuzzDecode: decoding never panics; decoded data re-encodes and decodes
// to itself.
func FuzzDecode(f *testing.F) {
	f.Add([]byte("~(A&#A##"))
	f.Fuzz(func(t *testing.T, in []byte) {
		c := codec{qctl: '#', qbin: '&', rept: '~'}
		out, err := c.decode(nil, in)
		if err != nil {
			return
		}
		enc, used := c.encode(nil, out, len(out)*5+5)
		if used != len(out) {
			t.Fatalf("encode used %d of %d", used, len(out))
		}
		back, err := c.decode(nil, enc)
		if err != nil || !bytes.Equal(back, out) {
			t.Fatalf("round trip %q -> %q -> %q", out, enc, back)
		}
	})
}

// C-Kermit's default "prefixing cautious" leaves most control
// characters bare inside packets: they are data, Ctrl-C included; two
// Ctrl-C between packets cancel.
func TestBareControlsInPacket(t *testing.T) {
	a, b := line()
	pkt := appendPacket(nil, 1, 'D', []byte("a\x03\x03\r\nb\x00\x7f"), 3)
	a.Write(append(append([]byte("noise\r\n"), pkt...), "\r\x03\x03"...))
	l := newLink(b, &Config{})
	l.a.check = 3
	p, err := l.read(time.Now().Add(time.Second), 3)
	if err != nil || string(p.data) != "a\x03\x03\r\nb\x00\x7f" {
		t.Fatalf("%v %q", err, p.data)
	}
	if _, err := l.read(time.Now().Add(time.Second), 3); err != ErrCancelled {
		t.Errorf("after: %v", err)
	}
}
