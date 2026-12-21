package charmode

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/nebuloss/pipelette/internal/form"
	"github.com/nebuloss/pipelette/internal/form/fieldedit"
	"github.com/nebuloss/pipelette/internal/term"
)

// action is what a key does: a form key ends the read, an editing
// operation changes the fields.
type action struct {
	key form.Key
	op  fieldedit.Op
}

// Keymap turns a character terminal's keys into actions: res/keys.json.
type Keymap struct {
	caps      map[string]action
	seqs      map[string]action
	prefixes  map[string]bool
	labels    map[form.Key]string
	fallbacks map[form.Key]string
}

type keymapJSON struct {
	Comment   []string          `json:"_comment"`
	Caps      map[string]string `json:"caps"`
	Sequences map[string]string `json:"sequences"`
	Labels    map[string]string `json:"labels"`
	Fallbacks map[string]string `json:"fallback_labels"`
}

// ParseKeymap reads a key map file.
func ParseKeymap(b []byte) (*Keymap, error) {
	var j keymapJSON
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&j); err != nil {
		return nil, err
	}
	keys := map[form.Key]bool{}
	for _, k := range form.Keys() {
		keys[k] = true
	}
	ops := map[fieldedit.Op]bool{}
	for _, o := range fieldedit.Ops {
		ops[o] = true
	}
	act := func(v string) (action, error) {
		switch {
		case keys[form.Key(v)]:
			return action{key: form.Key(v)}, nil
		case ops[fieldedit.Op(v)]:
			return action{op: fieldedit.Op(v)}, nil
		}
		return action{}, fmt.Errorf("%q is neither a key nor an editing operation", v)
	}
	m := &Keymap{caps: map[string]action{}, seqs: map[string]action{}, prefixes: map[string]bool{},
		labels: map[form.Key]string{}, fallbacks: map[form.Key]string{}}
	for c, v := range j.Caps {
		a, err := act(v)
		if err != nil {
			return nil, fmt.Errorf("caps %s: %w", c, err)
		}
		m.caps[c] = a
	}
	for s, v := range j.Sequences {
		a, err := act(v)
		if err != nil {
			return nil, fmt.Errorf("sequence %s: %w", s, err)
		}
		seq, err := unescape(s)
		if err != nil {
			return nil, err
		}
		m.seqs[seq] = a
		for i := 1; i < len(seq); i++ {
			m.prefixes[seq[:i]] = true
		}
	}
	for name, src := range map[string]map[string]string{"labels": j.Labels, "fallback_labels": j.Fallbacks} {
		dst := m.labels
		if name == "fallback_labels" {
			dst = m.fallbacks
		}
		for k, v := range src {
			if !keys[form.Key(k)] {
				return nil, fmt.Errorf("%s: %q is not a key", name, k)
			}
			dst[form.Key(k)] = v
		}
	}
	return m, nil
}

// unescape reads terminfo notation: \E is ESC, ^X a control character,
// ^? DEL, \\ and \^ themselves.
func unescape(s string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\\' && i+1 < len(s):
			i++
			switch s[i] {
			case 'E', 'e':
				b.WriteByte(0x1b)
			case '\\', '^':
				b.WriteByte(s[i])
			default:
				return "", fmt.Errorf("sequence %q: unknown escape \\%c", s, s[i])
			}
		case c == '^' && i+1 < len(s):
			i++
			switch x := s[i]; {
			case x == '?':
				b.WriteByte(0x7f)
			case x >= '@' && x <= '_':
				b.WriteByte(x - '@')
			case x >= 'a' && x <= 'z':
				b.WriteByte(x - 'a' + 1)
			default:
				return "", fmt.Errorf("sequence %q: ^%c is no control character", s, x)
			}
		default:
			b.WriteByte(c)
		}
	}
	if b.Len() == 0 {
		return "", fmt.Errorf("empty sequence")
	}
	return b.String(), nil
}

// Labels are the key labels for a profile: a key with a capability the
// profile lacks gets its fallback label, one the keyboard can send.
func (m *Keymap) Labels(p term.Profile) map[form.Key]string {
	out := map[form.Key]string{}
	for k, v := range m.labels {
		out[k] = v
	}
	has := map[form.Key]bool{}
	for c, a := range m.caps {
		if _, ok := p.Capability(c); ok && a.key != "" {
			has[a.key] = true
		}
	}
	for k, v := range m.fallbacks {
		if !has[k] {
			out[k] = v
		}
	}
	return out
}

// matcher finds sequences over several decoded keys.
type matcher struct {
	m       *Keymap
	pending []term.Key
	seq     []byte
}

// result is a decoded key after the key map: an action, or a key that
// is no sequence (typed, or ignored).
type result struct {
	act   *action
	key   term.Key // the last key of a sequence, or the plain key
	seq   []byte   // every byte of the sequence
	plain bool
}

// feed takes one key and returns what is complete.
func (mt *matcher) feed(k term.Key) []result {
	if k.Cap != "" {
		if a, ok := mt.m.caps[k.Cap]; ok {
			out := mt.flush()
			return append(out, result{act: &a, key: k, seq: k.Seq})
		}
	}
	seq := append(append([]byte(nil), mt.seq...), k.Seq...)
	if a, ok := mt.m.seqs[string(seq)]; ok {
		mt.pending, mt.seq = nil, nil
		return []result{{act: &a, key: k, seq: seq}}
	}
	if mt.m.prefixes[string(seq)] {
		mt.pending = append(mt.pending, k)
		mt.seq = seq
		return nil
	}
	if len(mt.pending) == 0 {
		return []result{{key: k, seq: k.Seq, plain: true}}
	}
	// The pending keys make no sequence: the first is plain, the rest
	// are tried again.
	keys := append(mt.pending[1:], k)
	out := []result{{key: mt.pending[0], seq: mt.pending[0].Seq, plain: true}}
	mt.pending, mt.seq = nil, nil
	for _, x := range keys {
		out = append(out, mt.feed(x)...)
	}
	return out
}

// flush gives out the pending keys as plain ones.
func (mt *matcher) flush() []result {
	var out []result
	for _, k := range mt.pending {
		out = append(out, result{key: k, seq: k.Seq, plain: true})
	}
	mt.pending, mt.seq = nil, nil
	return out
}

// Action is a key after the key map: a form key (Key), a field editing
// operation (Op), or a character typed (Rune). An unmapped control key
// or sequence is none of these.
type Action struct {
	Key  form.Key
	Op   fieldedit.Op
	Rune rune
}

// Reader turns what a character terminal's keyboard sends into
// actions, with the key map and the profile's key capabilities: the
// form terminal's keyboard for a client that draws a block-mode screen
// on a character terminal (the admin UI's 3270 and 5250 terminals).
type Reader struct {
	dec *term.Decoder
	mt  matcher
}

// NewReader reads the keys of a terminal of profile p.
func (m *Keymap) NewReader(p term.Profile) *Reader {
	return &Reader{dec: p.NewDecoder(), mt: matcher{m: m}}
}

// Feed takes bytes and returns the actions they complete.
func (r *Reader) Feed(b []byte) []Action {
	var out []Action
	for _, k := range r.dec.Feed(b) {
		out = append(out, actions(r.mt.feed(k))...)
	}
	return out
}

// Pending reports whether a key may still be completed: the caller
// calls Flush after its ESC timeout.
func (r *Reader) Pending() bool { return r.dec.Pending() || len(r.mt.pending) > 0 }

// Flush ends what is pending: a lone ESC, a sequence never finished.
func (r *Reader) Flush() []Action {
	var out []Action
	for _, k := range r.dec.Flush() {
		out = append(out, actions(r.mt.feed(k))...)
	}
	return append(out, actions(r.mt.flush())...)
}

func actions(rs []result) []Action {
	var out []Action
	for _, x := range rs {
		switch {
		case x.act != nil:
			out = append(out, Action{Key: x.act.key, Op: x.act.op})
		case x.key.Rune != 0:
			out = append(out, Action{Rune: x.key.Rune})
		}
	}
	return out
}
