package charset

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"unicode/utf8"
)

// Every byte a set defines comes back as itself through Decode then
// Encode.
func TestRoundTrip(t *testing.T) {
	for _, s := range All() {
		if s.UTF8() {
			continue
		}
		for b := 0; b < 256; b++ {
			r, ok := s.Rune(byte(b))
			if !ok {
				continue
			}
			text, bad := s.Decode(nil, []byte{byte(b)})
			if bad != 0 {
				t.Errorf("%s: 0x%02X decodes as undefined", s.ID, b)
			}
			back, missing := s.Encode(nil, text)
			if missing != 0 || !bytes.Equal(back, []byte{byte(b)}) {
				t.Errorf("%s: 0x%02X (U+%04X) comes back as % X (%d missing)", s.ID, b, r, back, missing)
			}
		}
	}
}

// Test vectors from the mapping files (res/README.md).
func TestKnownCodePoints(t *testing.T) {
	for _, c := range []struct {
		set string
		b   byte
		r   rune
	}{
		{"iso-8859-1", 0xE9, 'é'}, {"iso-8859-1", 0xA4, '¤'}, {"iso-8859-1", 0xFF, 'ÿ'},
		{"iso-8859-15", 0xA4, '€'}, {"iso-8859-15", 0xBD, 'œ'}, {"iso-8859-15", 0xBC, 'Œ'}, {"iso-8859-15", 0xA6, 'Š'},
		{"iso-8859-2", 0xB1, 'ą'}, {"iso-8859-2", 0xFF, '˙'},
		{"iso-8859-5", 0xE9, 'щ'}, {"iso-8859-7", 0xE1, 'α'}, {"iso-8859-9", 0xFD, 'ı'},
		{"iso-8859-16", 0xA4, '€'},
		{"cp437", 0x80, 'Ç'}, {"cp437", 0xB3, '│'}, {"cp437", 0xC4, '─'}, {"cp437", 0xDA, '┌'}, {"cp437", 0xBF, '┐'},
		{"cp437", 0xC0, '└'}, {"cp437", 0xD9, '┘'}, {"cp437", 0xC9, '╔'}, {"cp437", 0xCD, '═'}, {"cp437", 0xB0, '░'},
		{"cp437", 0xE9, 'Θ'}, {"cp437", 0xFF, '\u00a0'},
		{"cp850", 0x82, 'é'}, {"cp850", 0xD5, 'ı'}, {"cp850", 0xC4, '─'}, {"cp850", 0x9C, '£'},
		{"cp852", 0xA5, 'ą'}, {"cp866", 0x80, 'А'}, {"cp866", 0xC4, '─'},
		{"cp1250", 0x8A, 'Š'}, {"cp1251", 0xC0, 'А'}, {"cp1252", 0x80, '€'}, {"cp1252", 0x9C, 'œ'}, {"cp1252", 0xE9, 'é'},
		{"cp1253", 0xE1, 'α'}, {"cp1254", 0xFD, 'ı'}, {"cp1257", 0xE0, 'ą'},
		{"koi8-r", 0xC1, 'а'}, {"koi8-r", 0x80, '─'}, {"koi8-r", 0xA5, '╔'}, {"koi8-u", 0xA4, 'є'},
		{"mac-roman", 0x8E, 'é'}, {"mac-roman", 0xDB, '€'}, {"mac-roman", 0xCE, 'Œ'},
		{"hp-roman8", 0xC5, 'é'}, {"hp-roman8", 0xAF, '₤'}, {"hp-roman8", 0xB5, 'ç'},
		{"dec-mcs", 0xE9, 'é'}, {"dec-mcs", 0xD7, 'Œ'}, {"dec-mcs", 0xF7, 'œ'}, {"dec-mcs", 0xA8, '¤'},
		{"viscii", 0xE0, 'à'},
	} {
		s, ok := Lookup(c.set)
		if !ok {
			t.Fatalf("no set %s", c.set)
		}
		if r, ok := s.Rune(c.b); !ok || r != c.r {
			t.Errorf("%s 0x%02X = U+%04X, want U+%04X %c", c.set, c.b, r, c.r, c.r)
		}
		if b, ok := s.Byte(c.r); !ok || b != c.b {
			t.Errorf("%s %c = 0x%02X, want 0x%02X", c.set, c.r, b, c.b)
		}
	}
}

func TestUndefinedAndMissing(t *testing.T) {
	cp1252, _ := Lookup("cp1252")
	got, bad := cp1252.Decode(nil, []byte{'a', 0x81, 0xE9})
	if bad != 1 || string(got) != "a\uFFFDé" {
		t.Errorf("CP1252 a 81 E9 = %q (%d undefined)", got, bad)
	}
	l1, _ := Lookup("iso-8859-1")
	enc, missing := l1.EncodeString("Crème brûlée, œuvre, 25 €")
	if missing != 2 || string(enc) != "Cr\xe8me br\xfbl\xe9e, ?uvre, 25 ?" {
		t.Errorf("ISO-8859-1 = %q (%d missing)", enc, missing)
	}
	l9, _ := Lookup("iso-8859-15")
	enc, missing = l9.EncodeString("œuvre 25 €")
	if missing != 0 || string(enc) != "\xbduvre 25 \xa4" {
		t.Errorf("ISO-8859-15 = %q (%d missing)", enc, missing)
	}
	// Not UTF-8: sent as it is.
	enc, _ = l1.Encode(nil, []byte{0x9b, 'A', 0xff})
	if !bytes.Equal(enc, []byte{0x9b, 'A', 0xff}) {
		t.Errorf("raw bytes = % X", enc)
	}
}

func TestC1(t *testing.T) {
	for id, c1 := range map[string]bool{
		"iso-8859-1": true, "iso-8859-15": true, "hp-roman8": true, "dec-mcs": true,
		"cp437": false, "cp1252": false, "koi8-r": false, "mac-roman": false,
	} {
		s, _ := Lookup(id)
		if s.C1() != c1 {
			t.Errorf("%s: C1 %v, want %v", id, s.C1(), c1)
		}
	}
	l1, _ := Lookup("iso-8859-1")
	if got, _ := l1.Decode(nil, []byte{0x9b, 'A'}); !bytes.Equal(got, []byte{0x9b, 'A'}) {
		t.Errorf("8-bit CSI decodes as % X", got)
	}
	if got, _ := l1.EncodeString("\u009bA"); !bytes.Equal(got, []byte{0x9b, 'A'}) {
		t.Errorf("U+009B encodes as % X", got)
	}
	cp437, _ := Lookup("cp437")
	if got, _ := cp437.Decode(nil, []byte{0x9b}); string(got) != "¢" {
		t.Errorf("CP437 0x9B = %q", got)
	}
}

func TestControlsStay(t *testing.T) {
	v, _ := Lookup("viscii")
	if got, _ := v.Decode(nil, []byte{0x02, 0x14}); !bytes.Equal(got, []byte{0x02, 0x14}) {
		t.Errorf("VISCII controls decode as %q", got)
	}
	if got, n := v.EncodeString("Ỷ"); string(got) != "?" || n != 1 {
		t.Errorf("VISCII Ỷ = %q", got)
	}
}

func TestLookup(t *testing.T) {
	for name, id := range map[string]string{
		"": "utf-8", "UTF-8": "utf-8", "utf8": "utf-8",
		"ISO-8859-1": "iso-8859-1", "iso8859-1": "iso-8859-1", "ISO_8859-1": "iso-8859-1", "latin1": "iso-8859-1", "CP819": "iso-8859-1",
		"ISO-8859-1:1998 (Latin-1, West Europe)": "iso-8859-1", "ISO-8859-15:1999 (Latin-9, \"euro\")": "iso-8859-15",
		"iso-8859-15": "iso-8859-15", "Latin-9": "iso-8859-15",
		"CP437": "cp437", "cp850": "cp850", "IBM852": "cp852", "cp866": "cp866",
		"Win1252 (Western)": "cp1252", "windows-1250": "cp1250", "CP1251": "cp1251",
		"KOI8-R": "koi8-r", "CP878": "koi8-r", "koi8-u": "koi8-u",
		"HP ROMAN8": "hp-roman8", "HP-ROMAN8": "hp-roman8", "hp roman8": "hp-roman8", "roman8": "hp-roman8",
		"DEC MCS": "dec-mcs", "DEC-MCS": "dec-mcs",
		"VISCII": "viscii", "VSCII": "viscii",
		"Mac Roman": "mac-roman", "macintosh": "mac-roman",
	} {
		s, ok := Lookup(name)
		if !ok || s.ID != id {
			got := "none"
			if ok {
				got = s.ID
			}
			t.Errorf("Lookup(%q) = %s, want %s", name, got, id)
		}
	}
	if _, ok := Lookup("EBCDIC-US"); ok {
		t.Error("EBCDIC-US found")
	}
	if _, err := Check("klingon"); err == nil {
		t.Error("Check accepted klingon")
	}
}

// The sets the PuTTY package names exist, under PuTTY's names.
func TestPuTTYNames(t *testing.T) {
	for _, n := range []string{"UTF-8", "ISO-8859-1", "ISO-8859-2", "ISO-8859-5", "ISO-8859-7", "ISO-8859-9", "ISO-8859-15", "ISO-8859-16",
		"CP437", "CP850", "CP852", "CP866", "CP1250", "CP1251", "CP1252", "CP1253", "CP1254", "CP1255", "CP1256", "CP1257", "CP1258",
		"KOI8-R", "KOI8-U", "HP ROMAN8", "DEC MCS", "VISCII", "Mac Roman"} {
		s, ok := Lookup(n)
		if !ok || s.Name != n {
			t.Errorf("%s: not a set's PuTTY name", n)
		}
	}
}

func TestEncoderKeepsSplitCharacters(t *testing.T) {
	l1, _ := Lookup("iso-8859-1")
	var e Encoder
	é := []byte("é")
	out, _ := e.Append(l1, nil, append([]byte("caf"), é[0]))
	out, _ = e.Append(l1, out, é[1:])
	if string(out) != "caf\xe9" {
		t.Errorf("split é = %q", out)
	}
	// A lone byte that starts nothing is not held.
	out, _ = e.Append(l1, nil, []byte{0xff})
	if !bytes.Equal(out, []byte{0xff}) || len(e.Flush()) != 0 {
		t.Errorf("0xFF = % X", out)
	}
}

func TestNames(t *testing.T) {
	if n := RuneName('é'); n != "LATIN SMALL LETTER E WITH ACUTE" {
		t.Errorf("é: %q", n)
	}
	if n := RuneName('┌'); n != "BOX DRAWINGS LIGHT DOWN AND RIGHT" {
		t.Errorf("┌: %q", n)
	}
	if n := RuneName('€'); n != "EURO SIGN" {
		t.Errorf("€: %q", n)
	}
}

func FuzzEncodeDecode(f *testing.F) {
	f.Add("iso-8859-1", []byte("Crème brûlée, œuvre, 25 €"))
	f.Add("cp437", []byte("┌─┐\x1b(0lqk\x9b"))
	f.Add("koi8-r", []byte{0xc3, 0xa9, 0xe2, 0x94})
	f.Fuzz(func(t *testing.T, id string, p []byte) {
		s, ok := Lookup(id)
		if !ok {
			s = UTF8Set()
		}
		text, bad := s.Decode(nil, p)
		if bad < 0 || bad > len(p) {
			t.Fatalf("bad count %d", bad)
		}
		if !s.UTF8() && !s.C1() && !utf8.Valid(text) {
			t.Fatalf("decoded %q is not UTF-8", text)
		}
		back, missing := s.Encode(nil, text)
		if !s.UTF8() && missing != 0 && bad == 0 {
			t.Fatalf("% X decoded then encoded lost %d characters", p, missing)
		}
		if bad == 0 && !bytes.Equal(back, p) {
			t.Fatalf("% X came back as % X", p, back)
		}
		var e Encoder
		half := len(p) / 2
		a, _ := e.Append(s, nil, p[:half])
		a, _ = e.Append(s, a, p[half:])
		a = append(a, e.Flush()...)
		whole, _ := s.Encode(nil, p)
		if !bytes.Equal(a, whole) {
			t.Fatalf("in two writes % X, in one % X", a, whole)
		}
	})
}

func TestDescribe(t *testing.T) {
	l1, _ := Lookup("iso-8859-1")
	cp1252, _ := Lookup("cp1252")
	u8 := UTF8Set()
	for _, c := range []struct {
		set  *Set
		in   string
		want []string
	}{
		{l1, "a\xe9", []string{"e9 = é  LATIN SMALL LETTER E WITH ACUTE (U+00E9, ISO-8859-1)"}},
		{l1, "\x9b", []string{"9b: a C1 control character in ISO-8859-1"}},
		{cp1252, "\x81\x80", []string{"81: not a character in CP1252", "80 = €  EURO SIGN (U+20AC, CP1252)"}},
		{u8, "é", []string{"c3 a9 = é  LATIN SMALL LETTER E WITH ACUTE (U+00E9, UTF-8)"}},
		{u8, "\xe9", []string{"e9: not UTF-8: the client sends another character set"}},
		{u8, "日", []string{"e6 97 a5 = 日  U+65E5 (UTF-8)"}},
	} {
		got := Describe([]byte(c.in), c.set)
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("%s %q:\n got %q\nwant %q", c.set.ID, c.in, got, c.want)
		}
	}
}

func TestTexts(t *testing.T) {
	src, err := os.ReadFile("describe.go")
	if err != nil {
		t.Fatal(err)
	}
	missing, unused := text.Check([]string{string(src)})
	if len(missing) > 0 || len(unused) > 0 {
		t.Errorf("missing %v, unused %v", missing, unused)
	}
}
