package form

import (
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strings"
)

// Panel files are text in the manner of ISPF panels. Each body line is
// a screen row, and an attribute character starts a field on the cell
// it stands on, as the 3270 and 5250 attribute bytes do. The attribute
// characters are declared in the set's attrs.txt and in the panel's own
// header:
//
//	attr <char> text|input [high|hidden] [numeric] [mdt] [colour] [blink|reverse|underline]
//	cursor <FIELD>
//	key <KEY> <label>
//	---
//	%  TITLE                        &USER
//	+  Option ===>_OPT+
//
// After an input attribute, the field's name (capitals and digits) is
// written in the field itself; the field runs to the next attribute
// character on the row, which must exist. &NAME in text is replaced by
// a variable's value, after the row is split at its attribute
// characters: a value cannot make a field.
//
// A key line says what a key does on the panel, in a few words ("key
// PF3 Exit"): a terminal with labelled soft keys (the HP 2392A's f1 to
// f8) shows them there; the others show the panel's own key line.

// Attr is one attribute character's meaning: abstract attributes each
// terminal maps to what it has.
type Attr struct {
	Input     bool
	High      bool
	Hidden    bool
	Numeric   bool
	MDT       bool   // sent back even when untouched
	Color     string // "" or one of Colors
	Highlight string // "" or blink, reverse, underline
}

// Colors are the colour names a panel may use: the seven of the 3270
// and 5250.
var Colors = []string{"blue", "red", "pink", "green", "turquoise", "yellow", "white"}

func isKey(k Key) bool {
	for _, x := range Keys() {
		if x == k {
			return true
		}
	}
	return false
}

func isColor(w string) bool {
	for _, c := range Colors {
		if c == w {
			return true
		}
	}
	return false
}

// Panel is a parsed panel file.
type Panel struct {
	Name   string
	Attrs  map[rune]Attr
	Cursor string
	// Keys are the key lines: what each key does, by key.
	Keys map[Key]string
	Rows []string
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
		case isColor(w):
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
		case f[0] == "key" && len(f) >= 3:
			k := Key(f[1])
			if !isKey(k) {
				return nil, fmt.Errorf("%s line %d: unknown key %q", name, i+1, f[1])
			}
			if p.Keys == nil {
				p.Keys = map[Key]string{}
			}
			p.Keys[k] = strings.Join(f[2:], " ")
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

// Set is a directory of panels: attrs.txt (the shared attributes) and
// one file per panel. A subdirectory is a terminal family's overrides
// (panels/5250/menu.txt is used before panels/menu.txt on a 5250); its
// own attrs.txt, if any, adds to and replaces the shared attributes for
// that family.
type Set struct {
	panels map[string]map[string]*Panel // family ("" for none) -> name
}

// Load reads a set from dir in fsys.
func Load(fsys fs.FS, dir string) (*Set, error) {
	base, err := loadAttrs(fsys, dir, nil)
	if err != nil {
		return nil, err
	}
	s := &Set{panels: map[string]map[string]*Panel{}}
	generic, fams, err := readDir(fsys, dir)
	if err != nil {
		return nil, err
	}
	if s.panels[""], err = parseAll(fsys, dir, generic, base); err != nil {
		return nil, err
	}
	for _, fam := range fams {
		fdir := path.Join(dir, fam)
		attrs, err := loadAttrs(fsys, fdir, base)
		if err != nil {
			return nil, err
		}
		own, sub, err := readDir(fsys, fdir)
		if err != nil {
			return nil, err
		}
		if len(sub) > 0 {
			return nil, fmt.Errorf("%s: a family has no subdirectory", fdir)
		}
		// The shared panels again with the family's attributes, then
		// its own.
		all, err := parseAll(fsys, dir, generic, attrs)
		if err != nil {
			return nil, err
		}
		mine, err := parseAll(fsys, fdir, own, attrs)
		if err != nil {
			return nil, err
		}
		for k, v := range mine {
			all[k] = v
		}
		s.panels[fam] = all
	}
	return s, nil
}

// loadAttrs reads dir/attrs.txt over base; the file is required when
// base is nil (the set's own).
func loadAttrs(fsys fs.FS, dir string, base map[rune]Attr) (map[rune]Attr, error) {
	b, err := fs.ReadFile(fsys, path.Join(dir, "attrs.txt"))
	if err != nil {
		if base != nil {
			return base, nil
		}
		return nil, err
	}
	p, err := Parse(path.Join(dir, "attrs.txt"), string(b), nil)
	if err != nil {
		return nil, err
	}
	out := map[rune]Attr{}
	for k, v := range base {
		out[k] = v
	}
	for k, v := range p.Attrs {
		out[k] = v
	}
	return out, nil
}

// readDir lists a directory's panel files and subdirectories.
func readDir(fsys fs.FS, dir string) (files, dirs []string, err error) {
	ents, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, nil, err
	}
	for _, e := range ents {
		switch n := e.Name(); {
		case e.IsDir():
			dirs = append(dirs, n)
		case n != "attrs.txt" && strings.HasSuffix(n, ".txt"):
			files = append(files, n)
		}
	}
	return files, dirs, nil
}

func parseAll(fsys fs.FS, dir string, files []string, attrs map[rune]Attr) (map[string]*Panel, error) {
	out := map[string]*Panel{}
	for _, n := range files {
		b, err := fs.ReadFile(fsys, path.Join(dir, n))
		if err != nil {
			return nil, err
		}
		p, err := Parse(path.Join(dir, n), string(b), attrs)
		if err != nil {
			return nil, err
		}
		name := strings.TrimSuffix(n, ".txt")
		p.Name = name
		out[name] = p
	}
	return out, nil
}

// MustLoad is Load for embedded sets: a bad file is a programming error.
func MustLoad(fsys fs.FS, dir string) *Set {
	s, err := Load(fsys, dir)
	if err != nil {
		panic("form: " + err.Error())
	}
	return s
}

// Panel returns the panel name as a terminal of family shows it: the
// family's own if it has one, else the shared one.
func (s *Set) Panel(family, name string) (*Panel, bool) {
	if ps, ok := s.panels[family]; ok {
		p, ok := ps[name]
		return p, ok
	}
	p, ok := s.panels[""][name]
	return p, ok
}

// Families lists the families with overrides, sorted.
func (s *Set) Families() []string {
	var out []string
	for f := range s.panels {
		if f != "" {
			out = append(out, f)
		}
	}
	sort.Strings(out)
	return out
}

// Names lists the panels a family sees, sorted.
func (s *Set) Names(family string) []string {
	ps, ok := s.panels[family]
	if !ok {
		ps = s.panels[""]
	}
	var out []string
	for n := range ps {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
