package vtparse

import (
	"bytes"
	"testing"
)

func TestSplit(t *testing.T) {
	cases := []struct {
		in   string
		n    int
		kind Kind
	}{
		{"\x1b[A", 3, CSI},
		{"\x1b[1;5Hrest", 6, CSI},
		{"\x1b[?62;1;2;6c", 12, CSI},
		{"\x1b[<0;10;20M", 11, CSI},
		{"\x1b[", 0, Incomplete},
		{"\x1b[12", 0, Incomplete},
		{"\x1bOA", 3, SS3},
		{"\x1bO", 0, Incomplete},
		{"\x1bA", 2, Escape},
		{"\x1b(0", 3, Escape},
		{"\x1b#8", 3, Escape},
		{"\x1b/Z", 3, Escape},
		{"\x1b\x1b[A", 1, Escape},
		{"\x1b]0;title\x07", 10, String},
		{"\x1b]0;title\x1b\\", 11, String},
		{"\x1bP1$r0m\x1b\\", 9, String},
		{"\x1b]0;tit", 0, Incomplete},
		{"\x1b[1\x18", 4, Cancelled},
		{"\x1b[1\x1b[A", 3, Cancelled},
		{"\x1b", 0, Incomplete},
		{"a", 0, Incomplete},
	}
	for _, c := range cases {
		n, k := Split([]byte(c.in))
		if n != c.n || k != c.kind {
			t.Errorf("Split(%q) = %d,%d want %d,%d", c.in, n, k, c.n, c.kind)
		}
	}
}

func TestTooLong(t *testing.T) {
	b := append([]byte("\x1b[1"), bytes.Repeat([]byte(";1"), MaxLen)...)
	if n, k := Split(b); k != TooLong || n > MaxLen {
		t.Errorf("%d %d", n, k)
	}
}

func FuzzSplit(f *testing.F) {
	f.Add([]byte("\x1b[1;2H"))
	f.Add([]byte("\x1b]0;x\x07"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) == 0 || b[0] != esc {
			b = append([]byte{esc}, b...)
		}
		n, k := Split(b)
		if n < 0 || n > len(b) || (k == Incomplete) != (n == 0) {
			t.Fatalf("Split(%q) = %d,%d", b, n, k)
		}
	})
}
