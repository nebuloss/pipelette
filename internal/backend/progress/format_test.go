package progress

import (
	"errors"
	"testing"
)

var (
	euro = numFmt{group: '.', point: ',', dateOrder: "dmy"}
	us   = numFmt{group: ',', point: '.', dateOrder: "mdy"}
)

func mustFormat(t *testing.T, src string, k kind) format {
	t.Helper()
	f, err := parseFormat(src, k)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// The ABL Reference's format examples: > suppresses a leading zero, 9
// keeps it, the separator shows between digits only, - is the sign.
func TestNumberDisplay(t *testing.T) {
	for _, tc := range []struct {
		src  string
		k    kind
		n    int64
		nf   numFmt
		want string
	}{
		{">>>,>>9", kInt, 0, euro, "      0"},
		{">>>,>>9", kInt, 1234, euro, "  1.234"},
		{">>>,>>9", kInt, 1234, us, "  1,234"},
		{">>>,>>9", kInt, 999999, euro, "999.999"},
		{">>>,>>9", kInt, 1000000, euro, "???????"},
		{">>>,>>9", kInt, -5, euro, "???????"},
		{"->>,>>9.99", kDec, -123450, euro, " -1.234,50"},
		{"->>,>>9.99", kDec, 1250, euro, "     12,50"},
		{"->>,>>9.99", kDec, 1250, us, "     12.50"},
		{">9.99", kDec, 5, euro, " 0,05"},
		{">>>>9", kInt, 42, euro, "   42"},
	} {
		f := mustFormat(t, tc.src, tc.k)
		if got := f.number(tc.n, tc.nf); got != tc.want {
			t.Errorf("%s %d: %q, want %q", tc.src, tc.n, got, tc.want)
		}
		if len([]rune(tc.want)) != f.width {
			t.Errorf("%s: width %d, want %d", tc.src, f.width, len([]rune(tc.want)))
		}
	}
}

func TestNumberParse(t *testing.T) {
	dec := mustFormat(t, "->>,>>9.99", kDec)
	in := mustFormat(t, ">>>,>>9", kInt)
	for _, tc := range []struct {
		f    format
		in   string
		nf   numFmt
		want int64
		err  error
	}{
		{in, "1.234", euro, 1234, nil},
		{in, "1234", euro, 1234, nil},
		{in, "", euro, 0, nil},
		{in, "12a", euro, 0, errNumChar},
		{in, "-3", euro, 0, errNumChar},
		{in, "1234567", euro, 0, errTooLarge},
		{dec, "12,5", euro, 1250, nil},
		{dec, "12.5", us, 1250, nil},
		{dec, "-1.234,50", euro, -123450, nil},
		{dec, "1,005", euro, 101, nil},
		{dec, "1,004", euro, 100, nil},
		{dec, "12,5,0", euro, 0, errNumChar},
	} {
		v, err := tc.f.parse(tc.in, tc.nf)
		if !errors.Is(err, tc.err) || (err == nil && v.Num != tc.want) {
			t.Errorf("%s %q: %d %v, want %d %v", tc.f.src, tc.in, v.Num, err, tc.want, tc.err)
		}
	}
}

func TestDates(t *testing.T) {
	f := mustFormat(t, "99/99/9999", kDate)
	v, err := f.parse("31/12/2026", euro)
	if err != nil || f.display(v, euro) != "31/12/2026" || f.display(v, us) != "12/31/2026" {
		t.Fatalf("%v %q", err, f.display(v, euro))
	}
	for _, bad := range []string{"31/02/2026", "00/01/2026", "01/  /2026", "12/13/2026", "aa/bb/cccc"} {
		if _, err := f.parse(bad, euro); !errors.Is(err, errDate) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if v, err := f.parse("  /  /    ", euro); err != nil || !v.Unknown || f.display(v, euro) != "          " {
		t.Errorf("blank date: %+v %v", v, err)
	}
	if _, err := f.parse("12/31/2026", us); err != nil {
		t.Errorf("mdy: %v", err)
	}
	f2 := mustFormat(t, "99/99/99", kDate)
	if v, err := f2.parse("01/02/49", euro); err != nil || v.Date.Year() != 2049 {
		t.Errorf("-yy 1950: %v %v", v.Date, err)
	}
	if string(f.template()) != "  /  /    " {
		t.Errorf("template %q", string(f.template()))
	}
}

func TestLogicalAndCharacter(t *testing.T) {
	l := mustFormat(t, "oui/non", kLogical)
	for in, want := range map[string]bool{"oui": true, "o": true, "NON": false, "n": false, "yes": true, "no": false} {
		v, err := l.parse(in, euro)
		if err != nil || v.Bool != want {
			t.Errorf("%q: %v %v", in, v.Bool, err)
		}
	}
	if _, err := l.parse("peut-être", euro); !errors.Is(err, errLogical) {
		t.Errorf("accepted: %v", err)
	}
	if l.display(value{Bool: true}, euro) != "oui" || l.width != 3 {
		t.Errorf("display %q", l.display(value{Bool: true}, euro))
	}
	c := mustFormat(t, "x(20)", kChar)
	if c.width != 20 || c.display(value{Str: "Crème brûlée"}, euro) != "Crème brûlée        " {
		t.Errorf("x(20): %d %q", c.width, c.display(value{Str: "Crème brûlée"}, euro))
	}
	for _, bad := range []struct {
		src string
		k   kind
	}{{"x(0)", kChar}, {"y(3)", kChar}, {">>9.", kDec}, {">>9.99", kInt}, {"9a9", kInt}, {"99-99-99", kDate}, {"oui", kLogical}} {
		if _, err := parseFormat(bad.src, bad.k); err == nil {
			t.Errorf("format %q accepted", bad.src)
		}
	}
}

func TestCharsets(t *testing.T) {
	l1, _ := newCharset("iso-8859-1")
	l15, _ := newCharset("iso-8859-15")
	u8, _ := newCharset("utf-8")
	for _, tc := range []struct {
		cs   charset
		in   string
		want string
	}{
		{l1, "é€œ", "\xe9??"},
		{l15, "é€œ¤", "\xe9\xa4\xbd?"},
		{u8, "é€", "é€"},
	} {
		if got := string(tc.cs.encode(tc.in)); got != tc.want {
			t.Errorf("%s %q: %q, want %q", tc.cs.name, tc.in, got, tc.want)
		}
	}
	if got := string(l15.decode([]byte("a\xe9\xa4\x1b["))); got != "aé€\x1b[" {
		t.Errorf("decode %q", got)
	}
	if got := string(l1.decode([]byte("\x9b"))); got != "\x9b" {
		t.Errorf("C1 decoded: %q", got)
	}
}
