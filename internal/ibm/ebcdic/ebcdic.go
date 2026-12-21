// Package ebcdic translates IBM's EBCDIC code pages, the text of the 3270
// and 5250 data streams, to and from Unicode. Each page is a file,
// res/cpNNN.txt, generated from glibc's iconv converters by
// scripts/gen-ebcdic.sh. Code page 037 (US/Canada) is the default: the
// package's Encode and Decode use it.
package ebcdic

import (
	"embed"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
)

//go:embed res/*.txt
var res embed.FS

// Page is a code page.
type Page struct {
	// Name is its number as text, "037", "297", "1047".
	Name string
	// Title says where it is used, from the file's first line.
	Title string
	toUni [256]rune
	toEBC map[rune]byte
}

// Default is code page 037.
const Default = "037"

var pages = map[string]*Page{}

func init() {
	files, err := res.ReadDir("res")
	if err != nil {
		panic(err)
	}
	for _, f := range files {
		name, ok := strings.CutPrefix(strings.TrimSuffix(f.Name(), ".txt"), "cp")
		if !ok {
			continue
		}
		b, err := res.ReadFile(path.Join("res", f.Name()))
		if err != nil {
			panic(err)
		}
		p, err := parse(name, string(b))
		if err != nil {
			panic("ebcdic: " + f.Name() + ": " + err.Error())
		}
		pages[name] = p
	}
	if pages[Default] == nil {
		panic("ebcdic: no code page " + Default)
	}
}

func parse(name, text string) (*Page, error) {
	p := &Page{Name: name, toEBC: map[rune]byte{}}
	i := 0
	for _, line := range strings.Split(text, "\n") {
		if line == "" {
			continue
		}
		if line[0] == '#' {
			if p.Title == "" {
				// "# IBM code page 297 (EBCDIC, France), from ...": the
				// part in parentheses, without "EBCDIC, ".
				if a, b := strings.Index(line, "("), strings.Index(line, ")"); a >= 0 && b > a {
					p.Title = strings.TrimPrefix(line[a+1:b], "EBCDIC, ")
				}
			}
			continue
		}
		for _, f := range strings.Fields(line) {
			v, err := strconv.ParseUint(f, 16, 32)
			if err != nil || i >= 256 {
				return nil, fmt.Errorf("malformed")
			}
			p.toUni[i] = rune(v)
			if _, dup := p.toEBC[rune(v)]; !dup {
				p.toEBC[rune(v)] = byte(i)
			}
			i++
		}
	}
	if i != 256 {
		return nil, fmt.Errorf("%d code points, not 256", i)
	}
	return p, nil
}

// Lookup finds a code page by number: "297", "cp297", "IBM-297",
// "IBM297" and "37" all name 297 or 037.
func Lookup(name string) (*Page, bool) {
	n := strings.ToLower(strings.TrimSpace(name))
	for _, pre := range []string{"ibm-", "ibm", "cp"} {
		n = strings.TrimPrefix(n, pre)
	}
	if len(n) < 3 {
		n = strings.Repeat("0", 3-len(n)) + n
	}
	p, ok := pages[n]
	return p, ok
}

// MustLookup is Lookup for a name known to exist; "" is the default.
func MustLookup(name string) *Page {
	if name == "" {
		name = Default
	}
	p, ok := Lookup(name)
	if !ok {
		panic("ebcdic: no code page " + name)
	}
	return p
}

// Names lists the code pages, by number.
func Names() []string {
	out := make([]string, 0, len(pages))
	for n := range pages {
		out = append(out, n)
	}
	slices.SortFunc(out, func(a, b string) int {
		x, _ := strconv.Atoi(a)
		y, _ := strconv.Atoi(b)
		return x - y
	})
	return out
}

// Rune is the character of an EBCDIC byte.
func (p *Page) Rune(b byte) rune { return p.toUni[b] }

// Byte is the EBCDIC byte of a character, if the page has it.
func (p *Page) Byte(r rune) (byte, bool) {
	b, ok := p.toEBC[r]
	return b, ok
}

// Encode turns text into EBCDIC; what the page lacks becomes '?'.
func (p *Page) Encode(s string) []byte {
	b := make([]byte, 0, len(s))
	for _, r := range s {
		e, ok := p.toEBC[r]
		if !ok {
			e = p.toEBC['?']
		}
		b = append(b, e)
	}
	return b
}

// Decode turns EBCDIC into text; nulls (unfilled field positions) are
// dropped.
func (p *Page) Decode(b []byte) string {
	var sb strings.Builder
	for _, x := range b {
		if x != 0 {
			sb.WriteRune(p.toUni[x])
		}
	}
	return sb.String()
}

// Encode is code page 037's Encode.
func Encode(s string) []byte { return pages[Default].Encode(s) }

// Decode is code page 037's Decode.
func Decode(b []byte) string { return pages[Default].Decode(b) }
