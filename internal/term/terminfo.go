// Package term describes terminal types and speaks their language.
//
// A terminal type is a Profile: what it can do (Caps), how to draw on it
// (an encoder of the abstract operations of package screen) and how to
// read its keyboard (a decoder). Most profiles are data: a terminfo
// source entry (X/Open Curses Issue 7, terminfo(5)) exported unchanged
// from the ncurses database, plus pipelette's metadata in
// profiles/profiles.json (specifications, identification reply, DEC
// features terminfo has no name for). Adding a terminal type is adding
// those two pieces of data; a profile written in Go can register too.
package term

import (
	"bufio"
	"bytes"
	"fmt"
	"strconv"
	"strings"
)

// Entry is one terminfo entry.
type Entry struct {
	// Names are the entry's names; the last one, if it has blanks, is
	// the description and is not in Names.
	Names       []string
	Description string
	Bools       map[string]bool
	Numbers     map[string]int
	// Strings hold the capability values with terminfo escapes decoded;
	// parameterized ones still contain their % codes.
	Strings map[string]string
}

// Bool, Number and String read capabilities; Number returns -1 when absent.
func (e *Entry) Bool(name string) bool { return e.Bools[name] }

func (e *Entry) Number(name string) int {
	if v, ok := e.Numbers[name]; ok {
		return v
	}
	return -1
}

func (e *Entry) String(name string) (string, bool) {
	v, ok := e.Strings[name]
	return v, ok
}

// ParseSource reads terminfo source entries (the format of `infocmp -1`
// and tic(1)): comments start with '#', an entry starts with its names in
// column 0 and continues on indented lines, fields end with ','.
// "use=" references are kept in Strings["use"] (in order, separated by
// commas) for the caller to resolve.
func ParseSource(src []byte) ([]*Entry, error) {
	var entries []*Entry
	var cur *Entry
	var fields []string
	flush := func() error {
		if cur == nil {
			return nil
		}
		for _, f := range fields {
			if err := cur.addField(f); err != nil {
				return fmt.Errorf("%s: %w", cur.Names[0], err)
			}
		}
		entries = append(entries, cur)
		cur, fields = nil, nil
		return nil
	}
	sc := bufio.NewScanner(bytes.NewReader(src))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	line := 0
	for sc.Scan() {
		line++
		text := sc.Text()
		if strings.TrimSpace(text) == "" || strings.HasPrefix(text, "#") {
			continue
		}
		parts, err := splitFields(text)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		if text[0] != ' ' && text[0] != '\t' {
			if err := flush(); err != nil {
				return nil, err
			}
			if len(parts) == 0 {
				return nil, fmt.Errorf("line %d: entry without names", line)
			}
			cur = newEntry(parts[0])
			parts = parts[1:]
		} else if cur == nil {
			return nil, fmt.Errorf("line %d: capability outside an entry", line)
		}
		fields = append(fields, parts...)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if err := flush(); err != nil {
		return nil, err
	}
	return entries, nil
}

func newEntry(names string) *Entry {
	e := &Entry{Bools: map[string]bool{}, Numbers: map[string]int{}, Strings: map[string]string{}}
	parts := strings.Split(names, "|")
	if n := len(parts); n > 1 && strings.ContainsAny(parts[n-1], " \t") {
		e.Description = parts[n-1]
		parts = parts[:n-1]
	}
	e.Names = parts
	return e
}

// splitFields splits a line at unescaped commas, dropping blanks around
// fields.
func splitFields(line string) ([]string, error) {
	var out []string
	var b strings.Builder
	esc := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case esc:
			b.WriteByte(c)
			esc = false
		case c == '\\':
			b.WriteByte(c)
			esc = true
		case c == ',':
			if f := strings.TrimSpace(b.String()); f != "" {
				out = append(out, f)
			}
			b.Reset()
		default:
			b.WriteByte(c)
		}
	}
	if rest := strings.TrimSpace(b.String()); rest != "" {
		return nil, fmt.Errorf("field %q does not end with a comma", rest)
	}
	return out, nil
}

func (e *Entry) addField(f string) error {
	switch {
	case strings.HasSuffix(f, "@") && !strings.ContainsAny(f, "=#"):
		// Cancelled capability: absent. A string that ends with @
		// (ich1=\E[@) is a value.
		return nil
	case strings.Contains(f, "="):
		i := strings.IndexByte(f, '=')
		name, raw := f[:i], f[i+1:]
		if name == "use" {
			if prev, ok := e.Strings["use"]; ok {
				raw = prev + "," + raw
			}
			e.Strings["use"] = raw
			return nil
		}
		v, err := Unescape(raw)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		e.Strings[name] = v
	case strings.Contains(f, "#"):
		i := strings.IndexByte(f, '#')
		v, err := strconv.ParseInt(f[i+1:], 0, 32)
		if err != nil {
			return fmt.Errorf("%s: %w", f[:i], err)
		}
		e.Numbers[f[:i]] = int(v)
	default:
		e.Bools[f] = true
	}
	return nil
}

// Unescape decodes terminfo string escapes: \E \e (ESC), \n \l \r \t \b
// \f \s, \^ \\ \, \:, octal \nnn (\0 is a NUL, which compiled terminfo
// can only store as \200), and ^X control characters. Padding ($<...>) is kept; the
// encoder removes it.
func Unescape(s string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '^':
			if i+1 >= len(s) {
				return "", fmt.Errorf("trailing ^ in %q", s)
			}
			i++
			n := s[i]
			if n == '?' {
				b.WriteByte(0x7f)
			} else {
				b.WriteByte(n & 0x1f)
			}
		case '\\':
			if i+1 >= len(s) {
				return "", fmt.Errorf("trailing backslash in %q", s)
			}
			i++
			n := s[i]
			switch n {
			case 'E', 'e':
				b.WriteByte(0x1b)
			case 'n', 'l':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case 'b':
				b.WriteByte('\b')
			case 'f':
				b.WriteByte('\f')
			case 's':
				b.WriteByte(' ')
			case '^', '\\', ',', ':':
				b.WriteByte(n)
			case 'a':
				b.WriteByte(0x07)
			default:
				if n >= '0' && n <= '7' {
					j := i
					for j < len(s) && j < i+3 && s[j] >= '0' && s[j] <= '7' {
						j++
					}
					v, _ := strconv.ParseUint(s[i:j], 8, 16)
					b.WriteByte(byte(v))
					i = j - 1
				} else {
					return "", fmt.Errorf("unknown escape \\%c in %q", n, s)
				}
			}
		default:
			b.WriteByte(c)
		}
	}
	return b.String(), nil
}
