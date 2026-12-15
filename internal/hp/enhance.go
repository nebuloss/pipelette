package hp

import "strings"

// Enhancement is a set of display enhancements (table 4-1, 4-21). On the
// terminal an enhancement is a mark in display memory: it applies from
// the cursor to the end of the line or to the next mark.
type Enhancement uint8

// The enhancements. The first four are the bits of the letter after
// ESC & d ('@' + bits); Security makes the characters invisible.
const (
	Blink Enhancement = 1 << iota
	Inverse
	Underline
	HalfBright
	Security
)

// EndEnhancement ends every enhancement: ESC & d @.
const EndEnhancement = "\x1b&d@"

// Sequence is the ESC & d sequence that starts e: ESC & d @ to O, ESC & d
// S for security alone, ESC & d s A to O for security with others (4-21).
func (e Enhancement) Sequence() string {
	c := '@' + byte(e&0x0F)
	switch {
	case e&Security == 0:
		return "\x1b&d" + string(c)
	case c == '@':
		return "\x1b&dS"
	}
	return "\x1b&ds" + string(c)
}

// ParseEnhancement reads the code after ESC & d: "A" to "O", "@", "S",
// or "s" and a letter.
func ParseEnhancement(code string) (Enhancement, bool) {
	var e Enhancement
	if code == "S" {
		return Security, true
	}
	if strings.HasPrefix(code, "s") {
		e = Security
		code = code[1:]
	}
	if len(code) != 1 || code[0] < '@' || code[0] > 'O' {
		return 0, false
	}
	return e | Enhancement(code[0]-'@'), true
}

// String names the enhancements, for logs and test screens.
func (e Enhancement) String() string {
	var names []string
	for _, x := range []struct {
		bit  Enhancement
		name string
	}{{Blink, "blink"}, {Inverse, "inverse"}, {Underline, "underline"}, {HalfBright, "half-bright"}, {Security, "security"}} {
		if e&x.bit != 0 {
			names = append(names, x.name)
		}
	}
	if len(names) == 0 {
		return "normal"
	}
	return strings.Join(names, "+")
}
