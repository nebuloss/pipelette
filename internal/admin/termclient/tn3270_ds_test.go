package termclient

import (
	"bytes"
	"strings"
	"testing"

	"github.com/nebuloss/pipelette/internal/form"
	"github.com/nebuloss/pipelette/internal/ibm/ebcdic"
	"github.com/nebuloss/pipelette/internal/proto/telnet/tn3270"
)

// The 3270 data stream decoder, from hand-written records (GA23-0059).

var cp037 = ebcdic.MustLookup("037")

// ds3270 is a display without a connection: what it sends is kept.
type ds3270 struct {
	*host3270
	sent  [][]byte
	bells int
}

func newDS(t *testing.T, termType string, z Size) *ds3270 {
	t.Helper()
	d := &ds3270{}
	d.host3270 = new3270(Term{Size: z, Output: func(b []byte) error {
		d.bells += bytes.Count(b, []byte("\a"))
		return nil
	}}, termType, cp037)
	d.sendRec = func(b []byte) error { d.sent = append(d.sent, append([]byte(nil), b...)); return nil }
	return d
}

func (d *ds3270) apply(t *testing.T, rec ...[]byte) {
	t.Helper()
	for _, r := range rec {
		d.s.commit()
		if err := d.record(r); err != nil {
			t.Fatalf("record % x: %v", r, err)
		}
	}
}

// rowText is a row as the host wrote it: nulls and attributes as blanks.
func (d *ds3270) rowText(r int) string {
	var b strings.Builder
	for c := 0; c < d.s.cols; c++ {
		x := d.s.cells[r*d.s.cols+c]
		if x.r == 0 || x.fa {
			b.WriteByte(' ')
		} else {
			b.WriteRune(x.r)
		}
	}
	return strings.TrimRight(b.String(), " ")
}

// rec builds a record from bytes and strings (text in code page 037).
func rec(parts ...any) []byte {
	var out []byte
	for _, p := range parts {
		switch v := p.(type) {
		case int:
			out = append(out, byte(v))
		case byte:
			out = append(out, v)
		case []byte:
			out = append(out, v...)
		case string:
			out = append(out, cp037.Encode(v)...)
		}
	}
	return out
}

func sba(a int) []byte { return append([]byte{ordSBA}, encodeAddr3270(a, 1920)...) }

func TestAddresses3270(t *testing.T) {
	// 12-bit: two graphics; 14-bit: top bits 00.
	cases := []struct {
		b0, b1 byte
		want   int
	}{{0x40, 0x40, 0}, {0xC1, 0x50, 80}, {0x5D, 0x7F, 1919}, {0x07, 0x80, 1920}, {0x0D, 0xEB, 3563}}
	for _, c := range cases {
		if got := decodeAddr3270(c.b0, c.b1); got != c.want {
			t.Errorf("% x: %d, want %d", []byte{c.b0, c.b1}, got, c.want)
		}
	}
	for a := 0; a < 4096; a++ {
		e := encodeAddr3270(a, 3564)
		if got := decodeAddr3270(e[0], e[1]); got != a {
			t.Fatalf("%d: % x gives %d", a, e, got)
		}
		if e[0]&0xC0 == 0 {
			t.Fatalf("%d: 12-bit address % x has its top bits off", a, e)
		}
	}
	if e := encodeAddr3270(5000, 8000); decodeAddr3270(e[0], e[1]) != 5000 || e[0]&0xC0 != 0 {
		t.Errorf("14-bit % x", e)
	}
}

// Erase/Write: SF, SFE with colour and highlighting, SBA, IC, the WCC.
func TestWriteOrders(t *testing.T) {
	d := newDS(t, "IBM-3279-2", Size{Cols: 80, Rows: 25})
	d.apply(t, rec(0xF5, 0xC3,
		sba(0), ordSF, code6[faProtect|0x08], "TITLE",
		sba(80), ordSF, code6[faProtect], "Name",
		ordSFE, 2, xaField, code6[0], xaColor, 0xF2, ordIC, "abc",
		sba(80+30), ordSF, code6[faProtect],
		sba(160), ordSFE, 3, xaField, code6[faNumeric], xaHighlight, 0xF4, xaColor, 0xF5,
		sba(170), ordSF, code6[faProtect|faMDT]))
	s := d.s
	if d.rowText(0) != " TITLE" || d.rowText(1) != " Name abc" {
		t.Errorf("rows %q %q", d.rowText(0), d.rowText(1))
	}
	if s.locked {
		t.Error("keyboard restore ignored")
	}
	if s.cursor != 86 {
		t.Errorf("cursor %d", s.cursor)
	}
	if len(s.fields) != 6 {
		t.Fatalf("fields %+v", s.fields)
	}
	f := s.fields[0]
	if f.attr != 0 || f.start != 1 || f.len != 79 || !f.prot || !f.bright {
		t.Errorf("title field %+v", f)
	}
	name := s.fieldAt(86)
	if name == nil || name.prot || name.color != colRed || name.start != 86 || name.len != 24 {
		t.Errorf("name field %+v", name)
	}
	num := s.fieldAt(161)
	if num == nil || !num.numeric || num.hl != hlUnderline || num.color != colTurquoise || num.len != 9 {
		t.Errorf("numeric field %+v", num)
	}
	// The last field wraps to the first attribute.
	last := s.fields[5]
	if last.attr != 170 || last.len != 1920-171 || !last.mdt {
		t.Errorf("last field %+v", last)
	}
	// Editing: the cursor in the name field, which holds "abc".
	if s.form == nil || s.form.Current() == nil || s.form.Current().Value() != "abc" {
		t.Fatalf("form %+v", s.form)
	}
}

// SA, RA (with GE), PT after characters, EUA, MF, and a Write that
// keeps the screen.
func TestWriteMoreOrders(t *testing.T) {
	d := newDS(t, "IBM-3279-2", Size{Cols: 80, Rows: 25})
	d.apply(t, rec(0xF5, 0xC2,
		sba(0), ordSF, code6[faProtect], ordSA, xaColor, 0xF6, "Y", ordSA, xaAll, 0, "n",
		ordRA, encodeAddr3270(20, 1920), "-",
		sba(80), ordSF, code6[0], "keep old",
		sba(100), ordSF, code6[faProtect],
		sba(160), ordSF, code6[0], "erase me",
		sba(200), ordSF, code6[faProtect], "protected",
		sba(240), ordRA, encodeAddr3270(245, 1920), ordGE, "A",
		// PT after characters: nulls to the field's end, then the next
		// unprotected field's first position.
		sba(81), "ke", ordPT, "x"))
	s := d.s
	if c := s.cells[1]; c.r != 'Y' || c.color != colYellow {
		t.Errorf("SA cell %+v", c)
	}
	if c := s.cells[2]; c.r != 'n' || c.color != 0 {
		t.Errorf("SA reset cell %+v", c)
	}
	if got, want := d.rowText(0), " Yn"+strings.Repeat("-", 17); got != want {
		t.Errorf("RA row %q", got)
	}
	if got := d.rowText(3); got != "AAAAA" {
		t.Errorf("RA with GE %q", got)
	}
	if got := d.rowText(1); got != " ke" {
		t.Errorf("PT row %q", got)
	}
	if got := d.rowText(2); got != " xrase me"+strings.Repeat(" ", 32)+"protected" {
		t.Errorf("PT target row %q", got)
	}
	// EUA from 160 to 240: unprotected positions only.
	d.apply(t, rec(0xF1, 0xC2, sba(160), ordEUA, encodeAddr3270(240, 1920)))
	if got := d.rowText(2); got != strings.Repeat(" ", 41)+"protected" {
		t.Errorf("EUA row %q", got)
	}
	if !s.cells[160].fa {
		t.Error("EUA erased an attribute")
	}
	// MF: the field at 160 made protected and red.
	d.apply(t, rec(0xF1, 0xC2, sba(160), ordMF, 2, xaField, code6[faProtect], xaColor, 0xF2))
	if f := s.fieldAt(161); f == nil || !f.prot || f.color != colRed {
		t.Errorf("MF field %+v", f)
	}
	if s.locked {
		t.Error("locked")
	}
	// Alarm.
	d.apply(t, rec(0xF1, 0xC4|wccRestore))
	if d.bells != 1 {
		t.Errorf("%d bells", d.bells)
	}
}

// PT from a protected position reaches the next unprotected field.
func TestProgramTab(t *testing.T) {
	d := newDS(t, "IBM-3278-2", Size{Cols: 80, Rows: 25})
	d.apply(t, rec(0xF5, 0xC2, sba(10), ordSF, code6[faProtect], sba(20), ordSF, code6[0],
		sba(30), ordSF, code6[faProtect], sba(0), ordPT, "x"))
	if d.s.cells[21].r != 'x' {
		t.Errorf("PT went elsewhere: %q", d.rowText(0))
	}
}

// Read Modified after typing: AID, cursor, SBA and data of the fields
// with MDT on (the preset one too); PA keys and CLEAR send the AID
// alone, CLEAR blanking the screen.
func TestReadModified(t *testing.T) {
	d := newDS(t, "IBM-3278-2", Size{Cols: 80, Rows: 25})
	d.apply(t, rec(0xF5, 0xC3,
		sba(0), ordSF, code6[faProtect], "User",
		sba(9), ordSF, code6[0], ordIC,
		sba(20), ordSF, code6[faProtect],
		sba(29), ordSF, code6[faMDT], "pre",
		sba(40), ordSF, code6[faProtect],
		sba(49), ordSF, code6[0], "untouched",
		sba(70), ordSF, code6[faProtect]))
	for _, r := range "bob" {
		if !d.s.form.Type(r) {
			t.Fatalf("typing %q refused", r)
		}
	}
	d.s.commit()
	got := d.aid(form.Enter)
	want := rec(0x7D, encodeAddr3270(13, 1920), sba(10), "bob", sba(30), "pre")
	if !bytes.Equal(got, want) {
		t.Errorf("ENTER\n got % x\nwant % x", got, want)
	}
	// The server's parser reads it.
	in, err := tn3270.ParseInput(got)
	if err != nil || len(in.Fields) != 2 || in.Fields[0].Text != "bob" || in.Cursor != 13 {
		t.Errorf("parsed %+v %v", in, err)
	}
	// The host's Read Modified: the same, the last AID.
	d.apply(t, rec(0xF6))
	if len(d.sent) != 1 || !bytes.Equal(d.sent[0], want) {
		t.Errorf("Read Modified % x", d.sent)
	}
	if got := d.aid(form.PA1); !bytes.Equal(got, []byte{0x6C}) {
		t.Errorf("PA1 % x", got)
	}
	// Read Modified All after a PA key sends the fields anyway.
	d.apply(t, rec(0x6E))
	if got := d.sent[1]; got[0] != 0x6C || len(got) < 3 {
		t.Errorf("Read Modified All % x", got)
	}
	if got := d.aid(form.PF(24)); got[0] != 0x4C {
		t.Errorf("PF24 % x", got)
	}
	if d.aid(form.Help) != nil || d.aid(form.Attn) != nil {
		t.Error("an AID for a key the 3270 lacks")
	}
	if got := d.aid(form.Clear); !bytes.Equal(got, []byte{0x6D}) {
		t.Errorf("CLEAR % x", got)
	}
	if d.rowText(0) != "" || len(d.s.fields) != 1 || d.s.fields[0].attr != -1 {
		t.Errorf("CLEAR left %q %+v", d.rowText(0), d.s.fields)
	}
	// The WCC's reset MDT, then a Write keeping the screen: what the
	// operator typed is still modified.
	d.apply(t, rec(0xF5, 0xC3, sba(0), ordSF, code6[0], ordIC, sba(10), ordSF, code6[faMDT|faProtect]))
	d.s.form.Type('z')
	d.s.commit()
	d.apply(t, rec(0xF1, 0xC2))
	if got := d.aid(form.Enter); !bytes.Equal(got, rec(0x7D, encodeAddr3270(2, 1920), sba(1), "z", sba(11))) {
		t.Errorf("after a Write % x", got)
	}
	d.apply(t, rec(0xF1, 0xC3))
	if got := d.aid(form.Enter); !bytes.Equal(got, rec(0x7D, encodeAddr3270(2, 1920))) {
		t.Errorf("after reset MDT % x", got)
	}
}

// Read Buffer: every position, attributes as SF.
func TestReadBuffer(t *testing.T) {
	d := newDS(t, "IBM-3278-2", Size{Cols: 80, Rows: 25})
	d.apply(t, rec(0xF5, 0xC2, sba(0), ordSF, code6[faProtect], "AB", ordIC), rec(0xF2))
	got := d.sent[0]
	want := rec(0x60, encodeAddr3270(3, 1920), ordSF, code6[faProtect], "AB")
	if !bytes.HasPrefix(got, want) || len(got) != 3+1920+1 {
		t.Errorf("Read Buffer % x (%d bytes)", got[:min(len(got), 16)], len(got))
	}
}

// Erase All Unprotected.
func TestEraseAllUnprotected(t *testing.T) {
	d := newDS(t, "IBM-3278-2", Size{Cols: 80, Rows: 25})
	d.apply(t, rec(0xF5, 0xC0, sba(0), ordSF, code6[faProtect], "Keep", sba(10), ordSF, code6[faMDT], "gone"))
	if !d.s.locked {
		t.Fatal("unlocked without the WCC's restore")
	}
	d.apply(t, rec(0x6F))
	if got := d.rowText(0); got != " Keep" || d.s.locked || d.s.cursor != 11 {
		t.Errorf("EAU %q locked %v cursor %d", got, d.s.locked, d.s.cursor)
	}
	if d.s.fieldAt(11).mdt {
		t.Error("EAU kept the MDT")
	}
}

// Read Partition Query: the replies the server reads, the sizes of the
// model; Erase/Write Alternate takes the alternate size.
func TestQueryReplies(t *testing.T) {
	for _, c := range []struct {
		tt             string
		z              Size
		rows, cols     int
		color          bool
		alt            [2]int
		wantReplyCodes string
	}{
		{"IBM-3279-2-E", Size{Cols: 80, Rows: 25}, 24, 80, true, [2]int{24, 80}, "Summary, Usable Area, Color, Highlighting, Reply Modes, Implicit Partition"},
		{"IBM-3278-5-E", Size{Cols: 80, Rows: 25}, 24, 80, false, [2]int{27, 132}, "Summary, Usable Area, Highlighting, Reply Modes, Implicit Partition"},
		{"IBM-3278-4", Size{Cols: 80, Rows: 25}, 24, 80, false, [2]int{43, 80}, ""},
		{"IBM-DYNAMIC", Size{Cols: 132, Rows: 30}, 24, 80, true, [2]int{27, 132}, ""},
		{"IBM-DYNAMIC", Size{Cols: 100, Rows: 50}, 24, 80, true, [2]int{43, 80}, ""},
		{"IBM-DYNAMIC", Size{Cols: 80, Rows: 24}, 24, 80, true, [2]int{24, 80}, ""},
	} {
		d := newDS(t, c.tt, c.z)
		d.apply(t, tn3270.ReadPartitionQuery())
		in, err := tn3270.ParseInput(d.sent[0])
		if err != nil || in.AID != 0x88 {
			t.Fatalf("%s: % x %v", c.tt, d.sent[0], err)
		}
		caps := tn3270.CapsOf(in.Replies)
		if caps.Color != c.color || !caps.Highlight || caps.Rows != c.rows || caps.Cols != c.cols ||
			caps.AltRows != c.alt[0] || caps.AltCols != c.alt[1] {
			t.Errorf("%s: %+v", c.tt, caps)
		}
		if c.wantReplyCodes != "" && caps.String() != c.wantReplyCodes {
			t.Errorf("%s: replies %s", c.tt, caps)
		}
		d.apply(t, rec(0x7E, 0xC2))
		if d.s.rows != c.alt[0] || d.s.cols != c.alt[1] {
			t.Errorf("%s: Erase/Write Alternate gives %dx%d", c.tt, d.s.rows, d.s.cols)
		}
		d.apply(t, rec(0x05, 0xC2)) // SNA Erase/Write
		if d.s.rows != 24 || d.s.cols != 80 {
			t.Errorf("%s: Erase/Write gives %dx%d", c.tt, d.s.rows, d.s.cols)
		}
	}
	// Query List: the replies listed (and the Summary).
	d := newDS(t, "IBM-3279-2", Size{Cols: 80, Rows: 25})
	d.apply(t, []byte{0xF3, 0x00, 0x07, 0x01, 0xFF, 0x03, 0x00, 0x86})
	in, _ := tn3270.ParseInput(d.sent[0])
	if got := tn3270.CapsOf(in.Replies).String(); got != "Summary, Color" {
		t.Errorf("Query List: %s", got)
	}
}

// Structured fields: Erase/Reset and Outbound 3270DS.
func TestStructuredFields(t *testing.T) {
	d := newDS(t, "IBM-3278-3", Size{Cols: 80, Rows: 25})
	d.apply(t, []byte{0xF3, 0x00, 0x04, 0x03, 0x80})
	if d.s.rows != 32 {
		t.Errorf("Erase/Reset alternate: %d rows", d.s.rows)
	}
	out := rec(0x40, 0x00, 0xF1, 0xC2, sba(0), "WSF")
	d.apply(t, append([]byte{0x11, 0x00, byte(len(out) + 2)}, out...))
	if d.rowText(0) != "WSF" || d.s.locked {
		t.Errorf("Outbound 3270DS: %q locked %v", d.rowText(0), d.s.locked)
	}
}

// Malformed records are refused, not applied past the error.
func TestBadRecords(t *testing.T) {
	d := newDS(t, "IBM-3278-2", Size{Cols: 80, Rows: 25})
	for _, r := range [][]byte{{0x99}, rec(0xF5, 0xC2, ordSBA, 0x7F), rec(0xF5, 0xC2, ordSBA, 0x3F, 0xFF), rec(0xF5, 0xC2, ordSFE, 3, 0xC0)} {
		d.s.commit()
		if err := d.record(r); err == nil {
			t.Errorf("% x accepted", r)
		}
	}
}

// TN3270E: the header on what is sent, records of other data types
// skipped.
func TestTN3270EHeader(t *testing.T) {
	d := newDS(t, "IBM-3278-2", Size{Cols: 80, Rows: 25})
	d.eMode.Store(true)
	d.apply(t, append([]byte{0, 0, 0, 0, 0}, rec(0xF5, 0xC3, sba(0), ordSF, code6[0], "E")...),
		append([]byte{0x05, 0, 0, 0, 1}, "NVT"...))
	if d.rowText(0) != " E" || d.s.locked {
		t.Fatalf("row %q", d.rowText(0))
	}
	if got := d.aid(form.PA2); !bytes.Equal(got, []byte{0, 0, 0, 0, 0, 0x6E}) {
		t.Errorf("PA2 % x", got)
	}
	if got := d.aid(form.PA2); !bytes.Equal(got, []byte{0, 0, 0, 0, 1, 0x6E}) {
		t.Errorf("sequence % x", got)
	}
}
