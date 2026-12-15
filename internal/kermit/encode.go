package kermit

import "errors"

// codec encodes and decodes the data field (manual, 6.4 "Control
// character prefixing", 6.5 "8th-bit prefixing", 6.6 "Repeat count
// prefixing"). The prefixes are the agreed ones; qctl is the control
// prefix of the side that encodes.
type codec struct {
	qctl byte
	qbin byte // 0: no 8th-bit prefixing
	rept byte // 0: no repeat counts
}

// maxRepeat is the largest repeat count, tochar(94) = '~'.
const maxRepeat = 94

// unit appends the encoding of one byte, without repeat count.
func (c codec) unit(dst []byte, b byte) []byte {
	if c.qbin != 0 && b&0x80 != 0 {
		dst = append(dst, c.qbin)
		b &= 0x7f
	}
	a := b & 0x7f
	switch {
	case a < 32 || a == 127:
		return append(dst, c.qctl, ctl(b))
	case a == c.qctl || (c.qbin != 0 && a == c.qbin) || (c.rept != 0 && a == c.rept):
		return append(dst, c.qctl, b)
	}
	return append(dst, b)
}

// encode appends as much of src as fits in max characters and returns
// the result and the number of bytes of src used. A prefixed sequence is
// never split.
func (c codec) encode(dst, src []byte, max int) ([]byte, int) {
	limit := len(dst) + max
	var u, r [8]byte
	i := 0
	for i < len(src) {
		b := src[i]
		run := 1
		if c.rept != 0 {
			for i+run < len(src) && src[i+run] == b && run < maxRepeat {
				run++
			}
		}
		seq := c.unit(u[:0], b)
		used := 1
		if run > 2 || (run == 2 && len(seq) > 1) {
			seq = append(append(r[:0], c.rept, tochar(run)), seq...)
			used = run
		}
		if len(dst)+len(seq) > limit {
			break
		}
		dst = append(dst, seq...)
		i += used
	}
	return dst, i
}

var errBadData = errors.New("kermit: badly prefixed data")

// decode appends the bytes src encodes.
func (c codec) decode(dst, src []byte) ([]byte, error) {
	for i := 0; i < len(src); {
		ch := src[i]
		i++
		n := 1
		if c.rept != 0 && ch == c.rept {
			if i+1 >= len(src) {
				return dst, errBadData
			}
			n = unchar(src[i])
			if n < 0 {
				return dst, errBadData
			}
			ch = src[i+1]
			i += 2
		}
		var hi byte
		if c.qbin != 0 && ch == c.qbin {
			if i >= len(src) {
				return dst, errBadData
			}
			hi = 0x80
			ch = src[i]
			i++
		}
		if ch == c.qctl {
			if i >= len(src) {
				return dst, errBadData
			}
			ch = src[i]
			i++
			if a := ch & 0x7f; a >= 63 && a <= 95 {
				ch = ctl(ch)
			}
		}
		ch |= hi
		for range n {
			dst = append(dst, ch)
		}
	}
	return dst, nil
}
