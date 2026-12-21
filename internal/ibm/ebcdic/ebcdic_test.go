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

// Every page holds 256 code points and round-trips; the national
// characters sit where IBM puts them.
func TestPages(t *testing.T) {
	if len(Names()) != 21 || Names()[0] != "037" || Names()[20] != "1149" {
		t.Errorf("pages: %v", Names())
	}
	for _, n := range Names() {
		p := MustLookup(n)
		if p.Title == "" {
			t.Errorf("%s: no title", n)
		}
		for i := 1; i < 256; i++ {
			if got := p.Encode(p.Decode([]byte{byte(i)})); !bytes.Equal(got, []byte{byte(i)}) {
				t.Errorf("%s: 0x%02X does not round-trip: % x", n, i, got)
			}
		}
	}
	for _, c := range []struct {
		page string
		b    byte
		r    rune
	}{
		{"297", 0x7C, 'à'}, {"297", 0x4A, '°'}, {"1147", 0x9F, '€'}, {"273", 0x4A, 'Ä'},
		{"285", 0x5B, '£'}, {"1047", 0xAD, '['}, {"500", 0x4A, '['},
	} {
		if got := MustLookup(c.page).Rune(c.b); got != c.r {
			t.Errorf("%s 0x%02X = %q, want %q", c.page, c.b, got, c.r)
		}
	}
	for _, n := range []string{"IBM-297", "ibm297", "CP297", "297"} {
		if p, ok := Lookup(n); !ok || p.Name != "297" {
			t.Errorf("Lookup(%q)", n)
		}
	}
	if p, ok := Lookup("37"); !ok || p.Name != "037" {
		t.Error("Lookup(37)")
	}
}
