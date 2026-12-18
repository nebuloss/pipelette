package screens

import (
	"bytes"
	"os"
	"strings"
	"testing"

	cset "github.com/nebuloss/pipelette/internal/charset"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/term"
)

// drawn is what a screen sends to the wire in a session of character
// set cs, terminal type termName.
func drawn(t *testing.T, id, termName, csName string) string {
	t.Helper()
	cs, ok := cset.Lookup(csName)
	if !ok {
		t.Fatalf("no set %s", csName)
	}
	var out bytes.Buffer
	s := session.New(session.Params{Protocol: "test", Output: &out, Charset: cs})
	p, _ := term.Lookup(termName)
	sc, _, err := Registry.Lookup(id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DrawIn(p.NewWriter(s, 80, 24), sc, cs); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestCharsetScreen(t *testing.T) {
	got := drawn(t, "charset", "xterm", "iso-8859-1")
	for _, want := range []string{
		"Server's character set: ISO-8859-1, Latin-1, Western Europe",
		"Remote character set = ISO-8859-1",
		"  e0  \xe0 \xe1 \xe2 \xe3 \xe4 \xe5 \xe6 \xe7 \xe8 \xe9 \xea \xeb \xec \xed \xee \xef",
		"Sample : Cr\xe8me br\xfbl\xe9e, gar\xe7on, ?uvre, 25 ?",
		"Not in ISO-8859-1, sent as ?: ? ?",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("ISO-8859-1: no %q", want)
		}
	}
	// A DOS code page starts at 0x80; box characters are its own bytes.
	got = drawn(t, "charset", "xterm", "cp437")
	if !strings.Contains(got, "  80  \x80 \x81 \x82") || !strings.Contains(got, "  c0  \xc0 \xc1 \xc2 \xc3 \xc4") {
		t.Errorf("CP437 chart: %q", got)
	}
	// ISO-8859-15 has œ and €.
	got = drawn(t, "charset", "xterm", "iso-8859-15")
	if !strings.Contains(got, "\xbduvre, 25 \xa4") || !strings.Contains(got, "Every character of the sample is in ISO-8859-15.") {
		t.Errorf("ISO-8859-15 sample: %q", got)
	}
	// UTF-8: U+00A0-U+00FF, two bytes each.
	got = drawn(t, "charset", "xterm", "utf-8")
	if !strings.Contains(got, "  e0  à á â") || !strings.Contains(got, "œ=c593 €=e282ac") {
		t.Errorf("UTF-8 chart: %q", got)
	}
	// A terminal type without UTF-8 still gets the set's characters.
	got = drawn(t, "charset", "vt220", "dec-mcs")
	if !strings.Contains(got, "Cr\xe8me br\xfbl\xe9e, gar\xe7on, \xf7uvre") {
		t.Errorf("DEC MCS on vt220: %q", got)
	}
}

func TestLineModesScreen(t *testing.T) {
	frameA := "\x1b(0lqqqqqqqqqqqqk\x1b(B"
	frameB := "\x1b)0\x0elqqqqqqqqqqqqk\x0f"
	for cs, boxes := range map[string][2]string{
		"cp437":      {"\xda" + strings.Repeat("\xc4", 12) + "\xbf", "\xc9" + strings.Repeat("\xcd", 12) + "\xbb"},
		"koi8-r":     {"\x82" + strings.Repeat("\x80", 12) + "\x83", "\xa5" + strings.Repeat("\xa0", 12) + "\xa8"},
		"iso-8859-1": {strings.Repeat("?", 14), strings.Repeat("?", 14)},
		"utf-8":      {"┌" + strings.Repeat("─", 12) + "┐", "╔" + strings.Repeat("═", 12) + "╗"},
	} {
		got := drawn(t, "line-drawing-modes", "xterm", cs)
		for _, want := range []string{frameA, frameB, boxes[0], boxes[1], "\x1b(0x\x1b(B     a      \x1b(0x\x1b(B", "\x0ex\x0f     b      \x0ex\x0f"} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: no %q", cs, want)
			}
		}
	}
}

func TestAmbiguousWidthRows(t *testing.T) {
	text, err := ReadText("ambiguous-width.txt")
	if err != nil {
		t.Fatal(err)
	}
	// Every test row has its bar at the same column when ambiguous
	// characters are narrow (one rune, one column; the wide row: two).
	col := -1
	for _, l := range strings.Split(text, "\n") {
		bar := strings.Index(l, "|")
		if bar < 0 || !strings.HasPrefix(l, "plain") && !strings.HasPrefix(l, "wide") && !strings.HasPrefix(l, "A ") && !strings.HasPrefix(l, "B ") {
			continue
		}
		w := 0
		for _, r := range l[:bar] {
			w++
			if r >= 0x4e00 && r <= 0x9fff {
				w++
			}
		}
		if col >= 0 && w != col {
			t.Errorf("bar at %d, not %d: %q", w, col, l)
		}
		col = w
	}
	if col < 0 {
		t.Fatal("no rows")
	}
}

func TestCharsetTexts(t *testing.T) {
	src, err := os.ReadFile("charset.go")
	if err != nil {
		t.Fatal(err)
	}
	missing, unused := charsetText.Check([]string{string(src)}, "lines.a", "lines.b", "lines.c", "lines.d")
	if len(missing) > 0 || len(unused) > 0 {
		t.Errorf("missing %v, unused %v", missing, unused)
	}
}

func TestCharsetListNames(t *testing.T) {
	l1, _ := cset.Lookup("iso-8859-1")
	list := CharsetList(l1)
	if len(list) != 96 || !strings.Contains(strings.Join(list, "\n"), "e9   é  U+00E9 LATIN SMALL LETTER E WITH ACUTE") {
		t.Errorf("list: %d lines %q", len(list), list[:3])
	}
}
