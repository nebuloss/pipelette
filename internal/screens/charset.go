package screens

import (
	"fmt"
	"strings"

	"github.com/nebuloss/pipelette/internal/catalog"
	cset "github.com/nebuloss/pipelette/internal/charset"
)

// The character set screens: the server's set as a code chart, a sample
// with what it must look like, the frames VT100 line drawing and box
// characters make. The shell's charset command prints the same lines.

var charsetText = catalog.MustLoad(resources, "res/text/charset.txt")

func msg(key string, args ...string) string { return charsetText.Msg(key, args...) }

// CharsetTable is the server's set as a code chart: a title, how PuTTY
// names it, then one row per high hex digit, each character under its
// low digit. A byte the set leaves undefined is blank. In UTF-8 the
// chart is U+00A0-U+00FF.
func CharsetTable(cs *cset.Set) []string {
	lines := []string{msg("table.set", "name", cs.Name, "title", cs.Title), msg("table.putty", "name", cs.Name)}
	if cs.UTF8() {
		lines = append(lines, msg("table.utf8"))
	} else if hasC0Letters(cs) {
		lines = append(lines, msg("table.c0"))
	}
	head := "      "
	for i := 0; i < 16; i++ {
		head += fmt.Sprintf("%x ", i)
	}
	lines = append(lines, strings.TrimRight(head, " "))
	for hi := int(cs.FirstGraphic()); hi < 0x100; hi += 16 {
		var sb strings.Builder
		fmt.Fprintf(&sb, "  %02x  ", hi)
		for lo := 0; lo < 16; lo++ {
			r, ok := rune(hi+lo), true
			if !cs.UTF8() {
				r, ok = cs.Rune(byte(hi + lo))
			}
			if !ok || r < 0xa0 && r >= 0x80 {
				r = ' '
			}
			sb.WriteRune(r)
			sb.WriteByte(' ')
		}
		lines = append(lines, strings.TrimRight(sb.String(), " "))
	}
	return lines
}

// hasC0Letters reports a set with letters in control positions
// (VISCII), which are not sent.
func hasC0Letters(cs *cset.Set) bool { return cs.ID == "viscii" }

// CharsetSample is a French sample in the server's set, the bytes each
// character beyond ASCII is sent as, and those the set lacks.
func CharsetSample(cs *cset.Set) []string {
	text := msg("sample.text")
	var bytes, missing []string
	for _, r := range text {
		if r < 0x80 {
			continue
		}
		enc, n := cs.EncodeString(string(r))
		h := fmt.Sprintf("% x", enc)
		if n > 0 {
			missing = append(missing, string(r))
			h = "?"
		}
		bytes = append(bytes, string(r)+"="+strings.ReplaceAll(h, " ", ""))
	}
	lines := []string{msg("sample.line", "text", text), msg("sample.bytes", "bytes", strings.Join(bytes, " "))}
	if len(missing) > 0 {
		lines = append(lines, msg("sample.missing", "name", cs.Name, "chars", strings.Join(missing, " ")))
	} else {
		lines = append(lines, msg("sample.complete", "name", cs.Name))
	}
	return append(lines, msg("sample.wrong"))
}

// CharsetList is every character of the set beyond ASCII with its byte
// and name, one per line.
func CharsetList(cs *cset.Set) []string {
	var out []string
	for b := int(cs.FirstGraphic()); b < 0x100; b++ {
		r, ok := rune(b), true
		if !cs.UTF8() {
			r, ok = cs.Rune(byte(b))
		}
		if !ok {
			continue
		}
		code := fmt.Sprintf("%02x", b)
		if cs.UTF8() {
			code = fmt.Sprintf("%x", []byte(string(r)))
		}
		out = append(out, fmt.Sprintf("  %-4s %c  U+%04X %s", code, r, r, cset.RuneName(r)))
	}
	return out
}

// frameWidth is the width of each frame of LineModes; frameGap the
// columns between two.
const frameWidth, frameGap = 14, 7

// LineModes are four frames side by side: (a) VT100 line drawing in G0
// (ESC ( 0 ... ESC ( B), (b) in G1 shifted in and out (ESC ) 0, SO, SI),
// (c) single and (d) double box drawing characters, sent in the
// server's set. The first line labels them.
func LineModes() []string {
	inner := frameWidth - 2
	mid := func(c string) string {
		left := (inner - 1) / 2
		return strings.Repeat(" ", left) + c + strings.Repeat(" ", inner-1-left)
	}
	dec := func(l, h, r string) string { return "\x1b(0" + l + strings.Repeat(h, inner) + r + "\x1b(B" }
	so := func(l, h, r string) string { return "\x0e" + l + strings.Repeat(h, inner) + r + "\x0f" }
	box := func(l, h, r string) string { return l + strings.Repeat(h, inner) + r }
	frames := [4][3]string{
		{dec("l", "q", "k"), "\x1b(0x\x1b(B" + mid("a") + "\x1b(0x\x1b(B", dec("m", "q", "j")},
		{"\x1b)0" + so("l", "q", "k"), "\x0ex\x0f" + mid("b") + "\x0ex\x0f", so("m", "q", "j")},
		{box("┌", "─", "┐"), "│" + mid("c") + "│", box("└", "─", "┘")},
		{box("╔", "═", "╗"), "║" + mid("d") + "║", box("╚", "═", "╝")},
	}
	gap := strings.Repeat(" ", frameGap)
	var labels []string
	for _, k := range []string{"lines.a", "lines.b", "lines.c", "lines.d"} {
		l := msg(k)
		labels = append(labels, l+strings.Repeat(" ", max(0, frameWidth+frameGap-len(l))))
	}
	out := []string{strings.TrimRight(strings.Join(labels, ""), " ")}
	for row := 0; row < 3; row++ {
		parts := make([]string, 4)
		for i := range frames {
			parts[i] = frames[i][row]
		}
		out = append(out, strings.Join(parts, gap))
	}
	return out
}

// lines writes text lines from the generator's position down.
func (g *genCtx) lines(ls []string) error {
	for i, l := range ls {
		if err := g.move(g.row+i, g.col); err != nil {
			return err
		}
		if err := g.w.Text(l); err != nil {
			return err
		}
	}
	return nil
}

func genCharsetTable(g *genCtx) error  { return g.lines(CharsetTable(g.cs)) }
func genCharsetSample(g *genCtx) error { return g.lines(CharsetSample(g.cs)) }
func genLineModes(g *genCtx) error     { return g.lines(LineModes()) }
