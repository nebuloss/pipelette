package ibm5250

import (
	"context"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/form"
	"github.com/nebuloss/pipelette/internal/ibm/ebcdic"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/term"
	"github.com/nebuloss/pipelette/internal/termio"
)

// channel is a record channel to a scripted display.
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

func (c *channel) written(t *testing.T) (Header, []byte) {
	t.Helper()
	select {
	case r := <-c.out:
		h, d, err := Unwrap(r)
		if err != nil {
			t.Fatal(err)
		}
		return h, d
	case <-time.After(5 * time.Second):
		t.Fatal("nothing written")
		return Header{}, nil
	}
}

// queryReply is a 5250 query reply naming device and model.
func queryReply(device, model string) []byte {
	d := []byte{0, 0, AIDQuery, 0, 0x3A, 0xD9, 0x70, 0x80}
	d = append(d, make([]byte, 2+3+16+1)...)
	d = append(d, ebcdic.Encode(device)...)
	d = append(d, ebcdic.Encode(model)...)
	return Record(OpNoOp, 0, append(d, make([]byte, 20)...))
}

func display(t *testing.T, typ string, w termio.Wire) (*Terminal, *channel, *session.Session) {
	t.Helper()
	p, exact := term.Lookup(typ)
	if p == nil || !exact {
		t.Fatalf("%s: no entry", typ)
	}
	w.Type = typ
	ch := newChannel(w)
	ch.in <- queryReply("3477", "FC ")
	s := session.New(session.Params{})
	d := New(context.Background(), s, ch, p.Device().Block)
	if h, q := ch.written(t); h.Op != OpPutGet || string(q) != string(Query()) {
		t.Fatalf("query %+v % x", h, q)
	}
	return d, ch, s
}

// The screen is the type's alternate size, the query names the device,
// the code page is the wire's setting.
func TestDeviceOpen(t *testing.T) {
	d, _, s := display(t, "IBM-3477-FC", termio.Wire{Settings: map[string]string{"code_page": "297"}, Facts: map[string]string{"W": "wire"}})
	if c := d.Caps(); c.Rows != 27 || c.Cols != 132 || c.Family != "5250" || c.Label(form.PF(3)) != "F3" {
		t.Errorf("caps %+v", c)
	}
	if s.Fact("tn5250.query-device") != "3477-FC" || s.Fact("tn5250.code-page") != "297" || s.Fact("tn5250.screen") != "27x132" {
		t.Errorf("facts %v", s.Facts())
	}
	facts := map[string]string{}
	for _, f := range d.Facts() {
		facts[f.Var] = f.Value
	}
	if facts["TTYPE"] != "IBM-3477-FC" || facts["QUERY"] != "3477-FC" || facts["W"] != "wire" || facts["DEVNAME"] != "none" {
		t.Errorf("facts %v", facts)
	}
}

// Keys: an AID with the fields by name; Attention in the header flags.
func TestDeviceRead(t *testing.T) {
	d, ch, _ := display(t, "IBM-5555-C01", termio.Wire{})
	p, err := form.Parse("t", "attr % text high\nattr + text\nattr _ input\n---\n%  TITLE\n+  User _NAME    +\n", nil)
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
	if h, _ := ch.written(t); h.Op != OpPutGet {
		t.Errorf("op %02X", h.Op)
	}
	f := d.fields[0]
	in := append([]byte{byte(f.Row + 1), byte(f.Col + 4), AIDEnter, OrdSBA, byte(f.Row + 1), byte(f.Col + 1)}, ebcdic.Encode("bob")...)
	ch.in <- Record(OpPutGet, 0, in)
	r, err := d.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if r.Key != form.Enter || r.Fields[f.Name] != "bob" || r.Cursor != (form.Pos{Row: f.Row, Col: f.Col + 3}) {
		t.Errorf("reply %+v", r)
	}
	ch.in <- Record(OpNoOp, FlagATN, nil)
	if r, _ := d.Read(context.Background()); r.Key != form.Attn || r.Extra["FLAGS"] != "40" {
		t.Errorf("attention %+v", r)
	}
}

func TestIBMEnv(t *testing.T) {
	got := IBMEnv(map[string]string{"USER": "x", "KBDTYPE": "USB", "IBMRSEED": "s", "DEVNAME": "D1"})
	if len(got) != 3 || got[0] != "DEVNAME=D1" || got[2] != "KBDTYPE=USB" {
		t.Errorf("%v", got)
	}
}
