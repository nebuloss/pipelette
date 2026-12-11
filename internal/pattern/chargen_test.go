package pattern

import "testing"

// The first two lines of the example in RFC 864.
func TestChargenRFC864(t *testing.T) {
	const want0 = " !\"#$%&'()*+,-./0123456789:;<=>?@ABCDEFGHIJKLMNOPQRSTUVWXYZ[\\]^_`abcdefg\r\n"
	const want1 = "!\"#$%&'()*+,-./0123456789:;<=>?@ABCDEFGHIJKLMNOPQRSTUVWXYZ[\\]^_`abcdefgh\r\n"
	if l := string(ChargenLine(nil, 0)); l != want0 {
		t.Errorf("line 0: %q", l)
	}
	if l := string(ChargenLine(nil, 1)); l != want1 {
		t.Errorf("line 1: %q", l)
	}
	if string(ChargenLine(nil, 95)) != want0 {
		t.Error("pattern does not repeat after 95 lines")
	}
}
