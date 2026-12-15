package cli

import (
	"errors"
	"strings"
)

// Split cuts a command line into words as a POSIX shell does: blanks
// separate words, single quotes keep everything, double quotes allow
// \" \\ \$ \`, a backslash outside quotes escapes the next character.
func Split(line string) ([]string, error) {
	var (
		words []string
		cur   strings.Builder
		in    bool
		quote rune
		esc   bool
	)
	for _, r := range line {
		switch {
		case esc:
			if quote == '"' && !strings.ContainsRune("\"\\$`", r) {
				cur.WriteRune('\\')
			}
			cur.WriteRune(r)
			esc = false
		case quote == '\'':
			if r == '\'' {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case quote == '"':
			switch r {
			case '"':
				quote = 0
			case '\\':
				esc = true
			default:
				cur.WriteRune(r)
			}
		case r == '\\':
			esc, in = true, true
		case r == '\'' || r == '"':
			quote, in = r, true
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if in {
				words = append(words, cur.String())
				cur.Reset()
				in = false
			}
		default:
			cur.WriteRune(r)
			in = true
		}
	}
	if quote != 0 {
		return nil, errors.New("unterminated quote")
	}
	if esc {
		return nil, errors.New("trailing backslash")
	}
	if in {
		words = append(words, cur.String())
	}
	return words, nil
}

// Command cuts a line into its command name (the first word, ended by
// a blank or one of seps) and the rest, leading blanks removed.
func Command(line, seps string) (name, rest string) {
	line = strings.TrimLeft(line, " \t")
	i := strings.IndexFunc(line, func(r rune) bool {
		return r == ' ' || r == '\t' || strings.ContainsRune(seps, r)
	})
	if i < 0 {
		return line, ""
	}
	return line[:i], strings.TrimLeft(line[i:], " \t")
}

// Param is one parameter of a command line split by Params.
type Param struct {
	// Value is the parameter, quotes kept (MPE passes strings with
	// their quotes); empty for a parameter left out ("A,,C").
	Value string
	// Sep is the separator before it: one of seps, or ' ' after blanks
	// only, 0 for the first.
	Sep byte
}

// Params splits the parameters of a command (what Command left) at the
// separators seps and at blanks, as MPE's CI does: blanks around a
// separator do not count, quoted strings ("..." or '...', the quote
// doubled inside) are one parameter.
func Params(rest, seps string) ([]Param, error) {
	var (
		out   []Param
		cur   strings.Builder
		sep   byte
		quote byte
		have  bool // cur holds a parameter (possibly empty, after a separator)
		blank bool // blanks seen after cur
	)
	flush := func() {
		out = append(out, Param{Value: cur.String(), Sep: sep})
		cur.Reset()
		have, blank = false, false
	}
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		switch {
		case quote != 0:
			cur.WriteByte(c)
			if c == quote {
				if i+1 < len(rest) && rest[i+1] == quote {
					cur.WriteByte(c)
					i++
					continue
				}
				quote = 0
			}
		case strings.IndexByte(seps, c) >= 0:
			if have || len(out) > 0 || sep != 0 {
				flush()
			} else {
				// A separator first: the first parameter was left out.
				out = append(out, Param{})
			}
			sep, have = c, true
		case c == ' ' || c == '\t':
			if cur.Len() > 0 {
				blank = true
			}
		default:
			if blank {
				flush()
				sep = ' '
			}
			if c == '"' || c == '\'' {
				quote = c
			}
			cur.WriteByte(c)
			have = true
		}
	}
	if quote != 0 {
		return nil, errors.New("unterminated quote")
	}
	if have || cur.Len() > 0 {
		flush()
	}
	return out, nil
}
