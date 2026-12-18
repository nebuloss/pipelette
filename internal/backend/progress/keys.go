package progress

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/nebuloss/pipelette/internal/ldisc"
	"github.com/nebuloss/pipelette/internal/term"
)

// keyFile is res/keys.json: PROTERMCAP's key function entries.
type keyFile struct {
	Comment       []string              `json:"_comment"`
	CapsFunctions map[string][2]string  `json:"caps_functions"`
	Aliases       map[string]string     `json:"aliases"`
	Stty          map[string]string     `json:"stty"`
	Terms         map[string][]string   `json:"terms"`
	Labels        map[string]string     `json:"labels"`
	NotOnTerminal map[string][]string   `json:"not_on_terminal"`
	Entries       map[string]*entryJSON `json:"entries"`
}

type entryJSON struct {
	Protermcap string            `json:"protermcap"`
	Line       int               `json:"line"`
	TC         string            `json:"tc"`
	Caps       map[string]string `json:"caps"`
	Bindings   [][3]string       `json:"bindings"`
}

// capsOrder is the order the cursor and backspace capabilities are
// added in, after an entry's own bindings.
var capsOrder = []string{"ku", "kd", "kl", "kr", "bc"}

// parseKeyFile reads and checks res/keys.json.
func parseKeyFile(b []byte) (*keyFile, error) {
	var f keyFile
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return nil, err
	}
	for name, e := range f.Entries {
		if e.TC != "" && f.Entries[e.TC] == nil {
			return nil, fmt.Errorf("entry %s: tc=%s: no such entry", name, e.TC)
		}
		for _, bd := range e.Bindings {
			if _, err := term.Unescape(bd[2]); err != nil {
				return nil, fmt.Errorf("entry %s: %s(%s): %w", name, bd[0], bd[1], err)
			}
		}
		for c, v := range e.Caps {
			if _, ok := f.CapsFunctions[c]; !ok {
				return nil, fmt.Errorf("entry %s: capability %s has no key function", name, c)
			}
			if _, err := term.Unescape(v); err != nil {
				return nil, fmt.Errorf("entry %s: %s: %w", name, c, err)
			}
		}
	}
	for entry := range f.Terms {
		if f.Entries[entry] == nil {
			return nil, fmt.Errorf("terms: no entry %s", entry)
		}
	}
	return &f, nil
}

// binding is one key label bound to a key function (or to none: a key
// known by its label only).
type binding struct {
	Fn    string // ABL key function; empty: none
	Label string // key label, as PROTERMCAP spells it
	Seq   string // bytes; empty: a label without a key
	Entry string // the PROTERMCAP entry it comes from
}

// keyTable is a PROTERMCAP entry resolved through its tc= chain, plus
// the stty special characters.
type keyTable struct {
	Name     string
	Chain    []string
	bindings []binding
	seqs     map[string]binding
	prefix   map[string]bool
	labels   map[string][]string // key function -> labels, first is KBLABEL
}

// entryFor is the PROTERMCAP entry serving a terminal profile name, or
// "" when none does.
func (f *keyFile) entryFor(profile string) string {
	names := make([]string, 0, len(f.Terms))
	for n := range f.Terms {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, entry := range names {
		for _, p := range f.Terms[entry] {
			if p == profile {
				return entry
			}
		}
	}
	return ""
}

// table resolves an entry; stty gives the special characters whose
// labels OpenEdge takes from stty (nil: none).
func (f *keyFile) table(name string, stty map[string]byte) (*keyTable, error) {
	if f.Entries[name] == nil {
		return nil, fmt.Errorf("no PROTERMCAP entry %q", name)
	}
	t := &keyTable{Name: name, seqs: map[string]binding{}, prefix: map[string]bool{}, labels: map[string][]string{}}
	// The stty characters first: they win over the file.
	for _, cc := range []string{"intr", "quit", "eof"} {
		c, ok := stty[cc]
		if !ok || c == 0 {
			continue
		}
		t.add(binding{Fn: f.Stty[cc], Label: ctrlLabel(c), Seq: string([]byte{c}), Entry: "stty " + cc})
	}
	seen := map[string]bool{}
	for e := name; e != ""; e = f.Entries[e].TC {
		if seen[e] {
			return nil, fmt.Errorf("entry %s: tc= loop", name)
		}
		seen[e] = true
		t.Chain = append(t.Chain, e)
		ej := f.Entries[e]
		for _, bd := range ej.Bindings {
			seq, _ := term.Unescape(bd[2])
			fn := bd[0]
			if a, ok := f.Aliases[fn]; ok {
				fn = a
			}
			t.add(binding{Fn: fn, Label: bd[1], Seq: seq, Entry: e})
		}
		for _, c := range capsOrder {
			v, ok := ej.Caps[c]
			if !ok {
				continue
			}
			seq, _ := term.Unescape(v)
			lf := f.CapsFunctions[c]
			t.add(binding{Fn: lf[1], Label: lf[0], Seq: seq, Entry: e})
		}
	}
	return t, nil
}

func (t *keyTable) add(b binding) {
	if b.Fn != "" && !contains(t.labels[b.Fn], b.Label) {
		t.labels[b.Fn] = append(t.labels[b.Fn], b.Label)
	}
	t.bindings = append(t.bindings, b)
	if b.Seq == "" {
		return
	}
	if _, dup := t.seqs[b.Seq]; dup {
		return
	}
	t.seqs[b.Seq] = b
	for i := 1; i < len(b.Seq); i++ {
		t.prefix[b.Seq[:i]] = true
	}
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// Label is KBLABEL(fn): the first label of the key function, or the
// function's name when no key has it.
func (t *keyTable) Label(fn string) string {
	if l := t.labels[fn]; len(l) > 0 {
		return l[0]
	}
	return fn
}

// Labels are every label of a key function, in order.
func (t *keyTable) Labels(fn string) []string { return t.labels[fn] }

// ctrlLabel is a control character's key label, as PROTERMCAP writes
// them (CTRL-C).
func ctrlLabel(c byte) string {
	switch {
	case c == 0x7f:
		return "DEL"
	case c == 0x1b:
		return "ESC"
	case c < 0x20:
		return "CTRL-" + string(rune(c+0x40))
	}
	return string(rune(c))
}

// sttyChars are the stty special characters of the session's modes.
func sttyChars(m ldisc.Modes) map[string]byte {
	return map[string]byte{"intr": m.CC[ldisc.VINTR], "quit": m.CC[ldisc.VQUIT], "eof": m.CC[ldisc.VEOF]}
}

// keyEvent is one key as the application sees it: a key function and
// its label, or a character.
type keyEvent struct {
	Fn    string // key function; empty: none
	Label string // key label
	Seq   []byte // the bytes received
	Rune  rune   // a printable character, when no key function
	Entry string // the PROTERMCAP entry (or stty) the binding is from
	Cap   string // the terminfo capability the terminal profile names the first key by
}

// matcher turns decoded keys into key events with a key table. A
// sequence that begins a longer binding waits for the next key, as the
// ESC-prefixed labels (ESC-?, F11 then ? on a vt220) do.
type matcher struct {
	t     *keyTable
	chord []term.Key
	ready []keyEvent
}

func concat(ks []term.Key) string {
	var b strings.Builder
	for _, k := range ks {
		b.Write(k.Seq)
	}
	return b.String()
}

// push adds a decoded key.
func (m *matcher) push(k term.Key) {
	m.chord = append(m.chord, k)
	m.resolve()
}

// Waiting reports whether keys wait for the rest of a binding; Pending
// gives them.
func (m *matcher) Waiting() bool { return len(m.chord) > 0 }
func (m *matcher) Pending() []byte {
	return []byte(concat(m.chord))
}

// take returns the next key event, if any.
func (m *matcher) take() (keyEvent, bool) {
	if len(m.ready) == 0 {
		return keyEvent{}, false
	}
	e := m.ready[0]
	m.ready = m.ready[1:]
	return e, true
}

func (m *matcher) resolve() {
	for len(m.chord) > 0 {
		s := concat(m.chord)
		if m.t.prefix[s] {
			return
		}
		if b, ok := m.t.seqs[s]; ok {
			m.emit(b, m.chord)
			m.chord = nil
			return
		}
		// No binding: the longest run of keys that is one, else the
		// first key alone.
		n := len(m.chord) - 1
		for ; n > 0; n-- {
			if _, ok := m.t.seqs[concat(m.chord[:n])]; ok {
				break
			}
		}
		if n == 0 {
			m.ready = append(m.ready, plain(m.chord[0]))
			m.chord = m.chord[1:]
			continue
		}
		m.emit(m.t.seqs[concat(m.chord[:n])], m.chord[:n])
		m.chord = m.chord[n:]
	}
}

func (m *matcher) emit(b binding, ks []term.Key) {
	m.ready = append(m.ready, keyEvent{Fn: b.Fn, Label: b.Label, Seq: []byte(concat(ks)), Entry: b.Entry, Cap: ks[0].Cap})
}

// plain is a key no binding names: a character, or a key known by its
// terminfo name only.
func plain(k term.Key) keyEvent {
	e := keyEvent{Seq: append([]byte(nil), k.Seq...), Rune: k.Rune, Cap: k.Cap}
	switch {
	case k.Rune != 0:
		e.Label = string(k.Rune)
	case len(k.Seq) == 1:
		e.Label = ctrlLabel(k.Seq[0])
	case k.Cap != "":
		e.Label = term.KeyName(k.Cap)
	default:
		e.Label = term.Escape(k.Seq)
	}
	return e
}
