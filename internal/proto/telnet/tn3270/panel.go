package tn3270

import (
	"embed"
	"fmt"
	"regexp"
	"strings"
)

// Panels are text files in panels/, in the manner of ISPF panels: each
// body line is a screen row, and an attribute character starts a field
// on the cell it stands on, as a 3270 attribute byte does. The
// attribute characters are declared in attrs.txt (shared) and in the
// panel's own header:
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
// a variable's value.

//go:embed panels
var panelFS embed.FS

// attrDef is one attribute character.
type attrDef struct {
	input     bool
	display   byte // FANormal, FAIntense, FAHidden
	numeric   bool
	mdt       bool
	color     byte
	highlight byte
}

func (a attrDef) basic() byte {
	b := a.display
	if !a.input {
		b |= FAProtected
	}
	if a.numeric {
		b |= FANumeric
	}
	if a.mdt {
		b |= FAMDT
	}
	return b
}

// Panel is a parsed panel file.
type Panel struct {
	Name   string
	attrs  map[rune]attrDef
	cursor string
	rows   []string
}

// field is an input field as rendered: where its data starts, its
// length and name.
type field struct {
	Name string
	Addr int
	Len  int
}

var nameRE = regexp.MustCompile(`^[A-Z][A-Z0-9]*`)
var varRE = regexp.MustCompile(`&[A-Z][A-Z0-9]*`)

func parseAttr(words []string) (rune, attrDef, error) {
	if len(words) < 2 || len([]rune(words[0])) != 1 {
		return 0, attrDef{}, fmt.Errorf("attr: a character, then text or input")
	}
	ch := []rune(words[0])[0]
	var a attrDef
	switch words[1] {
	case "text":
	case "input":
		a.input = true
	default:
		return 0, a, fmt.Errorf("attr %c: %q is neither text nor input", ch, words[1])
	}
	for _, w := range words[2:] {
		switch w {
		case "high":
			a.display = FAIntense
		case "hidden":
			a.display = FAHidden
		case "numeric":
			a.numeric = true
		case "mdt":
			a.mdt = true
		case "blink":
			a.highlight = HiBlink
		case "reverse":
			a.highlight = HiReverse
		case "underline":
			a.highlight = HiUnderline
		default:
			c, ok := Colors[w]
			if !ok {
				return 0, a, fmt.Errorf("attr %c: unknown word %q", ch, w)
			}
			a.color = c
		}
	}
	return ch, a, nil
}

// parsePanel reads a panel file; base holds the shared attributes.
func parsePanel(name, text string, base map[rune]attrDef) (*Panel, error) {
	p := &Panel{Name: name, attrs: map[rune]attrDef{}}
	for k, v := range base {
		p.attrs[k] = v
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	body := false
	for i, l := range lines {
		if body {
			p.rows = append(p.rows, l)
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
			p.attrs[ch] = a
		case f[0] == "cursor" && len(f) == 2:
			p.cursor = f[1]
		default:
			return nil, fmt.Errorf("%s line %d: unknown line %q", name, i+1, l)
		}
	}
	if !body && base != nil {
		return nil, fmt.Errorf("%s: no --- before the body", name)
	}
	return p, nil
}

var (
	baseAttrs map[rune]attrDef
	panels    = map[string]*Panel{}
	messages  = map[string]string{}
)

func init() {
	b, err := panelFS.ReadFile("panels/attrs.txt")
	if err != nil {
		panic(err)
	}
	base, err := parsePanel("attrs.txt", string(b), nil)
	if err != nil {
		panic(err)
	}
	baseAttrs = base.attrs
	ents, _ := panelFS.ReadDir("panels")
	for _, e := range ents {
		n := e.Name()
		b, _ := panelFS.ReadFile("panels/" + n)
		switch {
		case n == "attrs.txt":
		case n == "messages.txt":
			for _, l := range strings.Split(string(b), "\n") {
				if k, v, ok := strings.Cut(l, ":"); ok && !strings.HasPrefix(l, "#") {
					messages[strings.TrimSpace(k)] = strings.TrimSpace(v)
				}
			}
		case strings.HasSuffix(n, ".txt"):
			p, err := parsePanel(n, string(b), baseAttrs)
			if err != nil {
				panic("tn3270: " + err.Error())
			}
			panels[strings.TrimSuffix(n, ".txt")] = p
		}
	}
}

// msg is a message text, with {name} replaced from vars.
func msg(key string, args ...string) string {
	m, ok := messages[key]
	if !ok {
		return key
	}
	for i := 0; i+1 < len(args); i += 2 {
		m = strings.ReplaceAll(m, "{"+args[i]+"}", args[i+1])
	}
	return m
}

// Screen is what a panel renders on.
type Screen struct {
	Rows, Cols int
	Ext        bool // extended attributes (colour, highlighting) can be used
	Alt        bool // Erase/Write Alternate
}

// Render builds the panel's record and its input fields.
func (p *Panel) Render(sc Screen, vars map[string]string) ([]byte, []field, error) {
	cmd := CmdEraseWrite
	if sc.Alt {
		cmd = CmdEraseWriteAlt
	}
	s := NewStream(cmd, WCCReset|WCCRestore|WCCResetMDT, sc.Cols)
	var fields []field
	cursorAt := -1
	for r, line := range p.rows {
		if r >= sc.Rows {
			break
		}
		// The row is split at its attribute characters first, then
		// variables are put in each piece: a value cannot make a field.
		raw := []rune(line)
		col := 0
		for i := 0; i < len(raw) && col < sc.Cols; {
			a, isAttr := p.attrs[raw[i]]
			start := i
			if isAttr {
				start++
			}
			end := start
			for end < len(raw) {
				if _, ok := p.attrs[raw[end]]; ok {
					break
				}
				end++
			}
			piece := string(raw[start:end])
			s.At(r, col)
			if isAttr {
				if sc.Ext && (a.color != 0 || a.highlight != 0) {
					var pairs []byte
					if a.color != 0 {
						pairs = append(pairs, XColor, a.color)
					}
					if a.highlight != 0 {
						pairs = append(pairs, XHighlight, a.highlight)
					}
					s.FieldExt(a.basic(), pairs...)
				} else {
					s.Field(a.basic())
				}
				col++
			}
			var text string
			if isAttr && a.input {
				if end == len(raw) {
					return nil, nil, fmt.Errorf("%s row %d: an input field is not closed", p.Name, r+1)
				}
				name := nameRE.FindString(piece)
				if name == "" {
					return nil, nil, fmt.Errorf("%s row %d: an input field has no name", p.Name, r+1)
				}
				f := field{Name: name, Addr: r*sc.Cols + col, Len: end - start}
				fields = append(fields, f)
				text = vars[name]
				if len([]rune(text)) > f.Len {
					text = string([]rune(text)[:f.Len])
				}
				if name == p.cursor || (p.cursor == "" && cursorAt < 0) {
					cursorAt = f.Addr
				}
				if text != "" {
					s.Text(text)
				}
				col += f.Len
			} else {
				text = varRE.ReplaceAllStringFunc(piece, func(v string) string { return vars[v[1:]] })
				t := []rune(text)
				if col+len(t) > sc.Cols {
					t = t[:sc.Cols-col]
				}
				if len(t) > 0 {
					s.Text(string(t))
				}
				col += len(t)
			}
			i = end
		}
	}
	if cursorAt >= 0 {
		s.At(cursorAt/sc.Cols, cursorAt%sc.Cols).Cursor()
	}
	return s.Bytes(), fields, nil
}

// values maps what was read back to the field names.
func values(in Input, fields []field) map[string]string {
	out := map[string]string{}
	for _, d := range in.Fields {
		for _, f := range fields {
			if d.Addr == f.Addr {
				out[f.Name] = d.Text
			}
		}
	}
	return out
}
