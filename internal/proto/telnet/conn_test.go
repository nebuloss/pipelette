package telnet

import (
	"io"
	"net"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/session"
)

// newTestConn is a Conn on one end of a pipe whose other end is drained.
func newTestConn(t *testing.T) (*Conn, *session.Session) {
	t.Helper()
	a, b := net.Pipe()
	t.Cleanup(func() { a.Close(); b.Close() })
	go io.Copy(io.Discard, b)
	c := newConn(a, nil)
	s := session.New(session.Params{Protocol: "telnet", Output: c.w})
	c.attach(s)
	return c, s
}

func TestBreakIsASessionEvent(t *testing.T) {
	c, s := newTestConn(t)
	events{c}.Command(BRK)
	select {
	case e := <-s.Events():
		if e.Kind != session.EventBreak {
			t.Errorf("event %v", e.Kind)
		}
	case <-time.After(time.Second):
		t.Fatal("no break event")
	}
}

func TestAbortOutputUntilIdle(t *testing.T) {
	c, s := newTestConn(t)
	events{c}.Command(AO)
	if !s.LD().Discarding() {
		t.Fatal("AO did not discard output")
	}
	c.idle()
	if s.LD().Discarding() {
		t.Error("output still discarded once the program waits for input")
	}
}

func TestInterruptProcess(t *testing.T) {
	c, s := newTestConn(t)
	events{c}.Command(IP)
	select {
	case e := <-s.Events():
		if e.Kind != session.EventSignal || e.Name != "INT" {
			t.Errorf("event %+v", e)
		}
	case <-time.After(time.Second):
		t.Fatal("no signal event")
	}
}
