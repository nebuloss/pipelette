package echo

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/session"
)

func TestDump(t *testing.T) {
	got := Dump([]byte("\x1b[A\x00 a\x7f"))
	want := "1b 5b 41 00 20 61 7f                             ^[ [ A ^@   a ^?\n"
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if n := strings.Count(Dump(make([]byte, 17)), "\n"); n != 2 {
		t.Errorf("17 bytes on %d lines", n)
	}
}

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

func TestHexModeQuits(t *testing.T) {
	out := &syncBuf{}
	s := session.New(session.Params{Protocol: "test", Output: out})
	done := make(chan error)
	go func() { done <- Backend{Options{Hex: true}}.Run(context.Background(), s) }()
	for !strings.Contains(out.String(), "quit.") {
		time.Sleep(time.Millisecond)
	}
	s.Input([]byte("\x03"))
	s.Input([]byte{4, 4, 4})
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("did not quit on three ^D")
	}
	if !strings.Contains(out.String(), "03") {
		t.Errorf("^C not dumped: %q", out.String())
	}
}
