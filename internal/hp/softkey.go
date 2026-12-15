package hp

import (
	"fmt"
	"strconv"
	"strings"
)

// KeyAttr is what a user key does with its string (3-11, 3-12).
type KeyAttr int

const (
	// KeyNormal: as if typed on the keyboard (N).
	KeyNormal KeyAttr = iota
	// KeyLocal: executed by the terminal only (L).
	KeyLocal
	// KeyTransmit: sent to the host only, in remote mode, with the
	// block terminator and handshake of a short block (T). The default
	// keys are transmit keys.
	KeyTransmit
)

// Limits of a user key definition (3-12).
const (
	Keys           = 8
	MaxLabel       = 16 // two lines of 8 on the screen
	MaxKeyString   = 80
	LabelLineWidth = 8
)

// SoftKey is the definition of user key f1 to f8: its label and the
// string it sends or executes.
type SoftKey struct {
	Key    int // 1 to 8
	Attr   KeyAttr
	Label  string
	String string
}

// DefaultKeyString is the string key n (1 to 8) has after a hard reset
// from the host: ESC p for f1 to ESC w for f8 (3-22, A-3).
func DefaultKeyString(n int) string { return "\x1b" + string(rune('p'+n-1)) }

// DefaultSoftKey is key n as a hard reset leaves it: transmit only,
// labelled fn (3-13).
func DefaultSoftKey(n int) SoftKey {
	return SoftKey{Key: n, Attr: KeyTransmit, Label: "f" + strconv.Itoa(n), String: DefaultKeyString(n)}
}

// Validate checks the key number and the lengths.
func (k SoftKey) Validate() error {
	switch {
	case k.Key < 1 || k.Key > Keys:
		return fmt.Errorf("hp: key %d: keys are 1 to %d", k.Key, Keys)
	case len(k.Label) > MaxLabel:
		return fmt.Errorf("hp: key %d: label longer than %d", k.Key, MaxLabel)
	case len(k.String) > MaxKeyString:
		return fmt.Errorf("hp: key %d: string longer than %d", k.Key, MaxKeyString)
	case k.Attr < KeyNormal || k.Attr > KeyTransmit:
		return fmt.Errorf("hp: key %d: attribute %d", k.Key, k.Attr)
	}
	return nil
}

// Sequence programs the key: ESC & f <attr> a <key> k <label length> d
// <string length> L <label> <string> (3-12). The attribute is left out
// when normal, its default, as in the manual's example. A label or
// string over the limit is cut; Validate reports it.
func (k SoftKey) Sequence() string {
	label, str := cut(k.Label, MaxLabel), cut(k.String, MaxKeyString)
	var b strings.Builder
	b.WriteString("\x1b&f")
	if k.Attr != KeyNormal {
		fmt.Fprintf(&b, "%da", k.Attr)
	}
	fmt.Fprintf(&b, "%dk%dd%dL", k.Key, len(label), len(str))
	b.WriteString(label)
	b.WriteString(str)
	return b.String()
}

// ClearKeyString empties key n's string (string length -1, A-8).
func ClearKeyString(n int) string { return fmt.Sprintf("\x1b&f%dk-1L", n) }

// TriggerKey acts as if key n were pressed (A-8); EnterKey is the
// [Enter] key.
func TriggerKey(n int) string { return fmt.Sprintf("\x1b&f%dE", n) }

// EnterKey is the key number of [Enter] for TriggerKey.
const EnterKey = -1

// Label display (3-14, A-7).
const (
	LabelsOff       = "\x1b&j@" // remove labels and status line; user keys stay active
	LabelsModes     = "\x1b&jA" // the "modes" labels
	LabelsUser      = "\x1b&jB" // enable the user keys and show their labels
	LabelsRestore   = "\x1b&jC" // remove a LabelMessage, restore the labels
	LabelsUnlock    = "\x1b&jR" // enable [User System] and [Menu]
	LabelsLock      = "\x1b&jS" // disable them: the labels stay as they are
	MaxLabelMessage = 160
)

// LabelMessage replaces the labels with a message (up to 160
// characters) until LabelsRestore or [Return] (3-14).
func LabelMessage(msg string) string {
	msg = cut(msg, MaxLabelMessage)
	return fmt.Sprintf("\x1b&j%dL%s", len(msg), msg)
}

// ParseSoftKey reads a key definition as the terminal sends it when the
// user keys menu is transmitted (3-13). It returns the key and the rest
// of s.
func ParseSoftKey(s string) (SoftKey, string, error) {
	// The parameters are digits, signs and lower-case letters: the
	// first capital is the final L.
	i := strings.IndexFunc(s, func(r rune) bool { return r >= 'A' && r <= 'Z' })
	if i < 0 || s[i] != 'L' {
		return SoftKey{}, s, errSyntax
	}
	groups, final, err := parseParams(s[:i+1], "\x1b&f")
	if err != nil {
		return SoftKey{}, s, err
	}
	k := SoftKey{Key: 1}
	labelLen, strLen := 0, final.n
	for _, g := range groups {
		switch g.letter {
		case 'a':
			k.Attr = KeyAttr(g.n)
		case 'k':
			k.Key = g.n
		case 'd':
			labelLen = g.n
		default:
			return SoftKey{}, s, fmt.Errorf("hp: key parameter %q", g.letter)
		}
	}
	rest := s[i+1:]
	if strLen < 0 {
		strLen = 0
	}
	if labelLen+strLen > len(rest) {
		return SoftKey{}, s, fmt.Errorf("hp: key %d: %d bytes announced, %d present", k.Key, labelLen+strLen, len(rest))
	}
	k.Label, k.String = rest[:labelLen], rest[labelLen:labelLen+strLen]
	return k, rest[labelLen+strLen:], nil
}

func cut(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
