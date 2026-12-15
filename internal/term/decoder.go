package term

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/nebuloss/pipelette/internal/term/vtparse"
)

// Key is one decoded unit of keyboard input.
type Key struct {
	// Seq is the exact bytes received.
	Seq []byte
	// Cap is the terminfo key capability ("kcuu1") when the profile
	// knows the sequence.
	Cap string
	// Rune is set for a printable character.
	Rune rune
}

// Name is a human-readable name: the key's name, the character, a
// control character in caret notation, or the unknown sequence escaped.
func (k Key) Name() string {
	switch {
	case k.Cap != "":
		return KeyName(k.Cap)
	case k.Rune != 0:
		return string(k.Rune)
	case len(k.Seq) == 1 && k.Seq[0] == 0x1b:
		return "Escape"
	case len(k.Seq) == 1 && k.Seq[0] == '\r':
		return "Return"
	case len(k.Seq) == 1 && k.Seq[0] == '\t':
		return "Tab"
	case len(k.Seq) == 1 && k.Seq[0] < 0x20:
		return "Ctrl-" + string(rune(k.Seq[0]+0x40))
	case len(k.Seq) == 1 && k.Seq[0] == 0x7f:
		return "Delete (DEL)"
	}
	return "unknown " + Escape(k.Seq)
}

// Escape shows bytes with control characters visible (ESC as \E).
func Escape(b []byte) string {
	var sb strings.Builder
	for _, c := range b {
		switch {
		case c == 0x1b:
			sb.WriteString(`\E`)
		case c < 0x20:
			sb.WriteByte('^')
			sb.WriteByte(c + 0x40)
		case c == 0x7f:
			sb.WriteString("^?")
		case c >= 0x80:
			fmt.Fprintf(&sb, `\x%02x`, c)
		default:
			sb.WriteByte(c)
		}
	}
	return sb.String()
}

// Decoder turns keyboard bytes into keys with a profile's key table.
type Decoder struct {
	keys    map[string]string
	prefix  map[string]bool
	pending []byte
}

func newDecoder(keys map[string]string) *Decoder {
	d := &Decoder{keys: keys, prefix: map[string]bool{}}
	for seq := range keys {
		for i := 1; i < len(seq); i++ {
			d.prefix[seq[:i]] = true
		}
	}
	return d
}

// Feed adds input and returns the keys completed by it. An incomplete
// sequence (or a lone ESC) stays pending until more input or Flush.
func (d *Decoder) Feed(b []byte) []Key {
	d.pending = append(d.pending, b...)
	var out []Key
	for len(d.pending) > 0 {
		n, k := d.next(d.pending)
		if n == 0 {
			break
		}
		out = append(out, k)
		d.pending = d.pending[n:]
	}
	return out
}

// Pending reports whether input is waiting for more bytes; the caller
// calls Flush after a short silence (a lone ESC key press).
func (d *Decoder) Pending() bool { return len(d.pending) > 0 }

// Flush returns what is pending as keys, as-is.
func (d *Decoder) Flush() []Key {
	var out []Key
	for len(d.pending) > 0 {
		n, k := d.next(d.pending)
		if n == 0 {
			// Incomplete: give it out raw, byte by byte for an ESC or
			// another control character, whole for a partial UTF-8
			// character.
			n = 1
			if d.pending[0] >= 0x80 {
				n = len(d.pending)
			}
			k = d.match(d.pending[:n])
		}
		out = append(out, k)
		d.pending = d.pending[n:]
	}
	return out
}

func (d *Decoder) match(seq []byte) Key {
	k := Key{Seq: append([]byte(nil), seq...)}
	if c, ok := d.keys[string(seq)]; ok {
		k.Cap = c
	}
	return k
}

// next decodes one key at the start of b; n is 0 when more is needed.
func (d *Decoder) next(b []byte) (int, Key) {
	if b[0] == 0x1b || d.prefix[string(b[:1])] {
		// The longest known key sequence wins, so VT52 keys (ESC A) and
		// ECMA-48 ones are both found, and so are keys that start with
		// another control character (TeleVideo's SOH @ CR for F1).
		for l := min(len(b), 16); l >= 2; l-- {
			if _, ok := d.keys[string(b[:l])]; ok {
				if l == len(b) || !d.prefix[string(b[:l+1])] {
					return l, d.match(b[:l])
				}
			}
		}
		if d.prefix[string(b)] {
			return 0, Key{}
		}
	}
	if b[0] == 0x1b {
		n, kind := vtparse.Split(b)
		if kind == vtparse.Incomplete {
			return 0, Key{}
		}
		return n, d.match(b[:n])
	}
	if c, ok := d.keys[string(b[:1])]; ok {
		return 1, Key{Seq: []byte{b[0]}, Cap: c}
	}
	if b[0] < 0x20 || b[0] == 0x7f {
		return 1, Key{Seq: []byte{b[0]}}
	}
	if b[0] < 0x80 {
		return 1, Key{Seq: []byte{b[0]}, Rune: rune(b[0])}
	}
	if !utf8.FullRune(b) {
		return 0, Key{}
	}
	r, n := utf8.DecodeRune(b)
	k := Key{Seq: append([]byte(nil), b[:n]...)}
	if r != utf8.RuneError {
		k.Rune = r
	}
	return n, k
}
