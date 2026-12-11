package telnet

import (
	"bytes"
	"testing"
)

func TestWriterNVT(t *testing.T) {
	var b bytes.Buffer
	w := &writer{w: &b}
	w.Write([]byte("a\r\nb\rc\xffd\ne\r"))
	// The trailing CR waits for the next byte to know whether it needs
	// its NUL.
	if got := b.String(); got != "a\r\nb\r\x00c\xff\xffd\ne\r" {
		t.Fatalf("got %q", got)
	}
	w.Write([]byte("\nx\r"))
	w.Write([]byte("y"))
	if got := b.String()[13:]; got != "\nx\r\x00y" {
		t.Errorf("across writes: %q", got)
	}
	b.Reset()
	w.Write([]byte("p\r"))
	w.command([]byte{IAC, NOP})
	if got := b.String(); got != "p\r\x00\xff\xf1" {
		t.Errorf("CR before a command: %q", got)
	}
}

func TestWriterBinary(t *testing.T) {
	var b bytes.Buffer
	w := &writer{w: &b}
	w.Write([]byte("a\r"))
	w.setBinary(true)
	w.Write([]byte("\r\x00\xff\n"))
	if got := b.String(); got != "a\r\x00\r\x00\xff\xff\n" {
		t.Errorf("got %q", got)
	}
}
