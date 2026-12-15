package term

import (
	"fmt"
	"strconv"
	"strings"
)

// Tparm evaluates a terminfo parameterized string (terminfo(5),
// "Parameterized Strings"; X/Open Curses Issue 7 section 4.1) with up to
// nine parameters, each an int or a string. Static variables (%P[A-Z])
// live in statics, which may be nil.
func Tparm(s string, statics *[26]any, params ...any) (string, error) {
	var p [9]any
	for i := range p {
		p[i] = 0
	}
	copy(p[:], params)
	if statics == nil {
		statics = new([26]any)
	}
	var dyn [26]any
	var stack []any
	var out strings.Builder
	incremented := false

	pop := func() any {
		if len(stack) == 0 {
			return 0
		}
		v := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		return v
	}
	popInt := func() int {
		switch v := pop().(type) {
		case int:
			return v
		case string:
			n, _ := strconv.Atoi(v)
			return n
		}
		return 0
	}
	push := func(v any) { stack = append(stack, v) }
	boolInt := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}

	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '%' {
			out.WriteByte(c)
			continue
		}
		i++
		if i >= len(s) {
			// A % ending the string is the terminal's own byte (TeleVideo
			// rmacs=\E%): applications send parameterless strings with
			// tputs, which never reads %, so it reaches the terminal.
			out.WriteByte('%')
			break
		}
		c = s[i]
		switch c {
		case '%':
			out.WriteByte('%')
		case 'c':
			out.WriteByte(byte(popInt()))
		case 'p':
			i++
			if i >= len(s) || s[i] < '1' || s[i] > '9' {
				return "", fmt.Errorf("tparm: bad %%p in %q", s)
			}
			push(p[s[i]-'1'])
		case 'P', 'g':
			i++
			if i >= len(s) {
				return "", fmt.Errorf("tparm: bad %%%c in %q", c, s)
			}
			v := s[i]
			var slot *any
			switch {
			case v >= 'a' && v <= 'z':
				slot = &dyn[v-'a']
			case v >= 'A' && v <= 'Z':
				slot = &statics[v-'A']
			default:
				return "", fmt.Errorf("tparm: bad variable %q in %q", v, s)
			}
			if c == 'P' {
				*slot = pop()
			} else {
				if *slot == nil {
					*slot = 0
				}
				push(*slot)
			}
		case '\'':
			if i+2 >= len(s) || s[i+2] != '\'' {
				return "", fmt.Errorf("tparm: bad character constant in %q", s)
			}
			push(int(s[i+1]))
			i += 2
		case '{':
			j := strings.IndexByte(s[i:], '}')
			if j < 0 {
				return "", fmt.Errorf("tparm: unterminated %%{ in %q", s)
			}
			n, err := strconv.Atoi(s[i+1 : i+j])
			if err != nil {
				return "", fmt.Errorf("tparm: bad constant in %q", s)
			}
			push(n)
			i += j
		case 'l':
			v, _ := pop().(string)
			push(len(v))
		case '+', '-', '*', '/', 'm', '&', '|', '^', '=', '>', '<', 'A', 'O':
			b, a := popInt(), popInt()
			var r int
			switch c {
			case '+':
				r = a + b
			case '-':
				r = a - b
			case '*':
				r = a * b
			case '/':
				if b != 0 {
					r = a / b
				}
			case 'm':
				if b != 0 {
					r = a % b
				}
			case '&':
				r = a & b
			case '|':
				r = a | b
			case '^':
				r = a ^ b
			case '=':
				r = boolInt(a == b)
			case '>':
				r = boolInt(a > b)
			case '<':
				r = boolInt(a < b)
			case 'A':
				r = boolInt(a != 0 && b != 0)
			case 'O':
				r = boolInt(a != 0 || b != 0)
			}
			push(r)
		case '!':
			push(boolInt(popInt() == 0))
		case '~':
			push(^popInt())
		case 'i':
			if !incremented {
				for k := 0; k < 2; k++ {
					if n, ok := p[k].(int); ok {
						p[k] = n + 1
					}
				}
				incremented = true
			}
		case '?', ';':
			// Start and end of a conditional: nothing to do when running.
		case 't':
			if popInt() == 0 {
				// Skip to the matching %e (then run the else part) or %;.
				k, err := skip(s, i+1, true)
				if err != nil {
					return "", err
				}
				i = k
			}
		case 'e':
			// Reached the end of a then part: skip the rest to %;.
			k, err := skip(s, i+1, false)
			if err != nil {
				return "", err
			}
			i = k
		default:
			// printf-style: %[[:]flags][width[.precision]][doxXs]
			j := i
			if j < len(s) && s[j] == ':' {
				j++
			}
			for j < len(s) && strings.IndexByte("-+# ", s[j]) >= 0 {
				j++
			}
			for j < len(s) && (s[j] >= '0' && s[j] <= '9' || s[j] == '.') {
				j++
			}
			if j >= len(s) || strings.IndexByte("doxXs", s[j]) < 0 {
				return "", fmt.Errorf("tparm: unknown %%%c in %q", c, s)
			}
			spec := "%" + strings.TrimPrefix(s[i:j], ":") + string(s[j])
			if s[j] == 's' {
				v := pop()
				fmt.Fprintf(&out, spec, fmt.Sprint(v))
			} else {
				fmt.Fprintf(&out, spec, popInt())
			}
			i = j
		}
	}
	return out.String(), nil
}

// skip moves past a conditional part starting at i. With toElse it stops
// after a %e of the same level (to run the else part) or after %;;
// otherwise only after %;. It returns the index of the last byte read.
func skip(s string, i int, toElse bool) (int, error) {
	level := 0
	for ; i < len(s); i++ {
		if s[i] != '%' || i+1 >= len(s) {
			continue
		}
		i++
		switch s[i] {
		case '?':
			level++
		case ';':
			if level == 0 {
				return i, nil
			}
			level--
		case 'e':
			if level == 0 && toElse {
				return i, nil
			}
		case '\'':
			i += 2
		}
	}
	return 0, fmt.Errorf("tparm: unterminated conditional in %q", s)
}

// StripPadding removes terminfo delays ($<5>, $<2*/>): pipelette does
// not pad output with fill characters.
func StripPadding(s string) string {
	for {
		i := strings.Index(s, "$<")
		if i < 0 {
			return s
		}
		j := strings.IndexByte(s[i:], '>')
		if j < 0 {
			return s
		}
		s = s[:i] + s[i+j+1:]
	}
}
