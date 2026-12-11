package ldisc

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestSpecialInterrupt(t *testing.T) {
	l, out, sigs := newSane(t)
	l.Input([]byte("half"))
	l.Special(VINTR)
	if _, err := read(t, l); !errors.Is(err, ErrInterrupted) {
		t.Fatalf("want ErrInterrupted, got %v", err)
	}
	if len(*sigs) != 1 || (*sigs)[0] != SIGINT {
		t.Errorf("signals %v", *sigs)
	}
	if e := out.take(); e != "half^C" {
		t.Errorf("echo %q", e)
	}
	l.Input([]byte("next\r"))
	if got, _ := read(t, l); got != "next\n" {
		t.Errorf("line after IP kept old input: %q", got)
	}
}

func TestSpecialInterruptDisabledChar(t *testing.T) {
	l, out, sigs := newSane(t)
	m := l.Modes()
	m.CC[VINTR] = Disabled
	l.SetModes(m)
	l.Special(VINTR)
	if _, err := read(t, l); !errors.Is(err, ErrInterrupted) {
		t.Fatalf("want ErrInterrupted, got %v", err)
	}
	if len(*sigs) != 1 || out.take() != "" {
		t.Errorf("signals %v", *sigs)
	}
}

func TestSpecialWithoutISIGIsData(t *testing.T) {
	l, _, sigs := newSane(t)
	l.SetModes(MakeRaw(l.Modes()))
	l.Special(VINTR)
	l.Special(VERASE)
	if got, err := read(t, l); got != "\x03\x7f" || err != nil {
		t.Errorf("raw: %q %v", got, err)
	}
	if len(*sigs) != 0 {
		t.Errorf("signals %v", *sigs)
	}
}

func TestSpecialEraseAndKill(t *testing.T) {
	l, out, _ := newSane(t)
	l.Input([]byte("abc"))
	l.Special(VERASE)
	if e := out.take(); e != "abc\b \b" {
		t.Errorf("echo %q", e)
	}
	l.Input([]byte("d"))
	l.Special(VKILL)
	l.Input([]byte("xy\r"))
	if got, _ := read(t, l); got != "xy\n" {
		t.Errorf("line %q", got)
	}
	// Erase works even when VERASE is disabled: the client asked for
	// the function.
	m := l.Modes()
	m.CC[VERASE] = Disabled
	l.SetModes(m)
	l.Input([]byte("pq"))
	l.Special(VERASE)
	l.Input([]byte("\r"))
	if got, _ := read(t, l); got != "p\n" {
		t.Errorf("line %q", got)
	}
}

func TestSpecialEOF(t *testing.T) {
	l, _, _ := newSane(t)
	l.Special(VEOF)
	if _, err := read(t, l); err == nil {
		t.Fatal("want EOF")
	}
	l.Input([]byte("part"))
	l.Special(VEOF)
	if got, err := read(t, l); got != "part" || err != nil {
		t.Errorf("%q %v", got, err)
	}
}

func TestSetDiscard(t *testing.T) {
	l, out, _ := newSane(t)
	l.SetDiscard(true)
	if !l.Discarding() {
		t.Fatal("not discarding")
	}
	l.Write([]byte("dropped"))
	l.SetDiscard(false)
	l.Write([]byte("kept"))
	if got := out.take(); got != "kept" {
		t.Errorf("got %q", got)
	}
}

func TestOnIdle(t *testing.T) {
	l, _, _ := newSane(t)
	var calls atomic.Int32
	l.OnIdle(func() { calls.Add(1) })
	// Queued input: no wait, no call.
	l.Input([]byte("a\r"))
	read(t, l)
	if n := calls.Load(); n != 0 {
		t.Errorf("called %d times with input queued", n)
	}
	done := make(chan string)
	go func() { s, _ := read(t, l); done <- s }()
	deadline := time.Now().Add(2 * time.Second)
	for calls.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	l.Input([]byte("b\r"))
	if got := <-done; got != "b\n" {
		t.Errorf("read %q", got)
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("called %d times, want 1", n)
	}
	// The hook may feed input itself; Read then returns it.
	l.OnIdle(func() { l.Input([]byte("c\r")) })
	if got, _ := read(t, l); got != "c\n" {
		t.Errorf("read %q", got)
	}
}

func TestWaiting(t *testing.T) {
	l, _, _ := newSane(t)
	if l.Waiting() {
		t.Fatal("waiting without a reader")
	}
	seen := make(chan bool, 1)
	l.OnIdle(func() { seen <- true })
	done := make(chan struct{})
	go func() { read(t, l); close(done) }()
	<-seen
	deadline := time.Now().Add(2 * time.Second)
	for !l.Waiting() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !l.Waiting() {
		t.Fatal("a blocked Read is not waiting")
	}
	l.Input([]byte("x\r"))
	<-done
	if l.Waiting() {
		t.Error("still waiting after Read returned")
	}
}
