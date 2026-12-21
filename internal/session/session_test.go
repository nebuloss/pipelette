package session

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/ldisc"
	"github.com/nebuloss/pipelette/internal/termio"
)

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

func TestReadLineAndEcho(t *testing.T) {
	out := &syncBuf{}
	s := New(Params{Protocol: "test", Output: out})
	go s.Input([]byte("hello\r"))
	line, err := s.ReadLine()
	if err != nil || line != "hello" {
		t.Fatalf("%q %v", line, err)
	}
	if out.String() != "hello\r\n" {
		t.Errorf("echo %q", out.String())
	}
}

func TestSignalBecomesEventAndInterrupt(t *testing.T) {
	s := New(Params{Protocol: "test"})
	s.Input([]byte{0x03})
	if _, err := s.ReadLine(); !errors.Is(err, ldisc.ErrInterrupted) {
		t.Errorf("ReadLine: %v", err)
	}
	select {
	case e := <-s.Events():
		if e.Kind != EventSignal || e.Name != "INT" {
			t.Errorf("event %+v", e)
		}
	case <-time.After(time.Second):
		t.Fatal("no event")
	}
}

func TestSettersPostEvents(t *testing.T) {
	s := New(Params{Protocol: "test", Term: "vt100"})
	s.SetTerm("vt100") // unchanged: no event
	s.SetTerm("vt220")
	s.SetSize(Size{Cols: 132, Rows: 24})
	s.SetSize(Size{Cols: 0, Rows: 24}) // ignored
	s.SetEnv("LANG", "C.UTF-8")
	s.Break()
	want := []EventKind{EventTerm, EventResize, EventEnv, EventBreak}
	for _, k := range want {
		e := <-s.Events()
		if e.Kind != k {
			t.Errorf("got %v want %v", e.Kind, k)
		}
	}
	if s.Size().Cols != 132 || s.Term() != "vt220" || s.Env()["LANG"] != "C.UTF-8" {
		t.Error("state not recorded")
	}
	s.SetFact("b", "2")
	s.SetFact("a", "1")
	if f := s.Facts(); len(f) != 2 || f[0].Key != "a" {
		t.Errorf("facts %v", f)
	}
}

func TestEventsNeverBlock(t *testing.T) {
	s := New(Params{Protocol: "test"})
	for i := 0; i < 200; i++ {
		s.Break()
	}
	if s.DroppedEvents() == 0 {
		t.Error("expected dropped events")
	}
}

func TestCloseEndsRead(t *testing.T) {
	s := New(Params{Protocol: "test"})
	go func() {
		time.Sleep(10 * time.Millisecond)
		s.Close("test")
	}()
	if _, err := s.ReadLine(); err != io.EOF {
		t.Errorf("got %v", err)
	}
	<-s.Done()
	s.Close("twice is fine")
}

type records struct{}

func (records) ReadRecord(context.Context) ([]byte, error) { return nil, io.EOF }
func (records) WriteRecord([]byte) error                   { return nil }
func (records) Wire() termio.Wire                          { return termio.Wire{Type: "IBM-3278-2"} }

// A stream session has no record channel; a block terminal's wire gives
// it one.
func TestChannel(t *testing.T) {
	s := New(Params{})
	if s.Channel() != nil {
		t.Fatal("a channel on a new session")
	}
	s.SetChannel(records{})
	if c := s.Channel(); c == nil || c.Wire().Type != "IBM-3278-2" {
		t.Errorf("channel %v", c)
	}
}
