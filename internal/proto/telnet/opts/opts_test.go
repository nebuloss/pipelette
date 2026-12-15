package opts

import (
	"reflect"
	"testing"
)

// RFC 1571 section 5, "Server Summary", one case per line.
func TestEnvReversedHeuristics(t *testing.T) {
	const VAR, VALUE, USERVAR = "\x00", "\x01", "\x03"
	cases := []struct {
		name string
		in   string
		want bool
	}{
		{"IS followed by VAR", VAR + "USER" + VALUE + "joe", false},
		{"IS followed by VALUE", VALUE + "USER" + VAR + "joe", true},
		{"two consecutive VARs", USERVAR + "X" + VAR + "A" + VAR + "B", false},
		{"consecutive VALUEs", USERVAR + "X" + VALUE + "A" + VALUE + "B", true},
		{"empty VALUE", USERVAR + "X" + VALUE + USERVAR + "Y" + VAR + "v", false},
		{"empty VAR", USERVAR + "X" + VAR + USERVAR + "Y" + VALUE + "v", true},
		{"counts: VARs and USERVARs = VALUEs", USERVAR + "X" + VALUE + "x" + USERVAR + "Y" + VAR + "y", false},
		{"well known VAR", USERVAR + "X" + VAR + "DISPLAY" + VALUE + "d" + USERVAR + "Q", false},
		{"nothing to go on", USERVAR + "X", false},
	}
	for _, c := range cases {
		if got := envReversed([]byte(c.in)); got != c.want {
			t.Errorf("%s: reversed = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestEnvParse(t *testing.T) {
	// The IS of RFC 1572's example.
	in := "\x00USER\x01joe\x00ACCT\x01kernel\x00USER\x01joe\x00DISPLAY\x01foo:0.0\x03SHELL\x01/bin/csh"
	got := envParse([]byte(in), envVar, envValue)
	want := []envItem{
		{Name: "USER", Value: "joe", Defined: true},
		{Name: "ACCT", Value: "kernel", Defined: true},
		{Name: "USER", Value: "joe", Defined: true},
		{Name: "DISPLAY", Value: "foo:0.0", Defined: true},
		{User: true, Name: "SHELL", Value: "/bin/csh", Defined: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
	// ESC quotes type bytes and itself.
	got = envParse([]byte("\x00A\x02\x00B\x01x\x02\x02y"), envVar, envValue)
	if len(got) != 1 || got[0].Name != "A\x00B" || got[0].Value != "x\x02y" {
		t.Errorf("escapes: %+v", got)
	}
}

func TestParseSpeed(t *testing.T) {
	// RFC 1079's examples.
	if tx, rx, ok := parseSpeed("9600,100"); !ok || tx != 9600 || rx != 100 {
		t.Errorf("9600,100: %d %d %v", tx, rx, ok)
	}
	if tx, rx, ok := parseSpeed("1200,1200"); !ok || tx != 1200 || rx != 1200 {
		t.Errorf("1200,1200: %d %d %v", tx, rx, ok)
	}
	for _, bad := range []string{"", "9600", "a,b", "-1,5", "0,9600", "1,99999999999", " 1,2"} {
		if _, _, ok := parseSpeed(bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestNvtName(t *testing.T) {
	if n, ok := nvtName([]byte("DEC-VT220"), 40); n != "DEC-VT220" || !ok {
		t.Errorf("%q %v", n, ok)
	}
	if n, ok := nvtName([]byte("a\x1b[b c"), 40); n != "a[bc" || ok {
		t.Errorf("%q %v", n, ok)
	}
}

func TestModeString(t *testing.T) {
	if s := modeString(modeEdit | modeTrapSig); s != "edit|trapsig" {
		t.Errorf("%q", s)
	}
}

func TestLocationIP(t *testing.T) {
	for in, want := range map[string]string{"0A000001": "10.0.0.1", "c0a80001": "192.168.0.1", "167772161": "10.0.0.1", "Building 4": "", "12": ""} {
		got := ""
		if ip := locationIP(in); ip != nil {
			got = ip.String()
		}
		if got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
