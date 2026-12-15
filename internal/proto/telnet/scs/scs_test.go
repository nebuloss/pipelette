package scs

import (
	"bytes"
	"testing"
)

func TestWriter(t *testing.T) {
	w := (&Writer{}).InitialConditions().HorizontalFormat(80).VerticalFormat(66).LineDensity(12).
		CharacterDistance(10).GraphicErrorAction().Line(1).Text("Az").NL().Column(5).Text("1").CR().FF()
	want := []byte{
		0x2B, 0xD2, 0x03, 0x45, 0x01, // SIC
		0x2B, 0xC1, 0x02, 80, // SHF
		0x2B, 0xC2, 0x02, 66, // SVF
		0x2B, 0xC6, 0x02, 12, // SLD
		0x2B, 0xD2, 0x04, 0x29, 0x00, 10, // SCD
		0x2B, 0xC8, 0x03, 0x40, 0x01, // SGEA
		0x34, 0xC4, 1, 0xC1, 0xA9, 0x15, 0x34, 0xC0, 5, 0xF1, 0x0D, 0x0C,
	}
	if got := w.Bytes(); !bytes.Equal(got, want) {
		t.Errorf("% X\nwant % X", got, want)
	}
}

func TestDecode(t *testing.T) {
	for _, c := range []struct {
		name string
		in   []byte
		want string
	}{
		{"commands skipped", (&Writer{}).InitialConditions().HorizontalFormat(80).GraphicErrorAction().Text("Hello").NL().Bytes(), "Hello\n"},
		{"columns", (&Writer{}).Text("a").Column(5).Text("b").Column(2).Text("c").Bytes(), "ac  b"},
		{"CR prints over", (&Writer{}).Text("abc").CR().Text("X").NL().Bytes(), "Xbc\n"},
		{"lines", (&Writer{}).Line(1).Text("one").NL().Line(4).Text("four").Bytes(), "one\n\n\nfour"},
		{"AVPP upwards is a new page", (&Writer{}).Text("a").NL().NL().Line(2).Text("b").Bytes(), "a\n\n\f\nb"},
		{"form feed", (&Writer{}).Text("p1").NL().FF().Text("p2").Bytes(), "p1\n\fp2"},
		{"relative moves", []byte{0xC1, 0x34, 0xC8, 2, 0xC2, 0x34, 0x4C, 1, 0xC3}, "A  B\n    C"},
		{"line feed keeps the column", []byte{0xC1, 0x25, 0xC2}, "A\n B"},
		{"transparent", []byte{0x35, 2, 0xC1, 0xC2, 0x03, 1, 'c'}, "ABc"},
		{"tab", []byte{0xC1, 0x05, 0xC2}, "A       B"},
		{"EBCDIC", []byte{0x51, 0x4A, 0x5B, 0xB0}, "é¢$^"},
	} {
		got, err := Decode(c.in)
		if err != nil || got != c.want {
			t.Errorf("%s: %q, %v; want %q", c.name, got, err, c.want)
		}
	}
	for _, bad := range [][]byte{{0x2B, 0xD2}, {0x2B, 0xD2, 0x05, 0x01}, {0x2B, 0xC1, 0x00}, {0x34, 0xC0}, {0x34, 0x99, 1}, {0x35, 3, 0xC1}} {
		if _, err := Decode(bad); err == nil {
			t.Errorf("% X accepted", bad)
		}
	}
}
