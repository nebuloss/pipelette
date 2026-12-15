package hp

import (
	"reflect"
	"strings"
	"testing"
)

// Table 4-1 (4-21): which letters carry which enhancement.
func TestEnhancementTable(t *testing.T) {
	table := map[Enhancement]string{
		HalfBright: "HIJKLMNO",
		Underline:  "DEFGLMNO",
		Inverse:    "BCFGJKNO",
		Blink:      "ACEGIKMO",
	}
	for c := byte('@'); c <= 'O'; c++ {
		var want Enhancement
		for bit, letters := range table {
			if strings.IndexByte(letters, c) >= 0 {
				want |= bit
			}
		}
		if got := want.Sequence(); got != "\x1b&d"+string(c) {
			t.Errorf("%v: %q, want ESC & d %c", want, got, c)
		}
		if e, ok := ParseEnhancement(string(c)); !ok || e != want {
			t.Errorf("parse %c: %v", c, e)
		}
	}
	// Example 1 (4-21): inverse and blinking is ESC & d C.
	if got := (Inverse | Blink).Sequence(); got != "\x1b&dC" {
		t.Errorf("example 1: %q", got)
	}
	for e, want := range map[Enhancement]string{
		0:                                 EndEnhancement,
		Security:                          "\x1b&dS",
		Security | Inverse:                "\x1b&dsB",
		Security | Underline | HalfBright: "\x1b&dsL",
	} {
		if got := e.Sequence(); got != want {
			t.Errorf("%v: %q, want %q", e, got, want)
		}
		if p, ok := ParseEnhancement(want[3:]); !ok || p != e {
			t.Errorf("parse %q: %v", want, p)
		}
	}
	if _, ok := ParseEnhancement("P"); ok {
		t.Error("P accepted")
	}
}

// The addressing examples of 4-9 to 4-11 and the sensing replies of 4-8.
func TestAddressing(t *testing.T) {
	cases := map[string]string{
		CursorScreen(6, 19):     "\x1b&a6y19C",
		CursorMemory(26, 59):    "\x1b&a26r59C",
		CursorRelative(-25, 15): "\x1b&a+15c-25R",
		Address{Col: Abs(69), Row: Rel(18), Memory: true}.Sequence(): "\x1b&a69c+18R",
		Address{Col: Rel(-15), Row: Abs(3)}.Sequence():               "\x1b&a-15c3Y",
		Address{Col: Abs(9), Row: Abs(47), Memory: true}.Sequence():  "\x1b&a9c47R",
		Address{Col: Abs(5)}.Sequence():                              "\x1b&a5C",
		Address{Row: Abs(23)}.Sequence():                             "\x1b&a23Y",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
	for reply, want := range map[string]Address{
		"\x1b&a020c040R": {Col: Abs(20), Row: Abs(40), Memory: true},
		"\x1b&a020c005Y": {Col: Abs(20), Row: Abs(5)},
		"\x1b&a+15c-25R": {Col: Rel(15), Row: Rel(-25), Memory: true},
		"\x1b&a6y19C":    {Col: Abs(19), Row: Abs(6)},
	} {
		got, err := ParseAddress(reply)
		if err != nil || got != want {
			t.Errorf("%q: %+v %v", reply, got, err)
		}
	}
	for _, bad := range []string{"\x1b&a", "\x1b&a12", "\x1b&a1c2y", "\x1b&a5Q", "\x1b&b5C"} {
		if _, err := ParseAddress(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// The example of 3-13: LOG-ON on f5, then the user labels shown; and
// the default f1 as the user keys menu returns it.
func TestSoftKeys(t *testing.T) {
	k := SoftKey{Key: 5, Label: "LOG-ON", String: "HELLO USER.ACCOUNT\r"}
	if err := k.Validate(); err != nil {
		t.Fatal(err)
	}
	if got := k.Sequence() + LabelsUser; got != "\x1b&f5k6d19LLOG-ONHELLO USER.ACCOUNT\r\x1b&jB" {
		t.Errorf("example: %q", got)
	}
	menu := "\x1b&f2a1k16d2Lf1              \x1bp"
	got, rest, err := ParseSoftKey(menu + "more")
	want := SoftKey{Key: 1, Attr: KeyTransmit, Label: "f1              ", String: "\x1bp"}
	if err != nil || got != want || rest != "more" {
		t.Errorf("parse: %+v %q %v", got, rest, err)
	}
	if got := want.Sequence(); got != menu {
		t.Errorf("round trip: %q", got)
	}
	if d := DefaultSoftKey(8); d.String != "\x1bw" || d.Label != "f8" || d.Attr != KeyTransmit {
		t.Errorf("default f8: %+v", d)
	}
	for _, bad := range []SoftKey{{Key: 0}, {Key: 9}, {Key: 1, Label: strings.Repeat("x", 17)},
		{Key: 1, String: strings.Repeat("x", 81)}, {Key: 1, Attr: 3}} {
		if bad.Validate() == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
	if got := (SoftKey{Key: 1, Label: strings.Repeat("x", 20)}).Sequence(); !strings.HasPrefix(got, "\x1b&f1k16d0L") {
		t.Errorf("long label not cut: %q", got)
	}
	for got, want := range map[string]string{
		ClearKeyString(3):     "\x1b&f3k-1L",
		TriggerKey(EnterKey):  "\x1b&f-1E",
		TriggerKey(2):         "\x1b&f2E",
		LabelMessage("HELLO"): "\x1b&j5LHELLO",
	} {
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
	if _, _, err := ParseSoftKey("\x1b&f1k5d2Lab"); err == nil {
		t.Error("short definition accepted")
	}
}

// The terminal ID reply (7-2) and the status examples of figures 7-1
// and 7-2.
func TestStatus(t *testing.T) {
	if id, err := ParseTerminalID("\x112392A\r\n"); err != nil || id != DefaultTerminalID {
		t.Errorf("ID: %q %v", id, err)
	}
	if _, err := ParseTerminalID("239\r"); err == nil {
		t.Error("short ID accepted")
	}
	s, err := ParsePrimaryStatus("\x1b\\400?420\r")
	if err != nil {
		t.Fatal(err)
	}
	want := PrimaryStatus{MemoryKB: 4, CapsLock: true, BlockMode: true, AutoLineFeed: true,
		SendsSecondary: true, EnterPending: true, SelfTestOK: true}
	if s != want {
		t.Errorf("primary: %+v", s)
	}
	// Figure 7-2 shows byte 8 as 0011 0100: identifies itself, no
	// printer module; byte 13 0010: memory locked.
	s2, err := ParseSecondaryStatus("\x1b|0400002\r")
	if err != nil {
		t.Fatal(err)
	}
	if s2 != (SecondaryStatus{Identifies: true, MemoryLocked: true}) {
		t.Errorf("secondary: %+v", s2)
	}
	for _, bad := range []string{"\x1b\\400?42\r", "\x1b\\400?4a0\r", "\x1b|400?420\r"} {
		if _, err := ParsePrimaryStatus(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// Table 6-3 (6-16).
func TestHandshakeTable(t *testing.T) {
	table := []struct {
		g, h bool
		want [3]Handshake // short block, long block, long character
	}{
		{false, false, [3]Handshake{DC1Trigger, DC1DC2DC1, NoHandshake}},
		{false, true, [3]Handshake{DC1Trigger, NoHandshake, NoHandshake}},
		{true, false, [3]Handshake{DC1DC2DC1, DC1DC2DC1, DC1DC2DC1}},
		{true, true, [3]Handshake{NoHandshake, NoHandshake, NoHandshake}},
	}
	for _, row := range table {
		for tr, want := range row.want {
			if got := HandshakeFor(Transfer(tr), row.g, row.h); got != want {
				t.Errorf("G=%v H=%v transfer %d: %v, want %v", row.g, row.h, tr, got, want)
			}
		}
	}
}

// Appendix A (A-4, A-5): modes and straps.
func TestModes(t *testing.T) {
	for got, want := range map[string]string{
		SetStrap(StrapTransmitFunctions, true):  "\x1b&s1A",
		SetStrap(StrapTransmitFunctions, false): "\x1b&s0A",
		SetMode(ModeAutoKeyboardLock, true):     "\x1b&k1K",
		SetMode(ModeSmoothScroll, false):        "\x1b&k0[",
		BlockPage:                               "\x1b&s1D\x1b&k1B",
		BlockLine:                               "\x1b&s0D\x1b&k1B",
		Character:                               "\x1b&k0B",
	} {
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// Fields: 4-26 (2392A) and 4-46, 4-47 (2394A).
func TestFields(t *testing.T) {
	if got := (Field{}).Draw("ab", 4); got != "\x1b[ab  \x1b]" {
		t.Errorf("plain: %q", got)
	}
	if got := (Field{Kind: TransmitOnly}).Start(); got != "\x1b{" {
		t.Errorf("transmit-only: %q", got)
	}
	f := Field{Enhancement: Inverse | Underline, Type: Numeric, Required: true}
	if got := f.Draw("123456", 5); got != "\x1b&dF\x1b[\x1b&er11E12345\x1b]\x1b&d@" {
		t.Errorf("numeric: %q", got)
	}
	for _, f := range []Field{
		{},
		{Type: Integer, Justify: true, TotalFill: true, PermanentMDT: true},
		{Type: ImpliedDecimalFill, Required: true},
	} {
		got, err := ParseEdits(f.Edits())
		if err != nil || got != f {
			t.Errorf("%q: %+v %v", f.Edits(), got, err)
		}
	}
	if got := (Field{}).Edits(); got != "\x1b&e0E" {
		t.Errorf("default edits: %q", got)
	}
	if _, err := ParseEdits("\x1b&e12E"); err == nil {
		t.Error("type 12 accepted")
	}
	for typ, cases := range map[FieldType][2]string{
		Alphabetic:    {"abZ ", "1-"},
		Integer:       {"09 ", "-.a"},
		SignedDecimal: {"1.-+ ", ",a"},
		Numeric:       {"1.,-+ ", "a"},
		Alphanumeric:  {"aZ9 .-+,", "/"},
		Constant:      {"", "a1 "},
	} {
		for _, c := range []byte(cases[0]) {
			if !typ.Accepts(c) {
				t.Errorf("%v refuses %q", typ, c)
			}
		}
		for _, c := range []byte(cases[1]) {
			if typ.Accepts(c) {
				t.Errorf("%v accepts %q", typ, c)
			}
		}
	}
}

// Table 3-1: block page with format mode, and without.
func TestParseBlock(t *testing.T) {
	for data, want := range map[string]Block{
		"\x11ab\x1fcd\x1f\x1fef\x1e":   {Fields: []string{"ab", "cd", "", "ef"}, Terminated: true},
		"line one\r\nline two\r\n\x1e": {Fields: []string{"line one", "line two"}, Terminated: true},
		"just a line\r":                {Fields: []string{"just a line"}},
		"\x1e\r":                       {Fields: []string{""}, Terminated: true},
	} {
		if got := ParseBlock(data, US, RS); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %+v", data, got)
		}
	}
}

// Block reads of a form: the separator the block carries, the host's
// answer to DC2, the default key strings.
func TestBlockHelpers(t *testing.T) {
	if SeparatorOf("ab\x1dcd\x1e") != GS || SeparatorOf("ab\x1fcd\x1e") != US || SeparatorOf("\x1e") != US {
		t.Error("SeparatorOf")
	}
	if got := ParseBlock("ab\x1dcd\x1d\x1e", SeparatorOf("ab\x1dcd\x1d\x1e"), RS); !reflect.DeepEqual(got.Fields, []string{"ab", "cd", ""}) {
		t.Errorf("GS block: %+v", got)
	}
	if BlockGo != "\x1bh\x1bc\x11" {
		t.Errorf("BlockGo %q", BlockGo)
	}
	if BlockSetup != "\x1b&s0G\x1b&s0H\x1b&s1D\x1b&k1B" {
		t.Errorf("BlockSetup %q", BlockSetup)
	}
	for n := 1; n <= Keys; n++ {
		if KeyOfString(DefaultKeyString(n)) != n {
			t.Errorf("key %d", n)
		}
	}
	for _, s := range []string{"", "\x1b", "\x1bx", "\x1bo", "p", "\x1bpp"} {
		if KeyOfString(s) != 0 {
			t.Errorf("KeyOfString(%q)", s)
		}
	}
}
