package termio

import (
	"bytes"
	"context"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/ldisc"
)

// The movements of FWRITE's table 4-10, as freevt3k's ProcessCCTL and
// MPE's table give them for a terminal.
func TestCarriageControl(t *testing.T) {
	for _, tc := range []struct {
		cc   CarriageControl
		want string
	}{
		{Single, "\r\n"},
		{0, "\r\n"},
		{0o104, "\r\n"},
		{0o377, "\r\n"},
		{NoSpace, "\r"},
		{Double, "\r\n\n"},
		{Triple, "\r\n\n\n"},
		{Page, "\r\f"},
		{TopOfForm, "\r\f"},
		{Prompt, ""},
		{Skip(0), "\r"},
		{Skip(1), "\r\n"},
		{Skip(3), "\r\n\n\n"},
		{Skip(99), "\r" + string(bytes.Repeat([]byte{'\n'}, 63))},
		{0o100, ""},
		{0o103, ""},
	} {
		if got := string(tc.cc.Movement()); got != tc.want {
			t.Errorf("%v: %q, want %q", tc.cc, got, tc.want)
		}
	}
	if got := string(Double.Frame([]byte("x"))); got != "x\r\n\n" {
		t.Errorf("postspace: %q", got)
	}
	if got := string((Double | Pre).Frame([]byte("x"))); got != "\r\n\nx" {
		t.Errorf("prespace: %q", got)
	}
	if (Double|Pre).Code() != 0o60 || !(Double | Pre).Prespace() || Double.Prespace() {
		t.Error("code or prespace flag")
	}
	if Skip(-1) != Skip(0) || Skip(2).Code() != 0o202 {
		t.Error("skip codes")
	}
}

func TestLimit(t *testing.T) {
	for _, tc := range []struct{ max, want int }{{0, DefaultMax}, {-3, DefaultMax}, {5, 5}, {MaxRecord + 1, MaxRecord}} {
		if got := (ReadOpts{Max: tc.max}).Limit(); got != tc.want {
			t.Errorf("Limit(%d) = %d", tc.max, got)
		}
	}
	for r := ReasonCR; r <= ReasonEOF; r++ {
		if strings.HasPrefix(r.String(), "reason(") {
			t.Errorf("reason %d has no name", r)
		}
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

func (b *syncBuf) take() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.b.String()
	b.b.Reset()
	return s
}

func newStream() (*Stream, *syncBuf) {
	out := &syncBuf{}
	ld := ldisc.New(out, ldisc.Sane(), nil)
	return &Stream{LD: ld, Out: out}, out
}

// read runs a ReadRecord while input is typed.
func read(t *testing.T, st *Stream, o ReadOpts, input ...string) Record {
	t.Helper()
	type res struct {
		r   Record
		err error
	}
	ch := make(chan res, 1)
	go func() {
		r, err := st.ReadRecord(context.Background(), o)
		ch <- res{r, err}
	}()
	for _, in := range input {
		time.Sleep(5 * time.Millisecond)
		st.LD.Input([]byte(in))
	}
	select {
	case r := <-ch:
		if r.err != nil {
			t.Fatal(r.err)
		}
		return r.r
	case <-time.After(5 * time.Second):
		t.Fatal("ReadRecord did not end")
	}
	return Record{}
}

func TestStreamEditedLine(t *testing.T) {
	st, out := newStream()
	// DEL and BS erase, ^U and ^X kill, CR ends; the CR LF's LF is the
	// same Enter, not the next line.
	r := read(t, st, ReadOpts{Echo: true, Edited: true}, "abx\x7fc", "zz\x15", "q\x18", "hel", "lo\x08\x08p\r\n")
	if string(r.Data) != "help" || r.Reason != ReasonCR {
		t.Errorf("record %q %v", r.Data, r.Reason)
	}
	if got := out.take(); got != "abx\b \bczz!!!\r\nq!!!\r\nhello\b \b\b \bp\r\n" {
		t.Errorf("echo %q", got)
	}
	// The next read does not see the LF.
	r = read(t, st, ReadOpts{Echo: true, Edited: true}, "x\r")
	if string(r.Data) != "x" {
		t.Errorf("second record %q", r.Data)
	}
}

func TestStreamEchoOff(t *testing.T) {
	st, out := newStream()
	r := read(t, st, ReadOpts{Edited: true}, "secret\r")
	if string(r.Data) != "secret" || r.Reason != ReasonCR {
		t.Errorf("record %q %v", r.Data, r.Reason)
	}
	// Nothing echoed, but the terminal goes to the next line.
	if got := out.take(); got != "\r\n" {
		t.Errorf("echo %q", got)
	}
	// A client that echoes itself: the server never does.
	st.LD.SetServerEcho(false)
	read(t, st, ReadOpts{Echo: true, Edited: true}, "ab\r")
	if got := out.take(); got != "\r\n" {
		t.Errorf("server echoed for a client that echoes: %q", got)
	}
}

func TestStreamTerminatorCountTypeAhead(t *testing.T) {
	st, out := newStream()
	// The alternate terminator is data and ends the read without a new
	// line; what follows is typed ahead.
	r := read(t, st, ReadOpts{Echo: true, Edited: true, Terminator: ';'}, "ab;cd\r")
	if string(r.Data) != "ab;" || r.Reason != ReasonTerminator {
		t.Errorf("terminated %q %v", r.Data, r.Reason)
	}
	if got := out.take(); got != "ab;" {
		t.Errorf("echo %q", got)
	}
	r = read(t, st, ReadOpts{Echo: true, Edited: true})
	if string(r.Data) != "cd" || r.Reason != ReasonCR {
		t.Errorf("typed ahead %q %v", r.Data, r.Reason)
	}
	out.take()
	r = read(t, st, ReadOpts{Max: 3, Echo: true, Edited: true}, "abcdef\r")
	if string(r.Data) != "abc" || r.Reason != ReasonCount {
		t.Errorf("counted %q %v", r.Data, r.Reason)
	}
	// Unedited: the terminator replaces CR, BS is data.
	r = read(t, st, ReadOpts{Terminator: '!'}, "x\b\r!")
	if string(r.Data) != "def\rx\b\r" || r.Reason != ReasonCR {
		t.Errorf("unedited %q %v", r.Data, r.Reason)
	}
}

func TestStreamBinary(t *testing.T) {
	st, _ := newStream()
	r := read(t, st, ReadOpts{Max: 5, Binary: true}, "\r\x03\x08\x19", "zz")
	if string(r.Data) != "\r\x03\x08\x19z" || r.Reason != ReasonCount {
		t.Errorf("binary %q %v", r.Data, r.Reason)
	}
}

func TestStreamTimeoutBreakCancel(t *testing.T) {
	st, _ := newStream()
	start := time.Now()
	r := read(t, st, ReadOpts{Echo: true, Edited: true, Timeout: 100 * time.Millisecond}, "ab")
	if string(r.Data) != "ab" || r.Reason != ReasonTimeout || time.Since(start) < 100*time.Millisecond {
		t.Errorf("timeout %q %v after %v", r.Data, r.Reason, time.Since(start))
	}
	// The next read has no deadline left over.
	r = read(t, st, ReadOpts{Edited: true}, "x\r")
	if r.Reason != ReasonCR {
		t.Errorf("after a timeout: %v", r.Reason)
	}
	// ^C, and Break.
	r = read(t, st, ReadOpts{Edited: true, Echo: true}, "ab\x03")
	if r.Reason != ReasonBreak {
		t.Errorf("^C: %v", r.Reason)
	}
	done := make(chan Record, 1)
	go func() {
		r, _ := st.ReadRecord(context.Background(), ReadOpts{Edited: true})
		done <- r
	}()
	time.Sleep(20 * time.Millisecond)
	st.Break()
	select {
	case r := <-done:
		if r.Reason != ReasonBreak {
			t.Errorf("Break: %v", r.Reason)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Break did not end the read")
	}
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() {
		_, err := st.ReadRecord(ctx, ReadOpts{Edited: true})
		errc <- err
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	if err := <-errc; err != context.Canceled {
		t.Errorf("cancel: %v", err)
	}
	st.LD.Close()
	if _, err := st.ReadRecord(context.Background(), ReadOpts{}); err != io.EOF {
		t.Errorf("closed: %v", err)
	}
}

func TestStreamWriteRecord(t *testing.T) {
	st, out := newStream()
	st.WriteRecord([]byte(":"), Prompt)
	st.WriteRecord([]byte("line"), Single)
	st.WriteRecord([]byte("pre"), Double|Pre)
	if got := out.take(); got != ":line\r\n\r\n\npre" {
		t.Errorf("%q", got)
	}
}

// A block read on the stream: the host's DC1, the terminal's DC2, the
// host's ESC h ESC c DC1, the block up to RS (2392A table 6-3, type 3).
// A function key sends its string the same way. A key typed instead of
// DC2 refuses the read and goes to the next reader.
func TestStreamBlockRead(t *testing.T) {
	st, out := newStream()
	type res struct {
		r   Record
		err error
	}
	ch := make(chan res, 1)
	start := func(o ReadOpts) {
		go func() {
			r, err := st.ReadRecord(context.Background(), o)
			ch <- res{r, err}
		}()
	}
	waitOut := func(want string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		got := ""
		for time.Now().Before(deadline) {
			if got += out.take(); got == want {
				return
			}
			time.Sleep(2 * time.Millisecond)
		}
		t.Fatalf("host sent %q, want %q", got, want)
	}
	result := func() res {
		t.Helper()
		select {
		case r := <-ch:
			return r
		case <-time.After(5 * time.Second):
			t.Fatal("the block read did not end")
		}
		return res{}
	}

	start(ReadOpts{Block: true, Max: 4000})
	waitOut("\x11")
	st.LD.Input([]byte("\x12"))
	waitOut("\x1bh\x1bc\x11")
	st.LD.Input([]byte("JONES\x1d42  \x1d"))
	st.LD.Input([]byte("\x1e\r"))
	if r := result(); r.err != nil || r.r.Reason != ReasonTerminator || string(r.r.Data) != "JONES\x1d42  \x1d\x1e" {
		t.Fatalf("block read: %q %v %v", r.r.Data, r.r.Reason, r.err)
	}

	// The CR left after the terminator is dropped; f1 sends ESC p and
	// the terminator.
	start(ReadOpts{Block: true, Terminator: 0x1e})
	waitOut("\x11")
	st.LD.Input([]byte("\x12"))
	waitOut("\x1bh\x1bc\x11")
	st.LD.Input([]byte("\x1bp\x1e"))
	if r := result(); r.err != nil || string(r.r.Data) != "\x1bp\x1e" {
		t.Fatalf("function key: %q %v", r.r.Data, r.err)
	}

	// A character-mode terminal types keys: refused, and the keys reach
	// the next read.
	start(ReadOpts{Block: true})
	waitOut("\x11")
	st.LD.Input([]byte("ab"))
	if r := result(); r.err != ErrBlockRefused {
		t.Fatalf("refusal: %v %q", r.err, r.r.Data)
	}
	if r := read(t, st, ReadOpts{Edited: true}, "c\r"); string(r.Data) != "abc" {
		t.Errorf("after the refusal: %q", r.Data)
	}
	out.take() // the end of that record

	// Break while the terminal has not answered.
	start(ReadOpts{Block: true})
	waitOut("\x11")
	st.Break()
	if r := result(); r.err != nil || r.r.Reason != ReasonBreak {
		t.Errorf("break: %v %v", r.r.Reason, r.err)
	}
}
