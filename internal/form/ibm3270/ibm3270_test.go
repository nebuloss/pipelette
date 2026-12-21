package ibm3270

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/form"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/term"
	"github.com/nebuloss/pipelette/internal/termio"
)

func TestAddresses(t *testing.T) {
	for addr, want := range map[int][2]byte{0: {0x40, 0x40}, 80: {0xC1, 0x50}, 1919: {0x5D, 0x7F}, 5000: {0x13, 0x88}} {
		if got := EncodeAddr(addr); got != want {
			t.Errorf("EncodeAddr(%d) = % x, want % x", addr, got, want)
		}
		if got := DecodeAddr(want[0], want[1]); got != addr {
			t.Errorf("DecodeAddr(% x) = %d", want, got)
		}
	}
}

func TestEBCDIC(t *testing.T) {
	if got := Encode("Az 0$é"); !bytes.Equal(got, []byte{0xC1, 0xA9, 0x40, 0xF0, 0x5B, 0x51}) {
		t.Errorf("Encode: % x", got)
	}
	if got := Decode([]byte{0xC8, 0x85, 0x93, 0x93, 0x96, 0x00}); got != "Hello" {
		t.Errorf("Decode: %q", got)
	}
}

func TestPanelsRender(t *testing.T) {
	for _, sc := range []Screen{{Rows: 24, Cols: 80}, {Rows: 27, Cols: 132, Ext: true, Alt: true}} {
		for _, name := range PanelNames() {
			if _, err := RenderPanel(name, sc, map[string]string{"USER": "a_b+c%"}); err != nil {
				t.Errorf("%s at %dx%d: %v", name, sc.Rows, sc.Cols, err)
			}
		}
	}
}

func TestParseIndFile(t *testing.T) {
	for cmd, want := range map[string]string{
		"IND$FILE GET notes.txt ASCII CRLF":        "get notes.txt true true",
		"ind$file put 'USER.DATA' ascii crlf":      "put USER.DATA true true",
		"IND$FILE PUT fn ft a (ASCII CRLF RECFM V": "put fn.ft.a true true",
		"TSO IND$FILE GET x":                       "get x false false",
	} {
		tr, ok, err := ParseIndFile(cmd)
		dir := "put"
		if tr.Get {
			dir = "get"
		}
		if got := fmt.Sprint(dir, " ", tr.Name, " ", tr.ASCII, " ", tr.CRLF); !ok || err != nil || got != want {
			t.Errorf("%q: %s %v %v, want %s", cmd, got, ok, err, want)
		}
	}
	if _, ok, _ := ParseIndFile("1"); ok {
		t.Error("an option taken for IND$FILE")
	}
}

// channel is a record channel to a scripted display: what the host
// wrote, and the records the display sends.
type channel struct {
	wire termio.Wire
	in   chan []byte
	out  chan []byte
}

func newChannel(w termio.Wire) *channel {
	return &channel{wire: w, in: make(chan []byte, 8), out: make(chan []byte, 8)}
}

func (c *channel) ReadRecord(ctx context.Context) ([]byte, error) {
	select {
	case r := <-c.in:
		return r, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (c *channel) WriteRecord(rec []byte) error {
	c.out <- append([]byte(nil), rec...)
	return nil
}

func (c *channel) Wire() termio.Wire { return c.wire }

func (c *channel) written(t *testing.T) []byte {
	t.Helper()
	select {
	case r := <-c.out:
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("nothing written")
		return nil
	}
}

func block(t *testing.T, typ string) *term.Block {
	t.Helper()
	p, exact := term.Lookup(typ)
	if p == nil || !exact || p.Device().Block == nil {
		t.Fatalf("%s: no block entry", typ)
	}
	return p.Device().Block
}

// A -E type is queried; the query replies set the screen, the facts
// and the colours; the wire's facts and settings are taken.
func TestDeviceQuery(t *testing.T) {
	ch := newChannel(termio.Wire{Type: "IBM-3279-2-E", Facts: map[string]string{"MODE": "wire mode", "LU": "LU1"},
		Settings: map[string]string{"code_page": "297", "ind_file": "dft"}})
	s := session.New(session.Params{})
	// Usable Area 80x24, Color, Implicit Partition 80x24 / 132x27.
	ch.in <- append([]byte{AIDQuery},
		0, 10, 0x81, 0x81, 0, 0, 0, 80, 0, 24,
		0, 4, 0x81, 0x86,
		0, 17, 0x81, 0xA6, 0, 0, 0x0B, 0x01, 0, 0, 80, 0, 24, 0, 132, 0, 27)
	d := New(context.Background(), s, ch, block(t, "IBM-3279-2-E"))
	if q := ch.written(t); !bytes.Equal(q, ReadPartitionQuery()) {
		t.Fatalf("query % x", q)
	}
	if c := d.Caps(); c.Rows != 27 || c.Cols != 132 || !c.Color || c.Family != "3270" {
		t.Errorf("caps %+v", c)
	}
	if s.Size() != (session.Size{Cols: 132, Rows: 27}) {
		t.Errorf("session size %+v", s.Size())
	}
	if d.page.Name != "297" || d.ftMode != "dft" || s.Fact("tn3270.code-page") != "297" {
		t.Errorf("settings: page %s, ind_file %s", d.page.Name, d.ftMode)
	}
	facts := map[string]string{}
	for _, f := range d.Facts() {
		facts[f.Var] = f.Value
	}
	for k, v := range map[string]string{"DEVICE": "IBM-3279-2-E", "MODE": "wire mode", "LU": "LU1", "FUNCS": "none",
		"COLOR": "yes", "SIZE": "27 x 132", "DSIZE": "24 x 80"} {
		if facts[k] != v {
			t.Errorf("fact %s = %q, want %q", k, facts[k], v)
		}
	}
	if s.Fact("tn3270.screen") != "27x132" {
		t.Errorf("screen fact %q", s.Fact("tn3270.screen"))
	}
}

// A panel goes out as Erase/Write Alternate; a key comes back with its
// fields by name.
func TestDeviceShowRead(t *testing.T) {
	ch := newChannel(termio.Wire{Type: "IBM-3278-2"})
	s := session.New(session.Params{})
	d := New(context.Background(), s, ch, block(t, "IBM-3278-2"))
	p, err := form.Parse("t", "attr % text high\nattr + text\nattr _ input\ncursor NAME\n---\n%  TITLE\n+  User _NAME    +\n", nil)
	if err != nil {
		t.Fatal(err)
	}
	sc, err := form.Lay(p, d.Caps(), nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Show(sc); err != nil {
		t.Fatal(err)
	}
	rec := ch.written(t)
	if rec[0] != CmdEraseWriteAlt {
		t.Errorf("command %02X", rec[0])
	}
	if len(d.fields) != 1 {
		t.Fatalf("fields %+v", d.fields)
	}
	a := EncodeAddr(d.fields[0].Addr)
	c := EncodeAddr(d.fields[0].Addr + 3)
	ch.in <- append([]byte{AIDEnter, c[0], c[1], OrdSBA, a[0], a[1]}, Encode("bob")...)
	r, err := d.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if r.Key != form.Enter || r.Fields[d.fields[0].Name] != "bob" || r.Raw != "ENTER" || r.Extra["AIDHEX"] != "7D" {
		t.Errorf("reply %+v", r)
	}
	ch.in <- []byte{AIDPA1}
	if r, _ := d.Read(context.Background()); r.Key != form.PA1 || r.Cursor != form.NoPos {
		t.Errorf("PA1 %+v", r)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := d.Read(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("read after cancel: %v", err)
	}
}

// IND$FILE is the terminal's hook on the command line.
func TestDeviceHooks(t *testing.T) {
	d := New(context.Background(), session.New(session.Params{}), newChannel(termio.Wire{Type: "IBM-3278-2"}), block(t, "IBM-3278-2"))
	var _ form.Hooker = d
	h := d.Hooks()
	if !strings.Contains(h.Vars["INDFILE"], "IND$FILE") {
		t.Errorf("vars %v", h.Vars)
	}
	if _, ok := h.Command(context.Background(), "4"); ok {
		t.Error("an option taken for IND$FILE")
	}
	if msg, ok := h.Command(context.Background(), "IND$FILE GET"); !ok || msg == "" {
		t.Errorf("bad IND$FILE: %q %v", msg, ok)
	}
}
