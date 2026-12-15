package hpblock

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/nebuloss/pipelette/internal/form"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/termio"
)

// driver is a scripted record driver: it answers each read with the
// next record (or error) and keeps the requests.
type driver struct {
	mu      sync.Mutex
	reads   []termio.ReadOpts
	replies []reply
}

type reply struct {
	rec termio.Record
	err error
}

func (d *driver) ReadRecord(_ context.Context, o termio.ReadOpts) (termio.Record, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.reads = append(d.reads, o)
	if len(d.replies) == 0 {
		return termio.Record{}, termio.ErrBlockRefused
	}
	r := d.replies[0]
	d.replies = d.replies[1:]
	return r.rec, r.err
}

func (d *driver) WriteRecord([]byte, termio.CarriageControl) error { return nil }

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuf) take() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.b.String()
	b.b.Reset()
	return s
}

func block(data string) reply {
	return reply{rec: termio.Record{Data: []byte(data), Reason: termio.ReasonTerminator}}
}

// newTerm makes a terminal on a session whose driver answers the
// terminal ID request with id ("" for no reply), then replies.
func newTerm(t *testing.T, id string, replies ...reply) (*Terminal, *driver, *syncBuf) {
	t.Helper()
	d := &driver{}
	if id != "" {
		d.replies = append(d.replies, reply{rec: termio.Record{Data: []byte(id), Reason: termio.ReasonCR}})
	} else {
		d.replies = append(d.replies, reply{rec: termio.Record{Reason: termio.ReasonTimeout}})
	}
	d.replies = append(d.replies, replies...)
	out := &syncBuf{}
	s := session.New(session.Params{Protocol: "test", Output: out, Term: "hp2392", Driver: d})
	t.Cleanup(func() { s.Close("test end") })
	ht := New(context.Background(), s, Options{Profile: "hp2392"})
	// The terminal ID request: ESC * s ^ and the DC1 the reply waits
	// for (7-2, table 6-3), then an unedited read ended by CR.
	if got := out.take(); got != "\x1b*s^\x11" {
		t.Errorf("ID request %q", got)
	}
	if o := d.reads[0]; o.Block || o.Edited || o.Echo || o.Terminator != '\r' || o.Timeout != DefaultIDTimeout {
		t.Errorf("ID read %+v", o)
	}
	return ht, d, out
}

const panelText = `attr % text high
attr + text
attr ? text underline
attr _ input
attr $ input numeric
attr # input hidden
attr ! input mdt
cursor NUM
key PF3 Exit
key PF8 Sign off now
---
%  TITLE
?  under +
+  Name ===>_NAME    +
+  Num  ===>$NUM +
+  Pass ===>#PW  +
+  Kept ===>!KEPT+
`

func show(t *testing.T, ht *Terminal) {
	t.Helper()
	p, err := form.Parse("test", panelText, nil)
	if err != nil {
		t.Fatal(err)
	}
	sc, err := form.Lay(p, ht.Caps(), map[string]string{"NAME": "ab", "KEPT": "k"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := ht.Show(sc); err != nil {
		t.Fatal(err)
	}
}

// Show, byte by byte, from the manual's sequences (2392A RM 4-23..4-26,
// A-4, A-7, 3-12, 3-14, table 4-1), written here by hand.
func TestShow(t *testing.T) {
	ht, _, out := newTerm(t, "2392A")
	if c := ht.Caps(); c.Family != "hp" || c.Name != "HP 2392A" || c.Label(form.PF(3)) != "f3" || c.Label(form.Enter) != "Enter" || c.Color {
		t.Errorf("caps %+v", c)
	}
	show(t, ht)
	var want strings.Builder
	want.WriteString("\x1bc")                                       // keyboard locked while drawing
	want.WriteString("\x1b&s0G\x1b&s0H\x1b&s1D\x1b&k1B")            // DC1/DC2/DC1 handshake, page, block mode
	want.WriteString("\x1bX\x1bH\x1bJ")                             // format off, home, clear
	want.WriteString("\x1b&a0y3CTITLE")                             // "high" does not show
	want.WriteString("\x1b&a1y3C\x1b&dDunder\x1b&d@")               // underline
	want.WriteString("\x1b&a2y3CName ===>")                         // protected text
	want.WriteString("\x1b&a2y13C\x1b&dJ\x1b[ab      \x1b]\x1b&d@") // field: half-bright inverse (VPLUS "HI")
	want.WriteString("\x1b&a3y3CNum  ===>")
	want.WriteString("\x1b&a3y13C\x1b&dJ\x1b[    \x1b]\x1b&d@") // numeric: no field type on a 2392A
	want.WriteString("\x1b&a4y3CPass ===>")
	want.WriteString("\x1b&a4y13C\x1b&dsJ\x1b[    \x1b]\x1b&d@") // hidden: security
	want.WriteString("\x1b&a5y3CKept ===>")
	want.WriteString("\x1b&a5y13C\x1b&dJ\x1b[k   \x1b]\x1b&d@")
	want.WriteString("\x1bW") // format on
	for n, l := range []string{"", "", "Exit", "", "", "", "", "Sign offnow"} {
		want.WriteString("\x1b&f2a" + string(rune('1'+n)) + "k" + itoa(len(l)) + "d2L" + l + "\x1b" + string(rune('p'+n)))
	}
	want.WriteString("\x1b&jB")     // user labels shown
	want.WriteString("\x1b&a3y13C") // the cursor field
	want.WriteString("\x1bb")       // keyboard unlocked
	if got := out.take(); got != want.String() {
		t.Errorf("Show:\n got %q\nwant %q", got, want.String())
	}
}

func itoa(n int) string {
	if n >= 10 {
		return string(rune('0'+n/10)) + string(rune('0'+n%10))
	}
	return string(rune('0' + n))
}

// A 2394A has field types: numeric is ESC & e 11 E, and an mdt field
// is sent always (permanent MDT, ESC & e p 0 E), after the field start
// (RM94 4-46, 4-47).
func TestShowEdits(t *testing.T) {
	ht, _, out := newTerm(t, "2394A")
	show(t, ht)
	got := out.take()
	for _, w := range []string{"\x1b&dJ\x1b[\x1b&e11E    \x1b]", "\x1b&dJ\x1b[\x1b&ep0Ek   \x1b]"} {
		if !strings.Contains(got, w) {
			t.Errorf("no %q in %q", w, got)
		}
	}
	if f := ht.Facts(); f[1].Value != "2394A" {
		t.Errorf("facts %+v", f)
	}
}

// Read: Enter's fields (GS or US separated, RS ended: table 3-1, 3-20),
// a function key's string and RS (3-13, 6-15), Break, the cursor when
// the terminal sends it (Send Cursor Position mode, 3-9), a refusal.
func TestRead(t *testing.T) {
	ht, d, _ := newTerm(t, "",
		block("JONES   \x1d42  \x1dpw  \x1dk   \x1e"),
		block("A\x1fB\x1e"),
		block("\x1bp\x1e"),
		block("\x1b&a005c003R\x1bw\x1e"),
		block("\x1bx\x1e"),
		reply{rec: termio.Record{Reason: termio.ReasonBreak}},
		reply{err: termio.ErrBlockRefused},
	)
	if ht.Caps().Name != "HP2392" || ht.ID() != "" {
		t.Errorf("no ID: %q %q", ht.Caps().Name, ht.ID())
	}
	show(t, ht)
	read := func() (form.Reply, error) { return ht.Read(context.Background()) }

	r, err := read()
	if err != nil || r.Key != form.Enter || r.Raw != "Enter" || r.Cursor != form.NoPos {
		t.Fatalf("enter: %+v %v", r, err)
	}
	if r.Fields["NAME"] != "JONES" || r.Fields["NUM"] != "42" || r.Fields["PW"] != "pw" || r.Fields["KEPT"] != "k" || len(r.Fields) != 4 {
		t.Errorf("fields %v", r.Fields)
	}
	if o := d.reads[len(d.reads)-1]; !o.Block || o.Terminator != 0x1e || o.Max != maxBlock {
		t.Errorf("block read %+v", o)
	}
	if r, _ = read(); r.Fields["NAME"] != "A" || r.Fields["NUM"] != "B" || len(r.Fields) != 2 {
		t.Errorf("US fields %v", r.Fields)
	}
	if r, _ = read(); r.Key != form.PF(1) || r.Raw != "f1" || r.Fields != nil || r.Extra["AIDHEX"] != "Esc p" {
		t.Errorf("f1: %+v", r)
	}
	if r, _ = read(); r.Key != form.PF(8) || r.Cursor != (form.Pos{Row: 3, Col: 5}) {
		t.Errorf("f8 with the cursor: %+v", r)
	}
	if r, _ = read(); r.Key != form.Other || r.Raw != "Esc x" {
		t.Errorf("other: %+v", r)
	}
	if r, _ = read(); r.Key != form.Attn || r.Raw != "Break" {
		t.Errorf("break: %+v", r)
	}
	if _, err = read(); err != termio.ErrBlockRefused {
		t.Errorf("refusal: %v", err)
	}
}

func TestLabel(t *testing.T) {
	for in, want := range map[string]string{"": "", "Exit": "Exit", "Sign off": "Sign off", "Back (twice)": "Back    (twice)",
		"Disconnect": "Disconnect", "Sign off now": "Sign offnow"} {
		if got := label(in); got != want {
			t.Errorf("label(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTexts(t *testing.T) {
	var srcs []string
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		srcs = append(srcs, string(b))
	}
	if missing, unused := cat.Check(srcs); len(missing)+len(unused) > 0 {
		t.Errorf("missing %v, unused %v", missing, unused)
	}
}
