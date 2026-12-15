// Package ebcdic translates IBM code page 037 (EBCDIC, US/Canada), the
// text of the 3270 and 5250 data streams, to and from Unicode. The table
// is a file, cp037.txt.
package ebcdic

import (
	_ "embed"
	"strconv"
	"strings"
)

//go:embed res/cp037.txt
var cp037Text string

// toUni and toEBC translate between EBCDIC code page 037 and Unicode.
var (
	toUni [256]rune
	toEBC = map[rune]byte{}
)

func init() {
	i := 0
	for _, line := range strings.Split(cp037Text, "\n") {
		if line == "" || line[0] == '#' {
			continue
		}
		for _, f := range strings.Fields(line) {
			v, err := strconv.ParseUint(f, 16, 32)
			if err != nil || i >= 256 {
				panic("ebcdic: cp037.txt is malformed")
			}
			toUni[i] = rune(v)
			toEBC[rune(v)] = byte(i)
			i++
		}
	}
	if i != 256 {
		panic("ebcdic: cp037.txt does not hold 256 code points")
	}
}

// Encode turns text into EBCDIC; what CP037 lacks becomes '?'.
func Encode(s string) []byte {
	b := make([]byte, 0, len(s))
	for _, r := range s {
		e, ok := toEBC[r]
		if !ok {
			e = toEBC['?']
		}
		b = append(b, e)
	}
	return b
}

// Decode turns EBCDIC into text; nulls (unfilled field positions) are
// dropped.
func Decode(b []byte) string {
	var sb strings.Builder
	for _, x := range b {
		if x != 0 {
			sb.WriteRune(toUni[x])
		}
	}
	return sb.String()
}
