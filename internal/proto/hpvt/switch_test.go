package hpvt

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"net"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/termio"
)

// The switch from character mode to record mode and back, on a conn
// without a server: the test is the client.
type switchClient struct {
	t    *testing.T
	nc   net.Conn
	msgs chan msg
}

func newSwitch(t *testing.T) (*conn, *session.Session, *switchClient) {
	host, client := net.Pipe()
	c := newConn(host, nil)
	s := session.New(session.Params{Protocol: "hpvt", Output: c.writer(), Driver: c})
	c.setupReads(false)
	c.attach(s)
	go c.read()
	sc := &switchClient{t: t, nc: client, msgs: make(chan msg, 64)}
	go func() {
		r := bufio.NewReader(client)
		for {
			m, err := readMessage(r)
			if err != nil {
				close(sc.msgs)
				return
			}
			sc.msgs <- m
		}
	}()
	t.Cleanup(func() { client.Close(); host.Close(); s.Close("test") })
	return c, s, sc
}

// next returns the next message of class cls and type typ, collecting
// the writes passed on the way.
func (sc *switchClient) next(cls, typ byte, screen *bytes.Buffer) msg {
	sc.t.Helper()
	for {
		select {
		case m, ok := <-sc.msgs:
			if !ok {
				sc.t.Fatal("host closed")
			}
			if m.cls == clsIOReq && m.typ == typWrite && screen != nil {
				screen.Write(m.body[10:])
			}
			if m.cls == cls && m.typ == typ {
				return m
			}
		case <-time.After(5 * time.Second):
			sc.t.Fatalf("no message %d/%d", cls, typ)
		}
	}
}

func (sc *switchClient) complete(id uint16, data string) {
	b := []byte{0, 0, 2, 3, 0, 0, byte(id >> 8), byte(id), 0x80, 0, 0x80, 0, 0, byte(len(data))}
	b = append(b, data...)
	binary.BigEndian.PutUint16(b, uint16(len(b)))
	if _, err := sc.nc.Write(b); err != nil {
		sc.t.Fatal(err)
	}
}

func TestModeSwitch(t *testing.T) {
	_, s, sc := newSwitch(t)
	// A stream reader: character reads of count 1.
	line := make(chan string, 1)
	go func() {
		b := make([]byte, 64)
		n, _ := s.Read(b)
		line <- string(b[:n])
	}()
	var screen bytes.Buffer
	a := sc.next(clsIOReq, typRead, nil)
	if a.u16(10) != 1 || a.u16(8) != readNoCRLF {
		t.Fatalf("character read: flags %#x count %d", a.u16(8), a.u16(10))
	}
	sc.complete(a.id, "o")
	b := sc.next(clsIOReq, typRead, &screen)
	sc.complete(b.id, "k")
	c := sc.next(clsIOReq, typRead, &screen)
	sc.complete(c.id, "") // Return
	d := sc.next(clsIOReq, typRead, &screen)
	if got := <-line; got != "ok\n" {
		t.Errorf("stream line %q", got)
	}
	// A key typed before the backend turns to records: the line
	// discipline echoed it; it starts the record.
	sc.complete(d.id, "z")
	e := sc.next(clsIOReq, typRead, &screen)

	type result struct {
		rec termio.Record
		err error
	}
	got := make(chan result, 1)
	go func() {
		time.Sleep(50 * time.Millisecond) // the "z" is in the line discipline
		r, err := s.ReadRecord(context.Background(), termio.ReadOpts{Max: 20, Echo: true, Edited: true})
		got <- result{r, err}
	}()
	drv := sc.next(clsTermReq, typDriverCtl, &screen)
	if drv.body[2] != echoOn || drv.body[3] != editEdited {
		t.Errorf("driver for the record read: % x", drv.body)
	}
	sc.nc.Write(drv.reply([]byte{0x80, 0, 0x80, 0}).encode())
	f := sc.next(clsIOReq, typRead, &screen)
	if f.u16(8) != readTypeAhead || f.u16(10) != 19 {
		t.Errorf("record read: flags %#x count %d", f.u16(8), f.u16(10))
	}
	// The character read e completes late, before the client saw f:
	// typed ahead into the record, once.
	sc.complete(e.id, "y")
	sc.complete(f.id, "xw")
	r := <-got
	if r.err != nil || string(r.rec.Data) != "zyxw" || r.rec.Reason != termio.ReasonCR {
		t.Errorf("record %q %v %v", r.rec.Data, r.rec.Reason, r.err)
	}
	if !bytes.Contains(screen.Bytes(), []byte("ok\r\nz")) {
		t.Errorf("screen %q", screen.Bytes())
	}

	// Back to character mode: the stream reader gets a count-1 read
	// again, with the character driver.
	go func() {
		b := make([]byte, 64)
		n, _ := s.Read(b)
		line <- string(b[:n])
	}()
	drv = sc.next(clsTermReq, typDriverCtl, nil)
	if drv.body[2] != echoOff || drv.body[3] != editUnedited {
		t.Errorf("driver back to character mode: % x", drv.body)
	}
	g := sc.next(clsIOReq, typRead, nil)
	if g.u16(10) != 1 {
		t.Errorf("character read count %d", g.u16(10))
	}
	sc.complete(g.id, "")
	if l := <-line; l != "\n" {
		t.Errorf("line %q", l)
	}
}

// Break ends a record read and does not signal the line discipline.
func TestBreakEndsRecordRead(t *testing.T) {
	c, s, sc := newSwitch(t)
	got := make(chan termio.Record, 1)
	go func() {
		r, _ := s.ReadRecord(context.Background(), termio.ReadOpts{Max: 20, Echo: true, Edited: true})
		got <- r
	}()
	f := sc.next(clsIOReq, typRead, nil)
	// A stale completion of nothing pending: ignored as typed ahead.
	_ = f
	c.brk(msg{cls: clsApplReq, typ: 0, body: []byte{0, 1}})
	select {
	case r := <-got:
		if r.Reason != termio.ReasonBreak {
			t.Errorf("reason %v", r.Reason)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("break did not end the read")
	}
	// A late completion of the broken read: typed ahead for the next.
	sc.complete(f.id, "late")
	time.Sleep(50 * time.Millisecond)
	r, err := s.ReadRecord(context.Background(), termio.ReadOpts{Max: 20, Echo: true, Edited: true})
	if err != nil || string(r.Data) != "late" || r.Reason != termio.ReasonCR {
		t.Errorf("typed ahead: %q %v %v", r.Data, r.Reason, err)
	}
}
