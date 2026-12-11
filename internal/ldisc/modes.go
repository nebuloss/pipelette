package ldisc

import (
	"fmt"
	"strings"
)

// Flag is one termios flag. Input, local and output flags share one set:
// the names are unique, which is all pipelette needs.
type Flag uint32

// Input flags (POSIX c_iflag, plus Linux IUTF8).
const (
	IGNCR Flag = 1 << iota
	ICRNL
	INLCR
	ISTRIP
	IXON
	IXANY
	IUTF8
	// Local flags (c_lflag).
	ISIG
	ICANON
	ECHO
	ECHOE
	ECHOK
	ECHONL
	ECHOCTL
	ECHOKE
	NOFLSH
	IEXTEN
	// Output flags (c_oflag).
	OPOST
	ONLCR
	OCRNL
	ONOCR
	ONLRET
)

var flagNames = []struct {
	f    Flag
	name string
}{
	{IGNCR, "igncr"}, {ICRNL, "icrnl"}, {INLCR, "inlcr"}, {ISTRIP, "istrip"},
	{IXON, "ixon"}, {IXANY, "ixany"}, {IUTF8, "iutf8"},
	{ISIG, "isig"}, {ICANON, "icanon"}, {IEXTEN, "iexten"}, {ECHO, "echo"},
	{ECHOE, "echoe"}, {ECHOK, "echok"}, {ECHONL, "echonl"}, {ECHOCTL, "echoctl"},
	{ECHOKE, "echoke"}, {NOFLSH, "noflsh"},
	{OPOST, "opost"}, {ONLCR, "onlcr"}, {OCRNL, "ocrnl"}, {ONOCR, "onocr"}, {ONLRET, "onlret"},
}

// FlagByName returns the flag called name (stty spelling).
func FlagByName(name string) (Flag, bool) {
	for _, fn := range flagNames {
		if fn.name == name {
			return fn.f, true
		}
	}
	return 0, false
}

// Name is the stty spelling of a single flag.
func (f Flag) Name() string {
	for _, fn := range flagNames {
		if fn.f == f {
			return fn.name
		}
	}
	return fmt.Sprintf("flag(%#x)", uint32(f))
}

// CC indexes the special characters (POSIX c_cc).
type CC int

const (
	VINTR CC = iota
	VQUIT
	VERASE
	VKILL
	VEOF
	VEOL
	VEOL2
	VSTART
	VSTOP
	VSUSP
	VREPRINT
	VWERASE
	VLNEXT
	VDISCARD
	NCC
)

var ccNames = [NCC]string{
	VINTR: "intr", VQUIT: "quit", VERASE: "erase", VKILL: "kill", VEOF: "eof",
	VEOL: "eol", VEOL2: "eol2", VSTART: "start", VSTOP: "stop", VSUSP: "susp",
	VREPRINT: "rprnt", VWERASE: "werase", VLNEXT: "lnext", VDISCARD: "discard",
}

// CCByName returns the special character called name (stty spelling).
func CCByName(name string) (CC, bool) {
	for i, n := range ccNames {
		if n == name {
			return CC(i), true
		}
	}
	return 0, false
}

// Name is the stty spelling.
func (c CC) Name() string {
	if c >= 0 && c < NCC {
		return ccNames[c]
	}
	return fmt.Sprintf("cc(%d)", int(c))
}

// Disabled is the value of a special character that is turned off
// (_POSIX_VDISABLE on Linux).
const Disabled byte = 0

// Modes is a termios state.
type Modes struct {
	Flags Flag
	CC    [NCC]byte
}

// Has reports whether every flag in f is set.
func (m Modes) Has(f Flag) bool { return m.Flags&f == f }

// Set turns flags on or off.
func (m *Modes) Set(f Flag, on bool) {
	if on {
		m.Flags |= f
	} else {
		m.Flags &^= f
	}
}

// Sane returns the state of `stty sane` on Linux, with UTF-8 input.
func Sane() Modes {
	m := Modes{Flags: ICRNL | IXON | IUTF8 | ISIG | ICANON | IEXTEN | ECHO | ECHOE | ECHOK | ECHOCTL | ECHOKE | OPOST | ONLCR}
	m.CC = [NCC]byte{
		VINTR: 0x03, VQUIT: 0x1c, VERASE: 0x7f, VKILL: 0x15, VEOF: 0x04,
		VSTART: 0x11, VSTOP: 0x13, VSUSP: 0x1a, VREPRINT: 0x12, VWERASE: 0x17,
		VLNEXT: 0x16, VDISCARD: 0x0f,
	}
	return m
}

// MakeRaw returns m changed as cfmakeraw(3) does; special characters are
// kept, so restoring the previous modes gives them back unchanged.
func MakeRaw(m Modes) Modes {
	m.Flags &^= IGNCR | ICRNL | INLCR | ISTRIP | IXON | ECHO | ECHONL | ICANON | ISIG | IEXTEN | OPOST
	return m
}

// CaretNotation spells a byte as stty and ECHOCTL do: ^C, ^?, or itself.
func CaretNotation(b byte) string {
	switch {
	case b == Disabled:
		return "<undef>"
	case b < 0x20:
		return "^" + string(rune(b+0x40))
	case b == 0x7f:
		return "^?"
	case b >= 0x80:
		return fmt.Sprintf("M-%s", CaretNotation(b-0x80))
	}
	return string(rune(b))
}

// String renders the modes like `stty -a`: special characters, then flags
// with a leading '-' when off.
func (m Modes) String() string {
	var b strings.Builder
	for i := CC(0); i < NCC; i++ {
		if i > 0 {
			b.WriteString("; ")
		}
		fmt.Fprintf(&b, "%s = %s", i.Name(), CaretNotation(m.CC[i]))
	}
	b.WriteString("\n")
	for i, fn := range flagNames {
		if i > 0 {
			b.WriteString(" ")
		}
		if !m.Has(fn.f) {
			b.WriteString("-")
		}
		b.WriteString(fn.name)
	}
	return b.String()
}
