package ebcdic

import (
	"bytes"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	if got := Encode("Az 0$é"); !bytes.Equal(got, []byte{0xC1, 0xA9, 0x40, 0xF0, 0x5B, 0x51}) {
		t.Errorf("Encode: % x", got)
	}
	if got := Decode([]byte{0xC8, 0x85, 0x93, 0x93, 0x96, 0x00}); got != "Hello" {
		t.Errorf("Decode: %q", got)
	}
	for i := 1; i < 256; i++ {
		if got := Encode(Decode([]byte{byte(i)})); !bytes.Equal(got, []byte{byte(i)}) {
			t.Errorf("0x%02X does not round-trip: % x", i, got)
		}
	}
	if got := Encode("€"); !bytes.Equal(got, Encode("?")) {
		t.Errorf("a character CP037 lacks: % x", got)
	}
}
