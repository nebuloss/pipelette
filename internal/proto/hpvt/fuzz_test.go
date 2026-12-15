package hpvt

import (
	"bytes"
	"errors"
	"testing"
)

// FuzzReadMessage feeds any byte stream to the message reader and the
// decoders of what the client sends: no panic, no message out of bounds.
func FuzzReadMessage(f *testing.F) {
	for _, s := range [][]byte{
		readRequest(1, 1).encode(),
		{0x00, 0x10, 0x02, 0x03, 0x00, 0x00, 0x00, 0x04, 0x80, 0x00, 0x80, 0x00, 0x00, 0x02, 'l', 's'},
		{0x00, 0x0e, 0x02, 0x03, 0xa5, 0x00, 0x00, 0x05, 0x40, 0x00, 0x04, 0x00, 0xff, 0xff},
		{0x00, 0x0a, 0x02, 0x06, 0x00, 0x00, 0x00, 0x02, 0x00, 0x01},
		append([]byte{0x00, 0x47, 0x02, 0x00, 0x00, 0x00, 0x00, 0x01, 0x01, 0x00, 0x00, 0x04, 0x20, 0x20, 0x20, 0x20, 0x20, 0x20, 0x00, 0x03, 'P', 'C', '1'}, make([]byte, 48)...),
		{0x00, 0x08},
		{0xff, 0xff, 0x02},
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		r := bytes.NewReader(b)
		for {
			m, err := readMessage(r)
			if err != nil && !errors.Is(err, errProtocol) {
				return
			}
			if n := headerLen + len(m.body); n > maxMessage || n < headerLen {
				t.Fatalf("message of %d bytes", n)
			}
			if rc, err := readCompletion(m); err == nil && len(rc.data) > len(m.body) {
				t.Fatalf("completion data %d > body %d", len(rc.data), len(m.body))
			}
			_ = tmNodeName(m)
			_ = m.u16(8)
			if got, err := readMessage(bytes.NewReader(m.encode())); err == nil && got.id != m.id {
				t.Fatalf("re-encoding changed the id")
			}
		}
	})
}
