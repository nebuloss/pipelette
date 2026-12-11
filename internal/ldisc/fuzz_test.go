package ldisc

import (
	"io"
	"testing"
)

// FuzzInput feeds arbitrary bytes in canonical and raw mode: no panic,
// and everything queued can be read back.
func FuzzInput(f *testing.F) {
	f.Add([]byte("ls -l\r"), false)
	f.Add([]byte("a\x16\x03\x7f\x17\x15\x12\x04\x03"), false)
	f.Add([]byte("\xc3\xa9\x7f\x13\x11\x0f"), true)
	f.Fuzz(func(t *testing.T, in []byte, raw bool) {
		m := Sane()
		if raw {
			m = MakeRaw(m)
		}
		l := New(io.Discard, m, nil)
		l.Input(in)
		l.Close()
		buf := make([]byte, 64)
		for i := 0; i < len(in)+8; i++ {
			if _, err := l.Read(buf); err == io.EOF && len(l.queue) == 0 {
				return
			}
		}
		if len(l.queue) != 0 {
			t.Fatalf("queue not drained: %d chunks left", len(l.queue))
		}
	})
}
