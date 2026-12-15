package kermit

import "errors"

// The packet layer: the Kermit Protocol Manual (6th edition), chapters
// 4 ("Packet format"), 6.3 ("Error detection": the block checks) and the
// long packet extension (C-Kermit, "Kermit extensions": LEN 0, LENX1,
// LENX2, HCHECK).

const (
	mark = 0x01 // MARK: SOH begins every packet

	// maxShort is the largest LEN of a normal packet.
	maxShort = 94
	// MaxLong is the longest extended-length packet received (LENX
	// counts DATA and CHECK): 95 × 94 + 94, the largest two characters
	// can say. C-Kermit's own limit is 9024 as well.
	MaxLong = 95*94 + 94
)

// tochar makes a number 0..94 printable; unchar undoes it; ctl toggles
// the control bit (manual, 2.1.2).
func tochar(x int) byte { return byte(x + 32) }
func unchar(c byte) int { return int(c) - 32 }
func ctl(c byte) byte   { return c ^ 64 }

// checkLen is the number of characters of block check type t.
func checkLen(t int) int { return t }

// check1 is the single-character arithmetic checksum (6.3): the sum s
// of the characters, folded: tochar((s + ((s & 192) / 64)) & 63).
func check1(b []byte) byte {
	s := 0
	for _, c := range b {
		s += int(c)
	}
	return tochar((s + (s&192)/64) & 63)
}

// sum12 is the two-character checksum's 12-bit sum.
func sum12(b []byte) int {
	s := 0
	for _, c := range b {
		s += int(c)
	}
	return s & 07777
}

// CRC16 is the Kermit CRC-CCITT of block check type 3: polynomial
// x^16+x^12+x^5+1 processed low bit first (0x8408), initial value 0,
// no final XOR. This is the manual's table-less algorithm, taking each
// byte four bits at a time.
func CRC16(b []byte) uint16 {
	var crc uint16
	for _, c := range b {
		q := (crc ^ uint16(c)) & 017
		crc = (crc >> 4) ^ (q * 010201)
		q = (crc ^ uint16(c>>4)) & 017
		crc = (crc >> 4) ^ (q * 010201)
	}
	return crc
}

// appendCheck appends the block check of type t over b.
func appendCheck(dst, b []byte, t int) []byte {
	switch t {
	case 2:
		s := sum12(b)
		return append(dst, tochar(s>>6&077), tochar(s&077))
	case 3:
		c := CRC16(b)
		return append(dst, tochar(int(c>>12)&017), tochar(int(c>>6)&077), tochar(int(c)&077))
	}
	return append(dst, check1(b))
}

// packet is a decoded packet: its data field still encoded.
type packet struct {
	seq  int
	typ  byte
	data []byte
}

// appendPacket appends MARK LEN SEQ TYPE DATA CHECK (no EOL, no
// padding). Data too long for a normal packet makes an extended one:
// LEN is tochar(0), then LENX1 LENX2 (DATA + CHECK length) and HCHECK,
// the type-1 check of LEN SEQ TYPE LENX1 LENX2.
func appendPacket(dst []byte, seq int, typ byte, data []byte, t int) []byte {
	dst = append(dst, mark)
	start := len(dst)
	if n := 2 + len(data) + checkLen(t); n <= maxShort {
		dst = append(dst, tochar(n), tochar(seq&63), typ)
	} else {
		x := len(data) + checkLen(t)
		dst = append(dst, tochar(0), tochar(seq&63), typ, tochar(x/95), tochar(x%95))
		dst = append(dst, check1(dst[start:]))
	}
	dst = append(dst, data...)
	return appendCheck(dst, dst[start:], t)
}

var errBadPacket = errors.New("kermit: damaged packet")

// parseBody checks and splits a packet's characters after MARK, from
// LEN to the end of CHECK. try lists the block check types to accept,
// the expected one first.
func parseBody(b []byte, try []int) (packet, error) {
	if len(b) < 3 {
		return packet{}, errBadPacket
	}
	seq, typ := unchar(b[1]), b[2]
	if seq < 0 || seq > 63 {
		return packet{}, errBadPacket
	}
	rest := 3 // where DATA begins
	if unchar(b[0]) == 0 {
		if len(b) < 6 || b[5] != check1(b[:5]) {
			return packet{}, errBadPacket
		}
		rest = 6
	}
	for _, t := range try {
		n := len(b) - checkLen(t)
		if n < rest {
			continue
		}
		if string(appendCheck(nil, b[:n], t)) == string(b[n:]) {
			return packet{seq: seq, typ: typ, data: b[rest:n]}, nil
		}
	}
	return packet{}, errBadPacket
}

// bodyLen tells, from the characters after MARK read so far, how many
// the packet has in all (LEN to CHECK): 0 when more header is needed,
// -1 when the header is invalid.
func bodyLen(b []byte) int {
	if len(b) == 0 {
		return 0
	}
	l := unchar(b[0])
	switch {
	case l == 0:
		if len(b) < 6 {
			return 0
		}
		if b[5] != check1(b[:5]) {
			return -1
		}
		x := unchar(b[3])*95 + unchar(b[4])
		if unchar(b[3]) < 0 || unchar(b[4]) < 0 || unchar(b[4]) > 94 || x > MaxLong+3 {
			return -1
		}
		return 6 + x
	case l >= 3 && l <= maxShort:
		return 1 + l
	}
	return -1 // 1 and 2 (extra-long packets) are not supported
}
