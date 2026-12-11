package scp

import (
	"io/fs"
	"math"
	"strings"
)

// record is one control line of the protocol, without its newline:
//
//	C<mode> <size> <name>              a file follows (size bytes, then a status byte)
//	D<mode> 0 <name>                   enter a directory
//	E                                  leave it
//	T<mtime> <usec> <atime> <usec>     times for the next C or D
type record struct {
	kind  byte
	mode  fs.FileMode
	size  int64
	name  string
	mtime int64
	atime int64
	// timesOK is false when a T record's seconds overflow: scp.c then
	// ignores the times instead of failing.
	timesOK bool
}

// protoError is scp.c's SCREWUP: reported as "protocol error: ...", and
// the transfer stops.
type protoError string

func (e protoError) Error() string { return "protocol error: " + string(e) }

// nameError is a file name scp.c refuses to create (empty, with a slash,
// "." or ".."), which would let the sender write outside the target.
type nameError string

func (e nameError) Error() string { return "error: unexpected filename: " + string(e) }

// errNotControl is a line that is no control record at all.
var errNotControl = protoError("expected control record")

// parseRecord parses a control line the way scp.c's sink does.
func parseRecord(line string) (record, error) {
	if line == "" {
		return record{}, errNotControl
	}
	r := record{kind: line[0]}
	switch r.kind {
	case 'E':
		return r, nil
	case 'T':
		return parseTimes(line[1:])
	case 'C', 'D':
	default:
		return record{}, errNotControl
	}
	if len(line) < 5 {
		return record{}, protoError("bad mode")
	}
	var mode uint32
	for _, c := range []byte(line[1:5]) {
		if c < '0' || c > '7' {
			return record{}, protoError("bad mode")
		}
		mode = mode<<3 | uint32(c-'0')
	}
	r.mode = fs.FileMode(mode)
	rest := line[5:]
	if !strings.HasPrefix(rest, " ") {
		return record{}, protoError("mode not delimited")
	}
	rest = rest[1:]
	size, rest, ok, overflow := number(rest)
	if !ok {
		return record{}, protoError("size not present")
	}
	if !strings.HasPrefix(rest, " ") {
		return record{}, protoError("size not delimited")
	}
	if overflow {
		return record{}, protoError("size out of range")
	}
	r.size = size
	r.name = rest[1:]
	if r.name == "" || strings.Contains(r.name, "/") || r.name == "." || r.name == ".." {
		return record{}, nameError(r.name)
	}
	return r, nil
}

func parseTimes(s string) (record, error) {
	r := record{kind: 'T', timesOK: true}
	var ovf bool
	var ok bool
	r.mtime, s, ok, ovf = number(s)
	if !ok {
		return record{}, protoError("mtime.sec not present")
	}
	if !strings.HasPrefix(s, " ") {
		return record{}, protoError("mtime.sec not delimited")
	}
	r.timesOK = r.timesOK && !ovf
	usec, s, _, ovf := number(s[1:])
	if !strings.HasPrefix(s, " ") || ovf || usec > 999999 {
		return record{}, protoError("mtime.usec not delimited")
	}
	r.atime, s, ok, ovf = number(s[1:])
	if !ok {
		return record{}, protoError("atime.sec not present")
	}
	if !strings.HasPrefix(s, " ") {
		return record{}, protoError("atime.sec not delimited")
	}
	r.timesOK = r.timesOK && !ovf
	usec, s, _, ovf = number(s[1:])
	if s != "" || ovf || usec > 999999 {
		return record{}, protoError("atime.usec not delimited")
	}
	return r, nil
}

// number reads leading decimal digits. ok is false when there are none;
// overflow is set beyond int64, the digits being consumed all the same,
// as strtoull does.
func number(s string) (v int64, rest string, ok, overflow bool) {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		d := int64(s[i] - '0')
		if v > (math.MaxInt64-d)/10 {
			overflow = true
		} else if !overflow {
			v = v*10 + d
		}
		i++
	}
	if overflow {
		v = math.MaxInt64
	}
	return v, s[i:], i > 0, overflow
}
