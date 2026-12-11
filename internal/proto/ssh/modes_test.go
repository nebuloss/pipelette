package ssh

import (
	"encoding/binary"
	"strings"
	"testing"

	"github.com/nebuloss/pipelette/internal/ldisc"
)

func encode(pairs ...[2]uint32) []byte {
	var b []byte
	for _, p := range pairs {
		b = append(b, byte(p[0]))
		b = binary.BigEndian.AppendUint32(b, p[1])
	}
	return append(b, 0)
}

func TestModes(t *testing.T) {
	enc := encode([2]uint32{3, 8}, [2]uint32{1, 255}, [2]uint32{53, 0}, [2]uint32{42, 1},
		[2]uint32{128, 9600}, [2]uint32{91, 1}, [2]uint32{72, 0})
	r, err := applyModes(ldisc.Sane(), enc)
	if err != nil {
		t.Fatal(err)
	}
	m := r.modes
	if m.CC[ldisc.VERASE] != 8 || m.CC[ldisc.VINTR] != ldisc.Disabled || m.Has(ldisc.ECHO) || !m.Has(ldisc.IUTF8) || m.Has(ldisc.ONLCR) {
		t.Errorf("modes %s", m)
	}
	if r.ispeed != 9600 {
		t.Errorf("ispeed %d", r.ispeed)
	}
	s := strings.Join(r.summary, " ")
	for _, want := range []string{"erase=^H", "intr=<undef>", "-echo", "iutf8", "cs8=1(ignored)"} {
		if !strings.Contains(s, want) {
			t.Errorf("summary %q lacks %q", s, want)
		}
	}
	// Opcodes from 160 stop parsing (RFC 4254 section 8).
	r, err = applyModes(ldisc.Sane(), append([]byte{200, 0, 0, 0, 1}, encode([2]uint32{53, 0})...))
	if err != nil || !r.modes.Has(ldisc.ECHO) {
		t.Errorf("undefined opcode not a stop: %v", err)
	}
	if _, err := applyModes(ldisc.Sane(), []byte{53, 0, 0}); err == nil {
		t.Error("truncated modes accepted")
	}
}

func FuzzModes(f *testing.F) {
	f.Add(encode([2]uint32{3, 8}, [2]uint32{53, 1}))
	f.Fuzz(func(t *testing.T, b []byte) { applyModes(ldisc.Sane(), b) })
}
