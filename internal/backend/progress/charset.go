package progress

import (
	"fmt"
	"unicode/utf8"
)

// charset is the client's stream code page (Progress's -cpstream): what
// the terminal is sent and sends.
type charset struct {
	name string
	// latin is 0 for UTF-8, else 1 (ISO 8859-1) or 15 (ISO 8859-15).
	latin int
}

// iso885915 are the code points where ISO 8859-15 differs from ISO
// 8859-1 (ISO/IEC 8859-15:1999, table).
var iso885915 = map[byte]rune{
	0xa4: '\u20ac', 0xa6: '\u0160', 0xa8: '\u0161', 0xb4: '\u017d',
	0xb8: '\u017e', 0xbc: '\u0152', 0xbd: '\u0153', 0xbe: '\u0178',
}

func newCharset(name string) (charset, error) {
	switch name {
	case "utf-8":
		return charset{name: name}, nil
	case "iso-8859-1":
		return charset{name: name, latin: 1}, nil
	case "iso-8859-15":
		return charset{name: name, latin: 15}, nil
	}
	return charset{}, fmt.Errorf("charset %q: utf-8, iso-8859-1 or iso-8859-15", name)
}

// encode turns text into the terminal's bytes; a character the code
// page lacks is '?'.
func (c charset) encode(s string) []byte {
	if c.latin == 0 {
		return []byte(s)
	}
	out := make([]byte, 0, len(s))
	for _, r := range s {
		b, ok := c.byteOf(r)
		if !ok {
			b = '?'
		}
		out = append(out, b)
	}
	return out
}

func (c charset) byteOf(r rune) (byte, bool) {
	if r < 0x80 {
		return byte(r), true
	}
	if c.latin == 15 {
		for b, x := range iso885915 {
			if x == r {
				return b, true
			}
		}
	}
	if r >= 0xa0 && r <= 0xff {
		if _, replaced := iso885915[byte(r)]; c.latin == 15 && replaced {
			return 0, false
		}
		return byte(r), true
	}
	return 0, false
}

// decode turns what the terminal sends into UTF-8 for the key decoder:
// the code page's graphic characters (0xA0-0xFF) become their UTF-8 form;
// C1 controls stay as they are.
func (c charset) decode(b []byte) []byte {
	if c.latin == 0 {
		return b
	}
	var out []byte
	for i, x := range b {
		if x < 0xa0 {
			if out != nil {
				out = append(out, x)
			}
			continue
		}
		if out == nil {
			out = append(make([]byte, 0, len(b)+8), b[:i]...)
		}
		r := rune(x)
		if c.latin == 15 {
			if y, ok := iso885915[x]; ok {
				r = y
			}
		}
		out = utf8.AppendRune(out, r)
	}
	if out == nil {
		return b
	}
	return out
}

// has reports whether the code page has r.
func (c charset) has(r rune) bool {
	if c.latin == 0 {
		return true
	}
	_, ok := c.byteOf(r)
	return ok
}
