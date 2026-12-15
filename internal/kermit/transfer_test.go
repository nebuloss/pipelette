package kermit

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"testing"
	"time"
)

// end is one end of an in-memory line with read deadlines. filter, if
// set, sees each write and returns what goes on the line (nil: lost).
type end struct {
	in      chan []byte
	out     chan []byte
	pending []byte
	mu      sync.Mutex
	dl      time.Time
	filter  func([]byte) []byte
}

func line() (*end, *end) {
	a, b := make(chan []byte, 4096), make(chan []byte, 4096)
	return &end{in: a, out: b}, &end{in: b, out: a}
}

func (e *end) SetReadDeadline(t time.Time) error {
	e.mu.Lock()
	e.dl = t
	e.mu.Unlock()
	return nil
}

func (e *end) Read(p []byte) (int, error) {
	if len(e.pending) == 0 {
		e.mu.Lock()
		dl := e.dl
		e.mu.Unlock()
		var timer <-chan time.Time
		if !dl.IsZero() {
			t := time.NewTimer(time.Until(dl))
			defer t.Stop()
			timer = t.C
		}
		select {
		case b, ok := <-e.in:
			if !ok {
				return 0, io.EOF
			}
			e.pending = b
		case <-timer:
			return 0, os.ErrDeadlineExceeded
		}
	}
	n := copy(p, e.pending)
	e.pending = e.pending[n:]
	return n, nil
}

func (e *end) Write(p []byte) (int, error) {
	b := bytes.Clone(p)
	if e.filter != nil {
		if b = e.filter(b); b == nil {
			return len(p), nil
		}
	}
	e.out <- b
	return len(p), nil
}

// memSink keeps files in a map.
type memSink struct {
	mu    sync.Mutex
	files map[string][]byte
	room  int64
	mods  map[string]time.Time
}

func newSink() *memSink {
	return &memSink{files: map[string][]byte{}, mods: map[string]time.Time{}, room: 1 << 30}
}

func (m *memSink) Create(name string) (string, error) {
	if name == "refused" {
		return "", errors.New("refused: no such directory")
	}
	return "/" + name, nil
}
func (m *memSink) Room() int64 { return m.room }
func (m *memSink) Store(name string, data []byte, mod time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.files[name] = bytes.Clone(data)
	m.mods[name] = mod
	return nil
}

func src(name string, data []byte) Source {
	return Source{Name: name, Size: int64(len(data)), ModTime: time.Date(2024, 1, 2, 3, 4, 5, 0, time.Local),
		ReadAt: func(p []byte, off int64) (int, error) {
			if off >= int64(len(data)) {
				return 0, io.EOF
			}
			n := copy(p, data[off:])
			if off+int64(n) == int64(len(data)) {
				return n, io.EOF
			}
			return n, nil
		}}
}

func allBytes(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i)
	}
	// Runs, for repeat counts.
	return append(b, bytes.Repeat([]byte{0, 0xff, '#'}, 300)...)
}

func fast() Config {
	return Config{Timeout: 100 * time.Millisecond, Quiet: 20 * time.Millisecond}
}

// transfer runs Send on one end and Receive on the other.
func transfer(t *testing.T, scfg, rcfg Config, files []Source, sink *memSink, setup func(s, r *end)) (Result, Result) {
	t.Helper()
	se, re := line()
	if setup != nil {
		setup(se, re)
	}
	var rres Result
	done := make(chan struct{})
	go func() { rres = Receive(re, rcfg, sink); close(done) }()
	sres := Send(se, scfg, files)
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("receiver did not end")
	}
	return sres, rres
}

func TestTransferBothConfigs(t *testing.T) {
	data := allBytes(256)
	big := bytes.Repeat(allBytes(256), 40) // ~ 46 KB: many long packets
	for _, check := range []int{1, 2, 3} {
		t.Run(fmt.Sprint("check", check), func(t *testing.T) {
			sink := newSink()
			cfg := fast()
			cfg.BlockCheck = check
			sres, rres := transfer(t, cfg, fast(), []Source{src("all", data), src("big", big), src("empty", nil)}, sink, nil)
			if sres.Err != nil || rres.Err != nil {
				t.Fatalf("send %v, receive %v", sres.Err, rres.Err)
			}
			if !bytes.Equal(sink.files["/all"], data) || !bytes.Equal(sink.files["/big"], big) {
				t.Error("content differs")
			}
			if f, ok := sink.files["/empty"]; !ok || len(f) != 0 {
				t.Error("empty file")
			}
			if sres.OK() != 3 || rres.OK() != 3 || sres.Bytes() != int64(len(data)+len(big)) {
				t.Errorf("results %+v %+v", sres, rres)
			}
			if m := sink.mods["/all"]; m.Year() != 2024 || m.Second() != 5 {
				t.Errorf("date %v", m)
			}
		})
	}
}

// Packets lost and damaged on the way: NAKs, timeouts, retransmissions
// and duplicates still give the file whole.
func TestTransferNoisyLine(t *testing.T) {
	data := bytes.Repeat(allBytes(256), 100)
	sink := newSink()
	var n int
	var mu sync.Mutex
	noisy := func(b []byte) []byte {
		mu.Lock()
		defer mu.Unlock()
		n++
		if n > 40 {
			// The end clean: a lost last ACK is the one loss Kermit
			// cannot recover from (the receiver is gone).
			return b
		}
		switch n % 7 {
		case 3:
			return nil // lost
		case 5:
			if len(b) > 4 {
				b[len(b)/2] ^= 0x01 // damaged
			}
		case 6:
			return append(bytes.Clone(b), b...) // duplicated
		}
		return b
	}
	sres, rres := transfer(t, fast(), fast(), []Source{src("noisy", data)}, sink, func(s, r *end) {
		s.filter = noisy
		r.filter = noisy
	})
	if sres.Err != nil || rres.Err != nil {
		t.Fatalf("send %v, receive %v", sres.Err, rres.Err)
	}
	if !bytes.Equal(sink.files["/noisy"], data) {
		t.Error("content differs")
	}
}

// A receiver that declines long packets, repeat counts and attributes,
// and asks for 8th-bit prefixing, as a 7-bit line needs.
func TestTransferSevenBit(t *testing.T) {
	data := allBytes(256)
	se, re := line()
	go func() {
		// Scripted receiver.
		l := newLink(re, &Config{Timeout: time.Second})
		p, err := l.read(time.Now().Add(5*time.Second), 1)
		if err != nil || p.typ != 'S' {
			t.Errorf("S: %v %+v", err, p)
			return
		}
		me := sinit{maxl: 60, time: 5, eol: '\r', qctl: '#', qbin: '&', chkt: '1', rept: ' ', windo: 1}
		l.send(0, 'Y', me.encode(), 1)
		a := negotiate(me, parseInit(p.data))
		var got []byte
		for seq := 1; ; seq++ {
			p, err := l.read(time.Now().Add(5*time.Second), 1)
			if err != nil {
				t.Errorf("read: %v", err)
				return
			}
			for _, c := range p.data {
				if c > 126 {
					t.Errorf("8-bit character %#x on a 7-bit line", c)
				}
			}
			if 2+len(p.data)+1 > 60 {
				t.Errorf("packet of %d data characters", len(p.data))
			}
			if p.typ == 'A' {
				t.Error("attributes sent though declined")
			}
			if p.typ == 'D' {
				got, _ = a.recv.decode(got, p.data)
			}
			l.send(p.seq, 'Y', nil, 1)
			if p.typ == 'B' {
				break
			}
		}
		if !bytes.Equal(got, data) {
			t.Error("content differs")
		}
	}()
	res := Send(se, fast(), []Source{src("x", data)})
	if res.Err != nil {
		t.Fatal(res.Err)
	}
}

// Ctrl-C twice from the other side cancels; so does an E packet.
func TestReceiveCancelled(t *testing.T) {
	se, re := line()
	done := make(chan Result)
	go func() { done <- Receive(re, fast(), newSink()) }()
	se.Write([]byte("junk\x03\x03"))
	if res := <-done; !errors.Is(res.Err, ErrCancelled) {
		t.Errorf("got %v", res.Err)
	}

	se, re = line()
	go func() { done <- Receive(re, fast(), newSink()) }()
	l := newLink(se, &Config{})
	l.send(0, 'E', []byte("Disk full"), 1)
	res := <-done
	var rerr *RemoteError
	if !errors.As(res.Err, &rerr) || rerr.Msg != "Disk full" {
		t.Errorf("got %v", res.Err)
	}
}

// The other Kermit cancels in the middle of a file.
func TestSendCancelledMidFile(t *testing.T) {
	se, re := line()
	go func() {
		l := newLink(re, &Config{})
		for {
			p, err := l.read(time.Now().Add(5*time.Second), 1)
			if err != nil {
				return
			}
			if p.typ == 'D' {
				re.Write([]byte("\x03\x03"))
				return
			}
			if p.typ == 'S' {
				l.send(p.seq, 'Y', sinit{maxl: 94, qctl: '#', qbin: 'N', chkt: '1', rept: ' '}.encode(), 1)
			} else {
				l.send(p.seq, 'Y', nil, 1)
			}
		}
	}()
	res := Send(se, fast(), []Source{src("x", bytes.Repeat([]byte("x"), 10000))})
	if !errors.Is(res.Err, ErrCancelled) {
		t.Errorf("got %v", res.Err)
	}
}

// Nobody answers: retries, then a timeout; the E packet goes out.
func TestTimeout(t *testing.T) {
	se, re := line()
	cfg := fast()
	cfg.Retries = 2
	start := time.Now()
	res := Send(se, cfg, []Source{src("x", []byte("x"))})
	if !errors.Is(res.Err, ErrTimeout) {
		t.Fatalf("send: %v", res.Err)
	}
	if d := time.Since(start); d < 250*time.Millisecond || d > 3*time.Second {
		t.Errorf("gave up after %v", d)
	}
	// S three times (the first and two retries), then E.
	var got []byte
	for len(re.in) > 0 {
		got = append(got, <-re.in...)
	}
	if bytes.Count(got, []byte(" S")) != 3 || !bytes.Contains(got, []byte("Too many retries")) {
		t.Errorf("sent %q", got)
	}

	res = Receive(re, cfg, newSink())
	if !errors.Is(res.Err, ErrTimeout) {
		t.Fatalf("receive: %v", res.Err)
	}
}

// The receiver refuses a file too large for the room left, by its
// length attribute, and a file it cannot create (E packet).
func TestReceiveRefusals(t *testing.T) {
	sink := newSink()
	sink.room = 100
	sres, rres := transfer(t, fast(), fast(), []Source{src("big", make([]byte, 1000)), src("ok", []byte("fits"))}, sink, nil)
	if sres.Err != nil || rres.Err != nil {
		t.Fatalf("send %v, receive %v", sres.Err, rres.Err)
	}
	if _, ok := sink.files["/big"]; ok || string(sink.files["/ok"]) != "fits" {
		t.Errorf("files %v", sink.files)
	}
	if !errors.Is(sres.Files[0].Err, errRefused) || !errors.Is(rres.Files[0].Err, errNoRoom) {
		t.Errorf("results %+v / %+v", sres.Files, rres.Files)
	}

	sink = newSink()
	sres, rres = transfer(t, fast(), fast(), []Source{src("refused", []byte("x"))}, sink, nil)
	var rerr *RemoteError
	if !errors.As(sres.Err, &rerr) || rerr.Msg != "refused: no such directory" || rres.Err == nil {
		t.Errorf("send %v, receive %v", sres.Err, rres.Err)
	}
}

// Without attributes the quota is found while the data arrives: the
// receiver asks the sender to stop the file (X in the ACK).
func TestReceiveStopsFileOverQuota(t *testing.T) {
	sink := newSink()
	sink.room = 3000
	se, re := line()
	done := make(chan Result)
	go func() { done <- Receive(re, fast(), sink) }()
	// The sender's Send-Init without attribute capability.
	l := newLink(se, &Config{})
	exch := func(seq int, typ byte, data []byte) packet {
		t.Helper()
		l.send(seq, typ, data, 1)
		p, err := l.read(time.Now().Add(5*time.Second), 1)
		if err != nil || p.typ != 'Y' || p.seq != seq {
			t.Fatalf("%c %d: %v %+v", typ, seq, err, p)
		}
		return p
	}
	exch(0, 'S', sinit{maxl: 94, qctl: '#', qbin: 'N', chkt: '1', rept: ' '}.encode())
	exch(1, 'F', []byte("big"))
	seq := 2
	stopped := false
	for range 100 {
		p := exch(seq, 'D', bytes.Repeat([]byte("x"), 80))
		seq++
		if string(p.data) == "X" {
			stopped = true
			break
		}
	}
	if !stopped {
		t.Fatal("no X")
	}
	exch(seq, 'Z', []byte("D"))
	exch(seq+1, 'B', nil)
	res := <-done
	if res.Err != nil || len(res.Files) != 1 || !errors.Is(res.Files[0].Err, errNoRoom) {
		t.Errorf("%+v", res)
	}
}
