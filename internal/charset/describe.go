package charset

import (
	"embed"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/nebuloss/pipelette/internal/catalog"
)

//go:embed res/text/describe.txt
var textFS embed.FS

var text = catalog.MustLoad(textFS, "res/text/describe.txt")

// Describe says what the characters beyond ASCII in p, bytes received
// from the terminal, are in s: one line each ("e9 = é  LATIN SMALL
// LETTER E WITH ACUTE (U+00E9, ISO-8859-1)"), for a key inspector. In
// UTF-8 a byte that starts no character is said not to be UTF-8, the
// sign of a client sending a single-byte set.
func Describe(p []byte, s *Set) []string {
	var out []string
	hex := func(b []byte) string {
		h := make([]string, len(b))
		for i, c := range b {
			h[i] = fmt.Sprintf("%02x", c)
		}
		return strings.Join(h, " ")
	}
	char := func(seq []byte, r rune) string {
		code := fmt.Sprintf("U+%04X", r)
		if n := RuneName(r); n != "" && !strings.HasPrefix(n, "<") {
			return text.Msg("char", "bytes", hex(seq), "char", string(r), "name", n, "code", code, "set", s.Name)
		}
		return text.Msg("char.noname", "bytes", hex(seq), "char", string(r), "code", code, "set", s.Name)
	}
	for i := 0; i < len(p); {
		c := p[i]
		switch {
		case c < 0x80:
			i++
		case s.utf8:
			r, n := utf8.DecodeRune(p[i:])
			switch {
			case r == utf8.RuneError && n <= 1:
				out = append(out, text.Msg("not-utf8", "bytes", hex(p[i:i+1]), "set", s.Name))
				n = 1
			case r < 0xa0:
				out = append(out, text.Msg("c1", "bytes", hex(p[i:i+n]), "set", s.Name))
			default:
				out = append(out, char(p[i:i+n], r))
			}
			i += n
		default:
			r, ok := s.Rune(c)
			switch {
			case s.c1 && c < 0xa0:
				out = append(out, text.Msg("c1", "bytes", hex(p[i:i+1]), "set", s.Name))
			case !ok:
				out = append(out, text.Msg("undefined", "bytes", hex(p[i:i+1]), "set", s.Name))
			default:
				out = append(out, char(p[i:i+1], r))
			}
			i++
		}
	}
	return out
}

// Summary is a session's set for an information page: its PuTTY name
// and title, and how many characters it could not carry (missing: sent
// as '?'; undefined: bytes received that the set leaves undefined).
func Summary(s *Set, missing, undefined int64) string {
	if missing == 0 && undefined == 0 {
		return text.Msg("summary", "name", s.Name, "title", s.Title)
	}
	return text.Msg("summary.counts", "name", s.Name, "title", s.Title,
		"missing", fmt.Sprint(missing), "undefined", fmt.Sprint(undefined))
}
