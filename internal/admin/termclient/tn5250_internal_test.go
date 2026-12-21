package termclient

import (
	"bytes"
	"strings"
	"testing"

	"github.com/nebuloss/pipelette/internal/form"
	"github.com/nebuloss/pipelette/internal/form/fieldedit"
	tn5250 "github.com/nebuloss/pipelette/internal/form/ibm5250"
	"github.com/nebuloss/pipelette/internal/ibm/ebcdic"
	wire5250 "github.com/nebuloss/pipelette/internal/proto/telnet/tn5250"
)

// fake5250 is a 5250 display without a connection: the records it
// sends are kept.
type fake5250 struct {
	h    *host5250
	sent [][]byte
	bell int
}

func newFake5250(t *testing.T, tt string) *fake5250 {
	t.Helper()
	f := &fake5250{}
	s := newBlockScreen(24, 80, tt)
	f.h = newHost5250(s, ebcdic.MustLookup(""), tt, func(r []byte) error {
		f.sent = append(f.sent, r)
		return nil
	})
	f.h.bell = func() { f.bell++ }
	return f
}

// write gives the display a record of opcode op, data d.
func (f *fake5250) write(t *testing.T, op byte, d []byte) {
	t.Helper()
	f.h.s.commit()
	if err := f.h.record(tn5250.Record(op, 0, d)); err != nil {
		t.Fatal(err)
	}
}

// row is a row's text: nulls and attributes as blanks.
func (f *fake5250) row(r int) string {
	s := f.h.s
	var sb strings.Builder
	for c := 0; c < s.cols; c++ {
		x := s.cells[r*s.cols+c]
		if x.r == 0 || x.fa {
			sb.WriteByte(' ')
		} else {
			sb.WriteRune(x.r)
		}
	}
	return sb.String()
}

// last is the last record sent, unwrapped by the server's code.
func (f *fake5250) last(t *testing.T) (tn5250.Header, []byte) {
	t.Helper()
	if len(f.sent) == 0 {
		t.Fatal("nothing sent")
	}
	h, d, err := tn5250.Unwrap(f.sent[len(f.sent)-1])
	if err != nil {
		t.Fatal(err)
	}
	return h, d
}

func ebc5250(s string) []byte { return ebcdic.Encode(s) }

func join5250(parts ...[]byte) []byte { return bytes.Join(parts, nil) }

// A display as the server writes it (tn5250.Stream): text, attributes,
// input fields with their field format words, the cursor, Read MDT.
func TestDecode5250Fields(t *testing.T) {
	f := newFake5250(t, "IBM-3179-2")
	st := (&tn5250.Stream{}).Clear(false).Write(0x00, 0x00, 24).
		At(0, 0).Attr(tn5250.AttrWhite).Text("TITLE").
		At(2, 1).Text("Name").At(2, 9).Field(tn5250.FFWInput, tn5250.AttrGreen|tn5250.AttrUnderline, 10).
		At(3, 1).Text("Pass").At(3, 9).Field(tn5250.FFWInput, tn5250.AttrHidden, 8).
		At(4, 1).Text("Num").At(4, 9).Field(tn5250.FFWInput|tn5250.FFWNumeric, tn5250.AttrGreen, 4).
		At(5, 1).Text("Pre").At(5, 9).Field(tn5250.FFWInput|tn5250.FFWMDT, tn5250.AttrGreen, 5).Text("hello").
		At(6, 1).Text("Skip").At(6, 9).Field(tn5250.FFWInput|tn5250.FFWBypass, tn5250.AttrRed, 3).Text("abc").
		At(7, 0).Attr(tn5250.AttrBlue|tn5250.AttrReverse).Text("blue").Attr(tn5250.AttrGreen).
		Cursor(3, 10).ReadMDT()
	f.write(t, tn5250.OpPutGet, st.Bytes())
	s := f.h.s
	if s.locked {
		t.Error("keyboard locked after Read MDT Fields")
	}
	if got := f.row(0); !strings.HasPrefix(got, " TITLE") {
		t.Errorf("row 0 %q", got)
	}
	if got := f.row(5); !strings.HasPrefix(got, " Pre      hello") {
		t.Errorf("row 5 %q", got)
	}
	if s.form == nil || len(s.form.Fields()) != 4 {
		t.Fatalf("form %+v", s.form)
	}
	ff := s.form.Fields()
	if ff[0].Row != 2 || ff[0].Col != 10 || ff[0].Len != 10 {
		t.Errorf("first field %+v", *ff[0])
	}
	if !ff[1].Hidden || !ff[2].Numeric || !ff[3].MDT || ff[3].Value() != "hello" {
		t.Errorf("fields %+v %+v %+v", *ff[1], *ff[2], *ff[3])
	}
	// The cursor in the password field (IC 4,11).
	if r, c, _ := s.form.Cursor(); r != 3 || c != 10 {
		t.Errorf("cursor %d,%d", r, c)
	}
	byStart := func(a int) *bfield {
		for i := range s.fields {
			if s.fields[i].start == a {
				return &s.fields[i]
			}
		}
		return nil
	}
	if x := byStart(2*80 + 10); x == nil || x.color != colGreen || x.hl != hlUnderline || x.prot {
		t.Errorf("name field %+v", x)
	}
	if x := byStart(6*80 + 10); x == nil || !x.prot || x.color != colRed {
		t.Errorf("bypass field %+v", x)
	}
	if x := byStart(7*80 + 1); x == nil || x.color != colBlue || x.hl != hlReverse || x.len != 4 {
		t.Errorf("blue run %+v", x)
	}
	if x := byStart(1); x == nil || x.color != colWhite || !x.bright {
		t.Errorf("title %+v", x)
	}

	// Typing in the first field, then Enter: cursor, AID, SBA + data
	// for the field typed in and the one the host tagged.
	s.form.Do(fieldedit.Home)
	for _, r := range "Bob" {
		if !s.form.Type(r) {
			t.Fatal("typing refused")
		}
	}
	s.commit()
	rec := f.h.aid(form.Enter)
	h, d, err := tn5250.Unwrap(rec)
	if err != nil || h.Op != tn5250.OpPutGet {
		t.Fatalf("% x %v", rec, err)
	}
	in, err := tn5250.ParseInput(d)
	if err != nil {
		t.Fatal(err)
	}
	if in.AID != tn5250.AIDEnter || in.Row != 2 || in.Col != 13 {
		t.Errorf("input %+v", in)
	}
	want := []tn5250.FieldData{{Row: 2, Col: 10, Text: "Bob"}, {Row: 5, Col: 10, Text: "hello"}}
	if len(in.Fields) != 2 || in.Fields[0] != want[0] || in.Fields[1] != want[1] {
		t.Errorf("fields %+v", in.Fields)
	}
	// Clear and Help send no data; F3 does.
	if _, d, _ := tn5250.Unwrap(f.h.aid(form.Clear)); len(d) != 3 || d[2] != 0xBD {
		t.Errorf("Clear % x", d)
	}
	if _, d, _ := tn5250.Unwrap(f.h.aid(form.PF(3))); d[2] != tn5250.AIDF3 || len(d) <= 3 {
		t.Errorf("F3 % x", d)
	}
	if _, d, _ := tn5250.Unwrap(f.h.aid(form.PF(24))); d[2] != 0xBC {
		t.Errorf("F24 % x", d)
	}
	if f.h.aid(form.PA1) != nil {
		t.Error("PA1 on a 5250")
	}
	// Attention and System Request: No-op with the header flag.
	for k, flag := range map[form.Key]byte{form.Attn: tn5250.FlagATN, form.SysReq: tn5250.FlagSRQ} {
		h, d, err := tn5250.Unwrap(f.h.aid(k))
		if err != nil || h.Op != tn5250.OpNoOp || h.Flags != flag || len(d) != 0 {
			t.Errorf("%s: %+v % x %v", k, h, d, err)
		}
	}
}

// The MDT the operator set survives a write that keeps the fields; CC1
// 40 resets it and locks the keyboard, CC2 08 unlocks it, 04 rings.
func TestDecode5250ControlCharacters(t *testing.T) {
	f := newFake5250(t, "IBM-5555-C01")
	st := (&tn5250.Stream{}).Clear(false).Write(0, 0, 24).At(0, 0).Field(tn5250.FFWInput, tn5250.AttrGreen, 5).ReadMDT()
	f.write(t, tn5250.OpPutGet, st.Bytes())
	f.h.s.form.Type('x')
	// An error message written without touching the fields.
	f.write(t, tn5250.OpOutput, join5250([]byte{0x04, 0x11, 0x00, 0x00, 0x11, 10, 1}, ebc5250("Oops")))
	if m := f.h.s.modified(); len(m) != 1 || m[0].text != "x" {
		t.Errorf("modified %+v", m)
	}
	if f.h.s.locked {
		t.Error("locked by CC1 00")
	}
	f.write(t, tn5250.OpOutput, []byte{0x04, 0x11, 0x40, 0x04})
	if !f.h.s.locked || len(f.h.s.modified()) != 0 || f.bell != 1 {
		t.Errorf("CC1 40 CC2 04: locked %v modified %+v bell %d", f.h.s.locked, f.h.s.modified(), f.bell)
	}
	if f.h.s.form.Fields()[0].Value() != "x" {
		t.Error("CC1 40 nulled the field")
	}
	f.write(t, tn5250.OpOutput, []byte{0x04, 0x11, 0xE0, 0x08})
	if f.h.s.locked || f.h.s.form.Fields()[0].Value() != "" {
		t.Errorf("CC1 E0 CC2 08: locked %v value %q", f.h.s.locked, f.h.s.form.Fields()[0].Value())
	}
	// Message waiting on and off.
	f.write(t, tn5250.OpMsgOn, nil)
	if !strings.Contains(f.h.s.name, "MW") {
		t.Errorf("name %q", f.h.s.name)
	}
	f.write(t, tn5250.OpOutput, []byte{0x04, 0x11, 0x00, 0x02})
	if strings.Contains(f.h.s.name, "MW") {
		t.Errorf("name %q", f.h.s.name)
	}
}

// RA, EA, TD and MC, written by hand.
func TestDecode5250Orders(t *testing.T) {
	f := newFake5250(t, "IBM-3179-2")
	d := join5250([]byte{0x04, 0x40, 0x04, 0x11, 0x00, 0x00},
		[]byte{0x11, 1, 1, 0x02, 1, 10}, ebc5250("-"), // RA to 1,10: ten dashes
		[]byte{0x11, 1, 3, 0x03, 1, 4, 0x02, 0xFF},                                     // EA 1,3..1,4, one attribute type
		[]byte{0x11, 2, 1, 0x10, 0x00, 0x03}, ebc5250("A"), []byte{0x11}, ebc5250("B"), // TD: an SBA byte is data
		[]byte{0x14, 3, 5}, // MC
	)
	f.write(t, tn5250.OpOutput, d)
	if got := strings.TrimRight(f.row(0), " "); got != "--  ------" {
		t.Errorf("row 0 %q", got)
	}
	if got := f.row(1)[:3]; got != "A B" {
		t.Errorf("row 1 %q", got)
	}
	if f.h.s.cursor != 2*80+4 {
		t.Errorf("cursor %d", f.h.s.cursor)
	}
	// Bad records are errors, not panics.
	for _, bad := range [][]byte{{0x04}, {0x04, 0x11, 0x00}, {0x04, 0x11, 0, 0, 0x11, 30, 1}, {0x04, 0x11, 0, 0, 0x1D, 0x40}, {0x04, 0x99}, {0x41}} {
		if err := f.h.record(tn5250.Record(tn5250.OpOutput, 0, bad)); err == nil {
			t.Errorf("% x accepted", bad)
		}
	}
	if err := f.h.record([]byte{0, 3, 1}); err == nil {
		t.Error("short record accepted")
	}
}

// Clear Unit Alternate is 27x132 on a 3477-FC, refused on a 3179-2.
func TestDecode5250Alternate(t *testing.T) {
	f := newFake5250(t, "IBM-3477-FC")
	f.write(t, tn5250.OpPutGet, (&tn5250.Stream{}).Clear(true).Write(0, 0, 27).At(26, 131).Text("Z").Bytes())
	if f.h.s.rows != 27 || f.h.s.cols != 132 || f.row(26)[131] != 'Z' {
		t.Errorf("%dx%d %q", f.h.s.rows, f.h.s.cols, f.row(26))
	}
	f.write(t, tn5250.OpOutput, []byte{0x04, 0x40})
	if f.h.s.rows != 24 || f.h.s.cols != 80 {
		t.Errorf("Clear Unit: %dx%d", f.h.s.rows, f.h.s.cols)
	}
	n := newFake5250(t, "IBM-3179-2")
	if err := n.h.record(tn5250.Record(tn5250.OpOutput, 0, []byte{0x04, 0x20, 0x00})); err == nil || n.h.s.cols != 80 {
		t.Errorf("narrow: %v, %d columns", err, n.h.s.cols)
	}
}

// The query reply is one the server reads: device type and model.
func TestDecode5250Query(t *testing.T) {
	for tt, want := range map[string][2]string{"IBM-3477-FC": {"3477", "FC "}, "IBM-5555-C01": {"5555", "C01"}, "IBM-3179-2": {"3179", "2  "}} {
		f := newFake5250(t, tt)
		f.write(t, tn5250.OpPutGet, tn5250.Query())
		_, d := f.last(t)
		in, err := tn5250.ParseInput(d)
		if err != nil || in.AID != tn5250.AIDQuery || in.Device != want[0] || in.Model != want[1] {
			t.Errorf("%s: %+v %v", tt, in, err)
		}
		if len(d) != 3+0x3A {
			t.Errorf("%s: reply of %d bytes", tt, len(d))
		}
	}
}

// Read Input Fields: every field, its full length, no SBA; Read
// Immediate the same at once; Write Error Code on the information line.
func TestDecode5250Reads(t *testing.T) {
	f := newFake5250(t, "IBM-3179-2")
	d := join5250((&tn5250.Stream{}).Clear(false).Write(0, 0, 24).
		At(0, 0).Field(tn5250.FFWInput, tn5250.AttrGreen, 3).Text("ab").
		At(1, 0).Field(tn5250.FFWInput|0x0020, tn5250.AttrGreen, 4).Bytes(), // monocase
		[]byte{0x04, 0x42, 0x00, 0x00})
	f.write(t, tn5250.OpPutGet, d)
	_, data, _ := tn5250.Unwrap(f.h.aid(form.Enter))
	if !bytes.Equal(data, []byte{1, 2, 0xF1}) {
		t.Errorf("nothing modified: % x", data)
	}
	f.write(t, tn5250.OpPutGet, []byte{0x04, 0x42, 0x00, 0x00})
	f.h.s.form.Do(fieldedit.Tab)
	f.h.s.form.Type('z')
	f.h.s.commit()
	_, data, _ = tn5250.Unwrap(f.h.aid(form.Enter))
	if want := join5250([]byte{2, 3, 0xF1}, ebc5250("ab"), []byte{0}, ebc5250("Z"), []byte{0, 0, 0}); !bytes.Equal(data, want) {
		t.Errorf("Read Input Fields % x, want % x", data, want)
	}
	f.write(t, tn5250.OpReadImmed, nil)
	if _, data := f.last(t); !bytes.Equal(data[2:], join5250([]byte{0}, ebc5250("ab"), []byte{0}, ebc5250("Z"), []byte{0, 0, 0})) {
		t.Errorf("Read Immediate % x", data)
	}
	f.write(t, tn5250.OpOutput, join5250([]byte{0x04, 0x21, 0x22}, ebc5250("CPF1120  Wrong password")))
	if f.h.s.msg != "CPF1120 Wrong password" {
		t.Errorf("msg %q", f.h.s.msg)
	}
	f.write(t, tn5250.OpReadScr, nil)
	if _, data := f.last(t); len(data) != 24*80 || data[0] != 0x20 || data[1] != ebc5250("a")[0] {
		t.Errorf("Read Screen % x", data[:4])
	}
}

// Save Screen, then Restore Screen with what was saved: the same screen
// and fields.
func TestDecode5250SaveRestore(t *testing.T) {
	f := newFake5250(t, "IBM-3179-2")
	st := (&tn5250.Stream{}).Clear(false).Write(0, 0, 24).At(0, 0).Attr(tn5250.AttrPink).Text("Saved").
		At(3, 4).Field(tn5250.FFWInput|tn5250.FFWNumeric, tn5250.AttrYellow, 6).Text("12").Cursor(3, 5).ReadMDT()
	f.write(t, tn5250.OpPutGet, st.Bytes())
	before := f.row(0) + f.row(3)
	f.write(t, tn5250.OpSave, nil)
	h, saved := f.last(t)
	if h.Op != tn5250.OpSave {
		t.Errorf("save answered with opcode %02X", h.Op)
	}
	f.write(t, tn5250.OpPutGet, (&tn5250.Stream{}).Clear(false).Write(0, 0, 24).Text("other").Bytes())
	f.write(t, tn5250.OpRestore, saved)
	if got := f.row(0) + f.row(3); got != before {
		t.Errorf("restored %q, want %q", got, before)
	}
	s := f.h.s
	if s.locked || s.form == nil || len(s.form.Fields()) != 1 || !s.form.Fields()[0].Numeric || s.form.Fields()[0].Value() != "12" {
		t.Errorf("restored: locked %v form %+v", s.locked, s.form)
	}
}

// NEW-ENVIRON: USER when signed in, the keyboard, code page and
// character set of the code page; no automatic sign-on.
func TestEnviron5250(t *testing.T) {
	f := newFake5250(t, "IBM-3179-2")
	f.h.user = "test"
	got := encodeEnviron(f.h.environ())
	want := join5250([]byte{0, 0}, []byte("USER"), []byte{1}, []byte("TEST"),
		[]byte{3}, []byte("KBDTYPE"), []byte{1}, []byte("USB"),
		[]byte{3}, []byte("CODEPAGE"), []byte{1}, []byte("37"),
		[]byte{3}, []byte("CHARSET"), []byte{1}, []byte("697"))
	if !bytes.Equal(got, want) {
		t.Errorf("IS %q, want %q", got, want)
	}
	f.h.page = ebcdic.MustLookup("1141")
	f.h.user = ""
	if got := string(encodeEnviron(f.h.environ())); strings.Contains(got, "USER\x01") || !strings.Contains(got, "AGB") || !strings.Contains(got, "1141") || !strings.Contains(got, "695") {
		t.Errorf("1141: %q", got)
	}
}

// Cancel Invite is answered and locks the keyboard; a Startup Response
// Record with a failure code shows it.
func TestDecode5250CancelStartup(t *testing.T) {
	f := newFake5250(t, "IBM-3179-2")
	f.write(t, tn5250.OpPutGet, []byte{0x04, 0x52, 0x00, 0x00})
	f.write(t, tn5250.OpCancel, nil)
	if h, d := f.last(t); h.Op != tn5250.OpCancel || len(d) != 0 || !f.h.s.locked {
		t.Errorf("cancel: %+v % x locked %v", h, d, f.h.s.locked)
	}
	if err := f.h.record(wire5250.StartupResponse("8902", "PIPELETT", "QPADEV0001")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.h.s.msg, "8902") {
		t.Errorf("msg %q", f.h.s.msg)
	}
	f.h.s.msg = ""
	if err := f.h.record(wire5250.StartupResponse("I902", "PIPELETT", "QPADEV0001")); err != nil || f.h.s.msg != "" {
		t.Errorf("I902: %v %q", err, f.h.s.msg)
	}
}
