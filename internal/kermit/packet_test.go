package kermit

import (
	"bytes"
	"testing"
)

// The Kermit CRC is CRC-16/KERMIT of the CRC catalogue: check value of
// "123456789" 0x2189.
func TestCRC16(t *testing.T) {
	if got := CRC16([]byte("123456789")); got != 0x2189 {
		t.Errorf("CRC16(123456789) = %#04x, want 0x2189", got)
	}
	if got := CRC16(nil); got != 0 {
		t.Errorf("CRC16() = %#x", got)
	}
}

// The single-character checksum by the manual's formula, worked by
// hand: "# N" (a NAK for packet 0) sums to 35+32+78 = 145; 145 & 192 =
// 128, / 64 = 2; (145 + 2) & 63 = 19; tochar(19) = '3'.
func TestCheck1(t *testing.T) {
	if got := check1([]byte("# N")); got != '3' {
		t.Errorf("check1 = %q, want '3'", got)
	}
	if got := string(appendPacket(nil, 0, 'N', nil, 1)); got != "\x01# N3" {
		t.Errorf("NAK 0 = %q", got)
	}
}

// The two-character checksum: the 12-bit sum in two 6-bit characters.
func TestCheck2(t *testing.T) {
	// "$ N" = 36+32+78 = 146 = 2*64 + 18: tochar(2) tochar(18) = "\"2".
	if got := string(appendCheck(nil, []byte("$ N"), 2)); got != "\"2" {
		t.Errorf("check2 = %q", got)
	}
}

// A Send-Init packet as C-Kermit 10.0 (Debian ckermit 416~beta12) sends
// it, captured on a raw socket: its block check is the type 1 'W'.
const ckermitS = "\x019 S~/ @-#Y3~^>J)0___^\"U1@W\r"

func TestRealSendInit(t *testing.T) {
	body := []byte(ckermitS[1 : len(ckermitS)-1])
	if n := bodyLen(body); n != len(body) {
		t.Fatalf("bodyLen = %d, want %d", n, len(body))
	}
	p, err := parseBody(body, []int{1})
	if err != nil {
		t.Fatal(err)
	}
	if p.seq != 0 || p.typ != 'S' || string(p.data) != "~/ @-#Y3~^>J)0___^\"U1@" {
		t.Fatalf("packet %+v", p)
	}
	s := parseInit(p.data)
	want := sinit{maxl: 94, time: 15, npad: 0, padc: 0, eol: '\r', qctl: '#', qbin: 'Y', chkt: '3', rept: '~',
		capas: capLong | capWindow | capAttrs | 16 | 32, windo: 30, maxlx: 42*95 + 9}
	if s != want {
		t.Errorf("parseInit:\n got %+v\nwant %+v", s, want)
	}
	// Our answer: 8-bit as is, CRC, repeat counts, long packets and
	// attributes, no windows.
	me := reply(&Config{}, s)
	a := negotiate(me, s)
	if a.check != 3 || a.send.rept != '~' || a.send.qbin != 0 || !a.long || !a.attrs || a.maxlx != 3999 {
		t.Errorf("agreed %+v", a)
	}
	if me.windo != 1 || me.capas&capWindow != 0 {
		t.Errorf("windows not declined: %+v", me)
	}
	// Damaged: refused.
	bad := bytes.Clone(body)
	bad[5] ^= 1
	if _, err := parseBody(bad, []int{1}); err == nil {
		t.Error("damaged packet accepted")
	}
}

func TestPacketRoundTrip(t *testing.T) {
	for _, n := range []int{0, 1, 88, 89, 90, 91, 92, 200, MaxLong - 3} {
		for check := 1; check <= 3; check++ {
			data := bytes.Repeat([]byte{'a'}, n)
			for i := range data {
				data[i] = byte(33 + i%90)
			}
			pkt := appendPacket(nil, 63, 'D', data, check)
			body := pkt[1:]
			long := 2+n+check > maxShort
			if long != (body[0] == ' ') {
				t.Errorf("n=%d check=%d: long=%v, LEN %q", n, check, long, body[0])
			}
			if got := bodyLen(body); got != len(body) {
				t.Errorf("n=%d check=%d: bodyLen %d, want %d", n, check, got, len(body))
				continue
			}
			p, err := parseBody(body, []int{check})
			if err != nil || p.seq != 63 || p.typ != 'D' || !bytes.Equal(p.data, data) {
				t.Errorf("n=%d check=%d: %v %d %q", n, check, err, p.seq, p.typ)
			}
			// The wrong block check type does not pass.
			if _, err := parseBody(body, []int{check%3 + 1}); err == nil && n > 0 {
				t.Errorf("n=%d check=%d accepted as type %d", n, check, check%3+1)
			}
			for _, c := range pkt[1:] {
				if c < 32 || c > 126 {
					t.Fatalf("control character %#x in a packet", c)
				}
			}
		}
	}
}

// The extended header's own check protects the length.
func TestLongHeaderCheck(t *testing.T) {
	pkt := appendPacket(nil, 1, 'D', bytes.Repeat([]byte{'x'}, 500), 3)
	body := bytes.Clone(pkt[1:])
	body[3]++ // LENX1
	if bodyLen(body[:6]) != -1 {
		t.Error("damaged extended length accepted")
	}
}

// Prefixing examples (manual, 6.4 to 6.6).
func TestEncodeExamples(t *testing.T) {
	plain := codec{qctl: '#'}
	full := codec{qctl: '#', qbin: '&', rept: '~'}
	cases := []struct {
		c    codec
		in   string
		want string
	}{
		{plain, "\x01", "#A"},       // ^A is prefixed and made printable
		{plain, "a\r\n", "a#M#J"},   // CR LF
		{plain, "#", "##"},          // the prefix itself
		{plain, "\x7f", "#?"},       // DEL
		{plain, "\x81", "#\xc1"},    // no 8th-bit prefixing: 8 bits go through
		{plain, "~&", "~&"},         // not prefixes here
		{full, "\xc1", "&A"},        // 8th bit prefixed
		{full, "\x81", "&#A"},       // 8th bit and control
		{full, "&~", "#&#~"},        // the other prefixes are quoted
		{full, "AAAAAAAA", "~(A"},   // tochar(8) = '('
		{full, "AA", "AA"},          // two plain: not worth a count
		{full, "\x00\x00", "~\"#@"}, // two prefixed: counted
		{full, string(bytes.Repeat([]byte{'z'}, 100)), "~~z~&z"}, // 94 + 6
	}
	for _, c := range cases {
		got, used := c.c.encode(nil, []byte(c.in), 1000)
		if string(got) != c.want || used != len(c.in) {
			t.Errorf("encode(%q) = %q (%d used), want %q", c.in, got, used, c.want)
		}
		back, err := c.c.decode(nil, got)
		if err != nil || string(back) != c.in {
			t.Errorf("decode(%q) = %q, %v", got, back, err)
		}
	}
}

// A prefixed sequence is never cut by the packet's end.
func TestEncodeFits(t *testing.T) {
	c := codec{qctl: '#', qbin: '&', rept: '~'}
	src := []byte("ab\x81")
	got, used := c.encode(nil, src, 4)
	if string(got) != "ab" || used != 2 {
		t.Errorf("got %q, %d used", got, used)
	}
}

// Every byte value, every codec, every room: what is encoded decodes
// back.
func TestEncodeAllBytes(t *testing.T) {
	var all []byte
	for i := range 256 {
		all = append(all, byte(i))
	}
	all = append(all, bytes.Repeat([]byte{0xff}, 200)...)
	all = append(all, bytes.Repeat([]byte{'#'}, 3)...)
	for _, c := range []codec{{qctl: '#'}, {qctl: '#', qbin: '&'}, {qctl: '#', rept: '~'}, {qctl: '#', qbin: '&', rept: '~'}} {
		for _, room := range []int{5, 20, 90, 4000} {
			var dec []byte
			for src := all; len(src) > 0; {
				enc, used := c.encode(nil, src, room)
				if used == 0 || len(enc) > room {
					t.Fatalf("%+v room %d: used %d, len %d", c, room, used, len(enc))
				}
				for _, b := range enc {
					if c.qbin != 0 && (b < 32 || b > 126) {
						t.Fatalf("%+v: byte %#x not printable", c, b)
					}
					if b&0x7f < 32 || b&0x7f == 127 {
						t.Fatalf("%+v: control %#x in data", c, b)
					}
				}
				var err error
				if dec, err = c.decode(dec, enc); err != nil {
					t.Fatal(err)
				}
				src = src[used:]
			}
			if !bytes.Equal(dec, all) {
				t.Fatalf("%+v room %d: round trip differs", c, room)
			}
		}
	}
}

func TestDecodeBad(t *testing.T) {
	c := codec{qctl: '#', qbin: '&', rept: '~'}
	for _, in := range []string{"#", "&", "~", "~(", "~(&"} {
		if _, err := c.decode(nil, []byte(in)); err == nil {
			t.Errorf("decode(%q) accepted", in)
		}
	}
}

func TestInitDefaultsAndBlanks(t *testing.T) {
	if s := parseInit(nil); s != defaults() {
		t.Errorf("empty Send-Init: %+v", s)
	}
	// Only MAXL and TIME, the rest blank.
	s := parseInit([]byte("~*        "))
	if s.maxl != 94 || s.time != 10 || s.qctl != '#' || s.chkt != '1' || s.rept != ' ' {
		t.Errorf("%+v", s)
	}
	// A side that asks for 8th-bit prefixing gets it; one that only
	// agrees does not impose it.
	me := ours(&Config{})
	if a := negotiate(me, sinit{qbin: '&', chkt: '1', qctl: '#'}); a.send.qbin != '&' || a.recv.qbin != '&' {
		t.Errorf("8th-bit prefix not agreed: %+v", a)
	}
	if a := negotiate(me, sinit{qbin: 'Y', chkt: '1', qctl: '#'}); a.send.qbin != 0 {
		t.Errorf("8th-bit prefix without a request: %+v", a)
	}
	// Different block checks fall back to type 1.
	if a := negotiate(me, sinit{chkt: '2', qctl: '#'}); a.check != 1 {
		t.Errorf("check %d", a.check)
	}
	// Our own Send-Init reads back as itself.
	if got := parseInit(me.encode()); got != me {
		t.Errorf("round trip:\n got %+v\nwant %+v", got, me)
	}
}

func TestAttributes(t *testing.T) {
	size, mod := parseAttributes([]byte("\"\"B8#120240102 03:04:05!\"121$1234"))
	if size != 1234 || mod.Year() != 2024 || mod.Second() != 5 {
		t.Errorf("size %d, mod %v", size, mod)
	}
	// Only K: an upper bound of the size, made a lower one.
	if size, _ := parseAttributes([]byte("!\"10")); size != 10*1024-1023 {
		t.Errorf("size from K: %d", size)
	}
	if size, _ := parseAttributes([]byte("1~")); size != -1 {
		t.Errorf("truncated attribute: %d", size)
	}
}
