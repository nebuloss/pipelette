// Package blockpanel reads the panels block-mode applications (3270,
// 5250) show: text files in the manner of ISPF panels. Each body line is
// a screen row, and an attribute character starts a field on the cell it
// stands on, as both terminals' attribute bytes do. The attribute
// characters are declared in the set's attrs.txt and in the panel's own
// header:
//
//	attr <char> text|input [high|hidden] [numeric] [mdt] [colour] [blink|reverse|underline]
//	cursor <FIELD>
//	---
//	%  TITLE                        &USER
//	+  Option ===>_OPT+
//
// After an input attribute, the field's name (capitals and digits) is
// written in the field itself; the field runs to the next attribute
// character on the row, which must exist. &NAME in text is replaced by
// a variable's value, after the row is split at its attribute
// characters: a value cannot make a field. Each terminal renders the
// layout (Pieces) in its own data stream.
package blockpanel

import (
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"strings"
)

// Attr is one attribute character's meaning.
type Attr struct {
	Input     bool
	High      bool
	Hidden    bool
	Numeric   bool
	MDT       bool   // sent back even when untouched
	Color     string // "" or blue, red, pink, green, turquoise, yellow, white
	Highlight string // "" or blink, reverse, underline
}

var colors = map[string]bool{"blue": true, "red": true, "pink": true, "green": true, "turquoise": true, "yellow": true, "white": true}

// Panel is a parsed panel file.
type Panel struct {
	Name   string
	Attrs  map[rune]Attr
	Cursor string
	Rows   []string
}

// Piece is one field of a laid out panel.
type Piece struct {
	Row, Col int   // the attribute's cell (or, without one, the text's)
	Attr     *Attr // nil: text before the row's first attribute
	Field    string
	Len      int    // input fields: the cells after the attribute
	Text     string // what is written after the attribute
}

var (
	nameRE = regexp.MustCompile(`^[A-Z][A-Z0-9]*`)
	varRE  = regexp.MustCompile(`&[A-Z][A-Z0-9]*`)
)

func parseAttr(words []string) (rune, Attr, error) {
	if len(words) < 2 || len([]rune(words[0])) != 1 {
		return 0, Attr{}, fmt.Errorf("attr: a character, then text or input")
	}
	ch := []rune(words[0])[0]
	var a Attr
	switch words[1] {
	case "text":
	case "input":
		a.Input = true
	default:
		return 0, a, fmt.Errorf("attr %c: %q is neither text nor input", ch, words[1])
	}
	for _, w := range words[2:] {
		switch {
		case w == "high":
			a.High = true
		case w == "hidden":
			a.Hidden = true
		case w == "numeric":
			a.Numeric = true
		case w == "mdt":
			a.MDT = true
		case w == "blink" || w == "reverse" || w == "underline":
			a.Highlight = w
		case colors[w]:
			a.Color = w
		default:
			return 0, a, fmt.Errorf("attr %c: unknown word %q", ch, w)
		}
	}
	return ch, a, nil
}

// Parse reads a panel file; base holds the set's shared attributes (nil
// when parsing attrs.txt itself, which has no body).
func Parse(name, text string, base map[rune]Attr) (*Panel, error) {
	p := &Panel{Name: name, Attrs: map[rune]Attr{}}
	for k, v := range base {
		p.Attrs[k] = v
	}
	body := false
	for i, l := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		if body {
			p.Rows = append(p.Rows, l)
			continue
		}
		switch f := strings.Fields(l); {
		case l == "---":
			body = true
		case len(f) == 0 || strings.HasPrefix(l, "#"):
		case f[0] == "attr":
			ch, a, err := parseAttr(f[1:])
			if err != nil {
				return nil, fmt.Errorf("%s line %d: %w", name, i+1, err)
			}
			p.Attrs[ch] = a
		case f[0] == "cursor" && len(f) == 2:
			p.Cursor = f[1]
		default:
			return nil, fmt.Errorf("%s line %d: unknown line %q", name, i+1, l)
		}
	}
	if !body && base != nil {
		return nil, fmt.Errorf("%s: no --- before the body", name)
	}
	return p, nil
}

// Layout splits the panel into pieces for a rows x cols screen, with
// vars put in. Input pieces carry the variable named like the field as
// their text, cut to the field.
func (p *Panel) Layout(rows, cols int, vars map[string]string) ([]Piece, error) {
	var out []Piece
	for r, line := range p.Rows {
		if r >= rows {
			break
		}
		raw := []rune(line)
		col := 0
		for i := 0; i < len(raw) && col < cols; {
			a, isAttr := p.Attrs[raw[i]]
			start := i
			if isAttr {
				start++
			}
			end := start
			for end < len(raw) {
				if _, ok := p.Attrs[raw[end]]; ok {
					break
				}
				end++
			}
			piece := Piece{Row: r, Col: col}
			if isAttr {
				attr := a
				piece.Attr = &attr
				col++
			}
			body := string(raw[start:end])
			if isAttr && a.Input {
				if end == len(raw) {
					return nil, fmt.Errorf("%s row %d: an input field is not closed", p.Name, r+1)
				}
				piece.Field = nameRE.FindString(body)
				if piece.Field == "" {
					return nil, fmt.Errorf("%s row %d: an input field has no name", p.Name, r+1)
				}
				piece.Len = end - start
				if col+piece.Len > cols {
					return nil, fmt.Errorf("%s row %d: input field %s runs past column %d", p.Name, r+1, piece.Field, cols)
				}
				t := []rune(vars[piece.Field])
				if len(t) > piece.Len {
					t = t[:piece.Len]
				}
				piece.Text = string(t)
				col += piece.Len
			} else {
				t := []rune(varRE.ReplaceAllStringFunc(body, func(v string) string { return vars[v[1:]] }))
				if col+len(t) > cols {
					t = t[:cols-col]
				}
				piece.Text = string(t)
				col += len(t)
			}
			out = append(out, piece)
			i = end
		}
	}
	return out, nil
}

// Set is a directory of panels: attrs.txt (the shared attributes),
// messages.txt ("key: text" lines) and one file per panel.
type Set struct {
	Panels   map[string]*Panel
	messages map[string]string
}

// Load reads a set from dir in fsys.
func Load(fsys fs.FS, dir string) (*Set, error) {
	s := &Set{Panels: map[string]*Panel{}, messages: map[string]string{}}
	b, err := fs.ReadFile(fsys, path.Join(dir, "attrs.txt"))
	if err != nil {
		return nil, err
	}
	base, err := Parse("attrs.txt", string(b), nil)
	if err != nil {
		return nil, err
	}
	ents, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, err
	}
	for _, e := range ents {
		n := e.Name()
		if n == "attrs.txt" || !strings.HasSuffix(n, ".txt") {
			continue
		}
		b, err := fs.ReadFile(fsys, path.Join(dir, n))
		if err != nil {
			return nil, err
		}
		if n == "messages.txt" {
			for _, l := range strings.Split(string(b), "\n") {
				if k, v, ok := strings.Cut(l, ":"); ok && !strings.HasPrefix(l, "#") {
					s.messages[strings.TrimSpace(k)] = strings.TrimSpace(v)
				}
			}
			continue
		}
		p, err := Parse(n, string(b), base.Attrs)
		if err != nil {
			return nil, err
		}
		s.Panels[strings.TrimSuffix(n, ".txt")] = p
	}
	return s, nil
}

// MustLoad is Load for embedded sets: a bad file is a programming error.
func MustLoad(fsys fs.FS, dir string) *Set {
	s, err := Load(fsys, dir)
	if err != nil {
		panic("blockpanel: " + err.Error())
	}
	return s
}

// Msg is a message, with {name} replaced from name, value pairs.
func (s *Set) Msg(key string, args ...string) string {
	m, ok := s.messages[key]
	if !ok {
		return key
	}
	for i := 0; i+1 < len(args); i += 2 {
		m = strings.ReplaceAll(m, "{"+args[i]+"}", args[i+1])
	}
	return m
}
