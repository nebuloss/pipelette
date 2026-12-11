package telnet

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

// recorder writes every event as text, merging adjacent data.
type recorder struct {
	b      strings.Builder
	inData bool
}

func (r *recorder) Data(p []byte) {
	if !r.inData {
		r.b.WriteString("D:")
		r.inData = true
	}
	fmt.Fprintf(&r.b, "%x", p)
}

func (r *recorder) end() {
	if r.inData {
		r.b.WriteString(";")
		r.inData = false
	}
}

func (r *recorder) Command(c byte) {
	r.end()
	fmt.Fprintf(&r.b, "C:%s;", CommandName(c))
}

func (r *recorder) Negotiate(v, o byte) {
	r.end()
	fmt.Fprintf(&r.b, "N:%s %d;", CommandName(v), o)
}

func (r *recorder) Sub(o byte, d []byte) {
	r.end()
	fmt.Fprintf(&r.b, "S:%d %x;", o, d)
}

func (r *recorder) Error(string) {
	r.end()
	r.b.WriteString("E;")
}

func parse(binary bool, chunks ...[]byte) string {
	r := &recorder{}
	p := NewParser(r)
	p.Binary = func() bool { return binary }
	for _, c := range chunks {
		p.Feed(c)
	}
	return r.b.String()
}

func TestParser(t *testing.T) {
	cases := []struct {
		name   string
		in     string
		binary bool
		want   string
	}{
		{"data", "ab", false, "D:6162"},
		{"IAC IAC is data 255", "a\xff\xffb", false, "D:61ff62"},
		{"CR LF becomes CR", "a\r\nb", false, "D:610d62"},
		{"CR NUL becomes CR", "a\r\x00b", false, "D:610d62"},
		{"bare CR kept", "a\rb", false, "D:610d62"},
		{"binary keeps CR LF", "a\r\nb\r\x00", true, "D:610d0a620d00"},
		{"commands", "\xff\xf1\xff\xf4\xff\xf6\xff\xf7\xff\xf8\xff\xf3", false, "C:NOP;C:IP;C:AYT;C:EC;C:EL;C:BRK;"},
		{"RFC 1184 commands", "\xff\xec\xff\xed\xff\xee\xff\xef", false, "C:EOF;C:SUSP;C:ABORT;C:EOR;"},
		{"negotiation", "\xff\xfb\x18\xff\xfe\x01", false, "N:WILL 24;N:DONT 1;"},
		{"subnegotiation with IAC IAC", "\xff\xfa\x1f\x00\xff\xff\x00\x18\xff\xf0", false, "S:31 00ff0018;"},
		{"data around sb", "x\xff\xfa\x18\x00VT\xff\xf0y", false, "D:78;S:24 005654;D:79"},
		{"IAC command inside SB ends it", "\xff\xfa\x18\x00A\xff\xf4z", false, "E;S:24 0041;C:IP;D:7a"},
		{"orphan IAC (urgent DM removed)", "a\xffbc", false, "D:61;E;D:6263"},
		{"CR across a command", "\r\xff\xf1\n", false, "D:0d;C:NOP;"},
	}
	for _, c := range cases {
		if got := parse(c.binary, []byte(c.in)); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestParserOversizedSub(t *testing.T) {
	in := append([]byte{IAC, SB, 24}, bytes.Repeat([]byte{'a'}, MaxSub+10)...)
	in = append(in, IAC, SE, 'z')
	if got := parse(false, in); got != "E;D:7a" {
		t.Errorf("got %q", got)
	}
}

// FuzzParser checks that the parser never panics, and that its events do
// not depend on how the stream is split into reads.
func FuzzParser(f *testing.F) {
	f.Add([]byte("\xff\xfa\x1f\x00\xff\xff\x00\x18\xff\xf0abc\r\n\xff\xfb\x01"), uint(3), false)
	f.Add([]byte("\r\x00\r\n\xff\xff\xff\xf4\xff"), uint(1), false)
	f.Add([]byte("\xff\xfa\x27\x00\x00USER\x01x\xff\xf0"), uint(7), true)
	f.Fuzz(func(t *testing.T, in []byte, cut uint, binary bool) {
		whole := parse(binary, in)
		k := int(cut % uint(len(in)+1))
		split := parse(binary, in[:k], in[k:])
		bytewise := make([][]byte, len(in))
		for i := range in {
			bytewise[i] = in[i : i+1]
		}
		one := parse(binary, bytewise...)
		// Data may be delivered in more pieces when split; the recorder
		// merges adjacent data, so the texts must be equal.
		if whole != split || whole != one {
			t.Fatalf("split at %d changes events:\n%q\n%q\n%q", k, whole, split, one)
		}
	})
}
