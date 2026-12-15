package term

import (
	"testing"
)

func TestUnescape(t *testing.T) {
	cases := map[string]string{
		`\E[H\E[J`:   "\x1b[H\x1b[J",
		`^G^?^[`:     "\a\x7f\x1b",
		`\n\r\t\b\f`: "\n\r\t\b\f",
		`\s\,\:\^\\`: " ,:^\\",
		`\0\033\177`: "\x00\x1b\x7f",
	}
	for in, want := range cases {
		got, err := Unescape(in)
		if err != nil || got != want {
			t.Errorf("Unescape(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{`\`, `^`, `\q`} {
		if _, err := Unescape(bad); err == nil {
			t.Errorf("Unescape(%q) accepted", bad)
		}
	}
}

func TestTparm(t *testing.T) {
	const setaf256 = "\x1b[%?%p1%{8}%<%t3%p1%d%e%p1%{16}%<%t9%p1%{8}%-%d%e38;5;%p1%d%;m"
	cases := []struct {
		s      string
		params []any
		want   string
	}{
		{"\x1b[%i%p1%d;%p2%dH", []any{0, 0}, "\x1b[1;1H"},
		{"\x1b[%i%p1%d;%p2%dH", []any{23, 79}, "\x1b[24;80H"},
		{"\x1bY%p1%' '%+%c%p2%' '%+%c", []any{2, 5}, "\x1bY\"%"}, // vt52 cup
		{setaf256, []any{1}, "\x1b[31m"},
		{setaf256, []any{9}, "\x1b[91m"},
		{setaf256, []any{200}, "\x1b[38;5;200m"},
		{"%p1%02d|%p1%3d|%p1%x|%p1%X|%p1%o", []any{10}, "10| 10|a|A|12"},
		{"%{3}%{4}%*%d %{7}%{2}%m%d %{1}%!%d", nil, "12 1 0"},
		{"%p1%Pa%ga%d%ga%d", []any{5}, "55"},
		{"%p1%s=%p1%l%d", []any{"abc"}, "abc=3"},
		{"%%%p1%c", []any{65}, "%A"},
		// Nested conditionals and else-if chains.
		{"%?%p1%t%?%p2%tA%eB%;%eC%;", []any{1, 0}, "B"},
		{"%?%p1%{1}%=%tone%e%p1%{2}%=%ttwo%eother%;", []any{2}, "two"},
		{"%?%p1%{1}%=%tone%e%p1%{2}%=%ttwo%eother%;", []any{3}, "other"},
	}
	for _, c := range cases {
		got, err := Tparm(c.s, nil, c.params...)
		if err != nil || got != c.want {
			t.Errorf("Tparm(%q, %v) = %q, %v; want %q", c.s, c.params, got, err, c.want)
		}
	}
	var statics [26]any
	if _, err := Tparm("%p1%PZ", &statics, 7); err != nil || statics[25] != 7 {
		t.Errorf("static variable: %v %v", statics[25], err)
	}
	for _, bad := range []string{"%p0", "%{12", "%?%p1%{0}%=%tA", "%z"} {
		if _, err := Tparm(bad, nil, 1); err == nil {
			t.Errorf("Tparm(%q) accepted", bad)
		}
	}
}

func TestStripPadding(t *testing.T) {
	if got := StripPadding("\x1b[H\x1b[J$<50>x$<2*/>"); got != "\x1b[H\x1b[Jx" {
		t.Errorf("%q", got)
	}
}

func TestParseSource(t *testing.T) {
	src := `# comment
demo|demo-alias|A demo terminal,
	am, cols#80, it#0x8,
	cup=\E[%i%p1%d;%p2%dH, el=\E[K$<3>,
	comma=a\,b, gone@, ich1=\E[@, xmc@,
	use=other, use=more,
next|second entry,
	bel=^G,
`
	es, err := ParseSource([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if len(es) != 2 {
		t.Fatalf("%d entries", len(es))
	}
	e := es[0]
	if e.Names[1] != "demo-alias" || e.Description != "A demo terminal" || !e.Bool("am") ||
		e.Number("cols") != 80 || e.Number("it") != 8 || e.Number("lines") != -1 {
		t.Errorf("entry %+v", e)
	}
	if v, _ := e.String("comma"); v != "a,b" {
		t.Errorf("comma %q", v)
	}
	if _, ok := e.String("gone"); ok || e.Number("xmc") != -1 {
		t.Error("cancelled capability present")
	}
	if v, _ := e.String("ich1"); v != "\x1b[@" {
		t.Errorf("a value ending with @ taken for a cancellation: %q", v)
	}
	if v, _ := e.String("use"); v != "other,more" {
		t.Errorf("use %q", v)
	}
	if _, err := ParseSource([]byte("\tam,\n")); err == nil {
		t.Error("capability outside an entry accepted")
	}
	if _, err := ParseSource([]byte("x|y,\n\tam\n")); err == nil {
		t.Error("missing comma accepted")
	}
}

// A % ending a string reaches the terminal (ncurses tvi955 rmacs=\E%).
func TestTparmTrailingPercent(t *testing.T) {
	if got, err := Tparm("\x1b%", nil); err != nil || got != "\x1b%" {
		t.Errorf("Tparm(ESC %%) = %q, %v", got, err)
	}
}
