package progress

import (
	"bytes"
	"reflect"
	"testing"

	"github.com/nebuloss/pipelette/internal/ldisc"
	"github.com/nebuloss/pipelette/internal/term"
)

func table(t *testing.T, entry string) *keyTable {
	t.Helper()
	kt, err := keyData.table(entry, sttyChars(ldisc.Sane()))
	if err != nil {
		t.Fatal(err)
	}
	return kt
}

// KBLABEL is the first label of a key function, the entry's own before
// its tc= entry's (PROTERMCAP's header: "the FIRST label is taken and
// all of the key-sequences are taken as alternates").
func TestLabels(t *testing.T) {
	for _, tc := range []struct {
		entry, fn string
		want      []string
	}{
		{"xterm", "GO", []string{"F1", "CTRL-X", "PF1"}},
		{"xterm", "END-ERROR", []string{"F4", "PF4", "CTRL-E"}},
		{"xterm", "HELP", []string{"F2", "PF2", "ESC-?"}},
		{"vt220", "GO", []string{"PF1", "DO", "CTRL-X"}},
		{"vt220", "END-ERROR", []string{"PF4", "CTRL-E"}},
		{"vt220", "HELP", []string{"PF2", "ESC-?", "HELP-KEY"}},
		{"vt100", "END-ERROR", []string{"F4", "PF4", "CTRL-E"}},
		{"linux", "GO", []string{"F1", "CTRL-X", "PF1"}},
		{"xterm", "STOP", []string{"CTRL-C"}},
		{"xterm", "UNIX-END", []string{"CTRL-D"}},
		{"xterm", "CURSOR-UP", []string{"CURSOR-UP", "CTRL-K"}},
	} {
		got := table(t, tc.entry).Labels(tc.fn)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s %s: %v, want %v", tc.entry, tc.fn, got, tc.want)
		}
	}
	kt := table(t, "vt220")
	if kt.Label("END-ERROR") != "PF4" || kt.Label("NO-SUCH") != "NO-SUCH" {
		t.Errorf("KBLABEL: %s", kt.Label("END-ERROR"))
	}
	if got := kt.Chain; !reflect.DeepEqual(got, []string{"vt220", "vt220v7kf", "v7kf"}) {
		t.Errorf("chain %v", got)
	}
}

// What each terminal sends, as key functions.
func TestSequences(t *testing.T) {
	for _, tc := range []struct {
		entry, seq, fn, label string
	}{
		{"xterm", "\x1b[11~", "GO", "F1"},
		{"xterm", "\x1bOP", "GO", "PF1"},
		{"xterm", "\x1b[14~", "END-ERROR", "F4"},
		{"xterm", "\x1b[20~", "INSERT-MODE", "INS"},
		{"xterm", "\x1b[3~", "DELETE-CHARACTER", "DELETE"},
		{"xterm", "\x1b[8~", "END", "END"},
		{"xterm", "\x1b[4~", "", ""},
		{"xterm", "\x1b[A", "CURSOR-UP", "CURSOR-UP"},
		{"xterm", "\x1bOA", "", ""},
		{"xterm", "\x7f", "BACKSPACE", "BACKSPACE"},
		{"xterm", "\x08", "BACKSPACE", "CTRL-H"},
		{"xterm", "\x03", "STOP", "CTRL-C"},
		{"xterm", "\x04", "UNIX-END", "CTRL-D"},
		{"xterm", "\x18", "GO", "CTRL-X"},
		{"xterm", "\x1b?", "HELP", "ESC-?"},
		{"vt220", "\x1bOP", "GO", "PF1"},
		{"vt220", "\x1bOS", "END-ERROR", "PF4"},
		{"vt220", "\x1b[11~", "", ""},
		{"vt220", "\x1b[29~", "GO", "DO"},
		{"vt220", "\x1b[3~", "DELETE-LINE", "REMOVE"},
		{"vt220", "\x1b[23~?", "HELP", "ESC-?"},
		{"vt220", "\x1b[17~", "PUT", "F6"},
		{"vt220", "\x1b[5~", "PAGE-UP", "PREV-SCRN"},
		{"vt100", "\x1b[11~", "", ""},
		{"vt100", "\x1b\x1b[A", "PAGE-UP", "ESC-UP-ARROW"},
		{"linux", "\x1b[[A", "GO", "F1"},
		{"linux", "\x1b[[D", "END-ERROR", "F4"},
	} {
		kt := table(t, tc.entry)
		prof, _ := term.Lookup(map[string]string{"xterm": "xterm", "vt220": "vt220", "vt100": "vt100", "linux": "linux"}[tc.entry])
		dec := prof.NewDecoder()
		m := &matcher{t: kt}
		for _, k := range dec.Feed([]byte(tc.seq)) {
			m.push(k)
		}
		for _, k := range dec.Flush() {
			m.push(k)
		}
		var got []keyEvent
		for {
			e, ok := m.take()
			if !ok {
				break
			}
			got = append(got, e)
		}
		if len(got) == 0 {
			t.Errorf("%s %q: no key (waiting %v)", tc.entry, tc.seq, m.Waiting())
			continue
		}
		if got[0].Fn != tc.fn || (tc.label != "" && got[0].Label != tc.label) || (tc.fn != "" && len(got) != 1) {
			t.Errorf("%s %q: %+v, want %s(%s)", tc.entry, tc.seq, got, tc.fn, tc.label)
		}
	}
}

// An ESC alone, or F11 on a vt220, waits for the next key; a key that
// completes nothing comes out as itself.
func TestPrefixes(t *testing.T) {
	kt := table(t, "vt220")
	m := &matcher{t: kt}
	m.push(term.Key{Seq: []byte("\x1b[23~"), Cap: "kf11"})
	if _, ok := m.take(); ok || !m.Waiting() || string(m.Pending()) != "\x1b[23~" {
		t.Fatalf("F11 did not wait")
	}
	m.push(term.Key{Seq: []byte("?"), Rune: '?'})
	if e, ok := m.take(); !ok || e.Fn != "HELP" || e.Cap != "kf11" {
		t.Fatalf("F11 ?: %+v", e)
	}
	// ESC then a letter no ESC label has on xterm: ESC, then the letter.
	m = &matcher{t: table(t, "xterm")}
	m.push(term.Key{Seq: []byte("\x1b")})
	m.push(term.Key{Seq: []byte("j"), Rune: 'j'})
	e1, _ := m.take()
	e2, _ := m.take()
	if e1.Label != "ESC" || e1.Fn != "" || e2.Rune != 'j' {
		t.Errorf("ESC j: %+v %+v", e1, e2)
	}
	// ESC ESC [ A on a vt100: one key, PAGE-UP.
	m = &matcher{t: table(t, "vt100")}
	m.push(term.Key{Seq: []byte("\x1b")})
	m.push(term.Key{Seq: []byte("\x1b[A"), Cap: "kcuu1"})
	if e, _ := m.take(); e.Fn != "PAGE-UP" {
		t.Errorf("ESC up: %+v", e)
	}
}

// The stty characters win over PROTERMCAP: CTRL-D is UNIX-END, not
// DELETE-LINE; without them CTRL-D is DELETE-LINE again.
func TestStty(t *testing.T) {
	kt, err := keyData.table("xterm", nil)
	if err != nil {
		t.Fatal(err)
	}
	if b := kt.seqs["\x04"]; b.Fn != "DELETE-LINE" {
		t.Errorf("no stty: CTRL-D is %s", b.Fn)
	}
	if b := table(t, "xterm").seqs["\x04"]; b.Fn != "UNIX-END" || b.Entry != "stty eof" {
		t.Errorf("stty: CTRL-D is %+v", b)
	}
}

// Every key label an entry binds names a key the terminal types it
// serves have (a terminfo key capability), unless keys.json says the
// file binds it for a key the type lacks.
func TestLabelsExistOnTerminals(t *testing.T) {
	for entry, profiles := range keyData.Terms {
		kt := table(t, entry)
		for _, pname := range profiles {
			p, exact := term.Lookup(pname)
			if p == nil || !exact {
				t.Errorf("%s: no terminal profile %s", entry, pname)
				continue
			}
			missing := map[string]bool{}
			for _, l := range keyData.NotOnTerminal[pname] {
				missing[l] = true
			}
			for _, b := range kt.bindings {
				cap, ok := keyData.Labels[b.Label]
				if !ok || b.Seq == "" || missing[b.Label] {
					continue
				}
				if v, ok := p.Capability(cap); !ok || v == "" {
					t.Errorf("%s on %s: %s(%s) names %s, which %s does not have", entry, pname, b.Fn, b.Label, cap, pname)
				}
			}
			for l := range missing {
				if _, ok := keyData.Labels[l]; !ok {
					t.Errorf("not_on_terminal %s: %s is no label of the labels table", pname, l)
				}
			}
		}
	}
}

// The terminal's bytes, through the profile's decoder and the matcher,
// come out as key events whose bytes are the input, in order; nothing
// panics.
func FuzzKeys(f *testing.F) {
	for _, s := range []string{"\x1b[11~", "\x1bOP\x1b[23~?", "\x1b\x1b[A", "abc\x7f\x08", "é€\x1b", "\x1b[23~\x1b[23~", "\x9b\xff\xfe", "\x1b[[A"} {
		f.Add([]byte(s), uint8(0))
	}
	entries := []string{"xterm", "vt220", "vt100", "linux"}
	f.Fuzz(func(t *testing.T, in []byte, which uint8) {
		entry := entries[int(which)%len(entries)]
		kt, err := keyData.table(entry, sttyChars(ldisc.Sane()))
		if err != nil {
			t.Fatal(err)
		}
		prof, _ := term.Lookup(map[string]string{"xterm": "xterm", "vt220": "vt220", "vt100": "vt100", "linux": "linux"}[entry])
		dec := prof.NewDecoder()
		m := &matcher{t: kt}
		var out []byte
		drain := func() {
			for {
				e, ok := m.take()
				if !ok {
					return
				}
				if len(e.Seq) == 0 {
					t.Fatalf("empty key event %+v", e)
				}
				out = append(out, e.Seq...)
			}
		}
		for i := 0; i < len(in); i += 3 {
			for _, k := range dec.Feed(in[i:min(i+3, len(in))]) {
				m.push(k)
			}
			drain()
		}
		for _, k := range dec.Flush() {
			m.push(k)
		}
		drain()
		out = append(out, m.Pending()...)
		if !bytes.Equal(out, in) {
			t.Fatalf("%q came out as %q", in, out)
		}
	})
}
