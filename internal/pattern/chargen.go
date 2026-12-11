// Package pattern produces the test patterns several extensions share.
package pattern

// The RFC 864 character generator uses the 95 printable ASCII characters
// (0x20 to 0x7E) and 72-character lines, each starting one character
// further in the sequence.
const (
	chargenFirst = 0x20
	chargenCount = 95
	// ChargenWidth is the number of characters per line before CR LF.
	ChargenWidth = 72
)

// ChargenLine appends line n (from 0) of the RFC 864 pattern, terminated
// by CR LF, to b.
func ChargenLine(b []byte, n int) []byte {
	start := n % chargenCount
	for i := 0; i < ChargenWidth; i++ {
		b = append(b, byte(chargenFirst+(start+i)%chargenCount))
	}
	return append(b, '\r', '\n')
}
