// Package charset holds the character sets a host can send: UTF-8 and
// single-byte sets (ISO 8859, DOS and Windows code pages, KOI8, HP
// Roman-8, DEC Multinational, VISCII, Mac Roman), each a mapping table in
// res/sets/ generated from the published tables (res/README.md).
//
// Everything inside pipelette is UTF-8; a set only says how text is
// written on the wire. Encode turns UTF-8 into the set's bytes, Decode
// the set's bytes into UTF-8. Bytes 0x00-0x7F are ASCII in every set and
// stay as they are: control characters are never translated.
package charset

import (
	"embed"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

//go:embed res/sets.json res/sets/*.txt
var resources embed.FS

// Set is one character set.
type Set struct {
	// ID is the stored name: "utf-8", "iso-8859-1", "cp850".
	ID string
	// Name is PuTTY's name for it (LineCodePage): "ISO-8859-1".
	Name string
	// Title says what it is for.
	Title   string
	Group   string
	Aliases []string
	Spec    Spec

	utf8 bool
	c1   bool      // 0x80-0x9F are the C1 controls
	to   [128]rune // bytes 0x80-0xFF; -1: not defined
	from map[rune]byte
}

// UTF8 reports whether the set is UTF-8 (no translation at all).
func (s *Set) UTF8() bool { return s.utf8 }

// C1 reports whether bytes 0x80-0x9F are the C1 control characters
// (ISO 8859, HP Roman-8, DEC MCS), not graphic characters (DOS and
// Windows code pages, KOI8, Mac Roman). UTF-8 has them as U+0080-U+009F.
func (s *Set) C1() bool { return s.c1 }

// FirstGraphic is the first byte of the set's upper half that is not a
// C1 control: 0xA0 for a set with C1 controls, else 0x80.
func (s *Set) FirstGraphic() byte {
	if s.c1 || s.utf8 {
		return 0xa0
	}
	return 0x80
}

// Rune is the character byte b stands for; ok is false for a byte the
// set leaves undefined. Bytes below 0x80 are themselves.
func (s *Set) Rune(b byte) (r rune, ok bool) {
	if b < 0x80 {
		return rune(b), true
	}
	if s.utf8 {
		return utf8.RuneError, false
	}
	r = s.to[b-0x80]
	return r, r >= 0
}

// Byte is the byte that stands for r; ok is false when the set lacks it.
func (s *Set) Byte(r rune) (b byte, ok bool) {
	if r >= 0 && r < 0x80 {
		return byte(r), true
	}
	if s.utf8 {
		return 0, false
	}
	b, ok = s.from[r]
	return b, ok
}

// Has reports whether text with r can be sent in the set.
func (s *Set) Has(r rune) bool {
	if s.utf8 {
		return r >= 0 && r <= utf8.MaxRune && utf8.ValidRune(r)
	}
	_, ok := s.Byte(r)
	return ok
}

// Unknown is the byte sent for a character the set lacks.
const Unknown = '?'

// Encode appends text (UTF-8) in the set to dst and counts the
// characters the set lacks, each sent as Unknown. Bytes of text that are
// not UTF-8 (a program writing bytes of its own) are sent as they are.
func (s *Set) Encode(dst []byte, text []byte) ([]byte, int) {
	if s.utf8 {
		return append(dst, text...), 0
	}
	missing := 0
	for i := 0; i < len(text); {
		c := text[i]
		if c < 0x80 {
			dst = append(dst, c)
			i++
			continue
		}
		r, n := utf8.DecodeRune(text[i:])
		if r == utf8.RuneError && n <= 1 {
			dst = append(dst, c)
			i++
			continue
		}
		if b, ok := s.from[r]; ok {
			dst = append(dst, b)
		} else {
			dst = append(dst, Unknown)
			missing++
		}
		i += n
	}
	return dst, missing
}

// EncodeString is Encode for a string.
func (s *Set) EncodeString(text string) ([]byte, int) {
	return s.Encode(make([]byte, 0, len(text)), []byte(text))
}

// Decode appends the set's bytes p, as UTF-8, to dst and counts the
// bytes the set leaves undefined, each given as U+FFFD. In a set whose
// 0x80-0x9F are C1 controls, those bytes are given as they are, as a
// UTF-8 host receives an 8-bit control from its terminal.
func (s *Set) Decode(dst []byte, p []byte) ([]byte, int) {
	if s.utf8 {
		return append(dst, p...), 0
	}
	bad := 0
	for _, b := range p {
		switch {
		case b < 0x80:
			dst = append(dst, b)
		case s.c1 && b < 0xa0:
			dst = append(dst, b)
		default:
			r := s.to[b-0x80]
			if r < 0 {
				r = utf8.RuneError
				bad++
			}
			dst = utf8.AppendRune(dst, r)
		}
	}
	return dst, bad
}

// Encoder encodes a stream written in pieces: a UTF-8 character split
// between two writes is kept until its end comes.
type Encoder struct {
	pending []byte
}

// Append encodes p in s after what is pending and appends it to dst.
func (e *Encoder) Append(s *Set, dst, p []byte) ([]byte, int) {
	if len(e.pending) > 0 {
		p = append(e.pending, p...)
		e.pending = nil
	}
	if !s.utf8 {
		// Keep an incomplete character at the end for the next write.
		for k := 1; k <= utf8.UTFMax-1 && k <= len(p); k++ {
			c := p[len(p)-k]
			if c < 0x80 {
				break
			}
			if utf8.RuneStart(c) {
				if !utf8.FullRune(p[len(p)-k:]) && k < need(c) {
					e.pending = append([]byte(nil), p[len(p)-k:]...)
					p = p[:len(p)-k]
				}
				break
			}
		}
	}
	return s.Encode(dst, p)
}

// Flush returns what is pending, as it is.
func (e *Encoder) Flush() []byte {
	p := e.pending
	e.pending = nil
	return p
}

// need is the length of the UTF-8 sequence lead byte c starts; 1 for a
// byte that starts none.
func need(c byte) int {
	switch {
	case c&0xe0 == 0xc0 && c >= 0xc2:
		return 2
	case c&0xf0 == 0xe0:
		return 3
	case c&0xf8 == 0xf0 && c <= 0xf4:
		return 4
	}
	return 1
}

// Spec is the document a set follows, with where its table comes from.
type Spec struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	URL   string `json:"url,omitempty"`
}

// Group is a heading the sets are listed under.
type Group struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// file is res/sets.json.
type file struct {
	Groups []Group `json:"groups"`
	Sets   []struct {
		ID      string   `json:"id"`
		Name    string   `json:"name"`
		Title   string   `json:"title"`
		Group   string   `json:"group"`
		Aliases []string `json:"aliases"`
		Table   string   `json:"table"`
		Spec    Spec     `json:"spec"`
	} `json:"sets"`
}

var (
	groups []Group
	order  []*Set
	byKey  = map[string]*Set{}
	names  = map[rune]string{}
	utf8S  *Set
)

func init() {
	if err := load(); err != nil {
		panic("charset: " + err.Error())
	}
}

func load() error {
	raw, err := resources.ReadFile("res/sets.json")
	if err != nil {
		return err
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	var f struct {
		Comment string `json:"_comment"`
		file
	}
	if err := dec.Decode(&f); err != nil {
		return fmt.Errorf("res/sets.json: %w", err)
	}
	groups = f.Groups
	known := map[string]bool{}
	for _, g := range groups {
		known[g.ID] = true
	}
	for _, d := range f.Sets {
		if !known[d.Group] {
			return fmt.Errorf("%s: unknown group %q", d.ID, d.Group)
		}
		s := &Set{ID: d.ID, Name: d.Name, Title: d.Title, Group: d.Group, Aliases: d.Aliases, Spec: d.Spec}
		if d.Table == "" {
			s.utf8 = true
			utf8S = s
		} else if err := s.readTable("res/sets/" + d.Table); err != nil {
			return err
		}
		for _, k := range append([]string{s.ID, s.Name}, s.Aliases...) {
			key := Key(k)
			if o, dup := byKey[key]; dup && o != s {
				return fmt.Errorf("%s: name %q is also %s's", s.ID, k, o.ID)
			}
			byKey[key] = s
		}
		order = append(order, s)
	}
	if utf8S == nil {
		return fmt.Errorf("res/sets.json: no UTF-8")
	}
	return nil
}

// readTable reads a Format A table: "0xBB<TAB>0xUUUU<TAB># NAME".
func (s *Set) readTable(path string) error {
	raw, err := resources.ReadFile(path)
	if err != nil {
		return err
	}
	for i := range s.to {
		s.to[i] = -1
	}
	s.from = map[rune]byte{}
	for n, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		fields := strings.SplitN(line, "\t", 3)
		if len(fields) < 2 {
			return fmt.Errorf("%s:%d: want byte, code point, name", path, n+1)
		}
		b, err1 := strconv.ParseUint(strings.TrimPrefix(fields[0], "0x"), 16, 8)
		u, err2 := strconv.ParseUint(strings.TrimPrefix(fields[1], "0x"), 16, 32)
		if err1 != nil || err2 != nil || !utf8.ValidRune(rune(u)) {
			return fmt.Errorf("%s:%d: bad mapping", path, n+1)
		}
		r := rune(u)
		if len(fields) == 3 {
			if name := strings.TrimSpace(strings.TrimPrefix(fields[2], "#")); name != "" {
				if _, ok := names[r]; !ok {
					names[r] = name
				}
			}
		}
		if b < 0x80 {
			// A letter in a control position (VISCII): control
			// characters are never translated.
			continue
		}
		s.to[b-0x80] = r
		if _, dup := s.from[r]; !dup {
			s.from[r] = byte(b)
		}
	}
	s.c1 = true
	for b := 0x80; b < 0xa0; b++ {
		if s.to[b-0x80] != rune(b) {
			s.c1 = false
		}
	}
	return nil
}

// Key is a name as Lookup compares it: lower case, without spaces,
// dashes or underscores, without a Windows-style suffix (PuTTY for
// Windows lists "ISO-8859-1:1998 (Latin-1, West Europe)").
func Key(name string) string {
	n := strings.TrimSpace(name)
	if i := strings.Index(n, " ("); i >= 0 {
		n = n[:i]
	}
	if i := strings.IndexByte(n, ':'); i >= 0 {
		n = n[:i]
	}
	n = strings.ToLower(n)
	return strings.Map(func(r rune) rune {
		switch r {
		case ' ', '-', '_', '\t':
			return -1
		}
		return r
	}, n)
}

// Lookup finds a set by its id, PuTTY's name or an alias, case and
// punctuation aside. "" is UTF-8.
func Lookup(name string) (*Set, bool) {
	if strings.TrimSpace(name) == "" {
		return utf8S, true
	}
	s, ok := byKey[Key(name)]
	return s, ok
}

// Check returns the id of the set name names, or an error listing them.
func Check(name string) (string, error) {
	s, ok := Lookup(name)
	if !ok {
		ids := make([]string, len(order))
		for i, o := range order {
			ids[i] = o.ID
		}
		return "", fmt.Errorf("unknown character set %q (known: %s)", name, strings.Join(ids, ", "))
	}
	return s.ID, nil
}

// UTF8Set is UTF-8.
func UTF8Set() *Set { return utf8S }

// All returns the sets in catalog order.
func All() []*Set { return append([]*Set(nil), order...) }

// Groups are the headings of the list, in display order.
func Groups() []Group { return append([]Group(nil), groups...) }

// RuneName is the Unicode name of r as the mapping tables give it
// ("LATIN SMALL LETTER E WITH ACUTE"); "" for a character none has.
func RuneName(r rune) string { return names[r] }

// DecodeText is Decode for a UTF-8 terminal (a browser's): C1 controls
// are given as U+0080-U+009F rather than as raw bytes.
func (s *Set) DecodeText(dst []byte, p []byte) ([]byte, int) {
	if s.utf8 || !s.c1 {
		return s.Decode(dst, p)
	}
	bad := 0
	for len(p) > 0 {
		i := 0
		for i < len(p) && (p[i] < 0x80 || p[i] >= 0xa0) {
			i++
		}
		var n int
		dst, n = s.Decode(dst, p[:i])
		bad += n
		if i < len(p) {
			dst = utf8.AppendRune(dst, rune(p[i]))
			i++
		}
		p = p[i:]
	}
	return dst, bad
}
