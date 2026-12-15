package hpvt

import (
	"bytes"
	"context"
	"io"
	"sync"
	"time"

	"github.com/nebuloss/pipelette/internal/termio"
)

// The host keeps at most one read with the client, in one of two modes
// (CONFORMANCE.md, "Character mode and record mode"):
//
//   - character mode, for a backend that reads the session as a stream
//     (the shell, the menu, the getty login): a read of count 1,
//     unedited, re-armed as soon as it completes; each key is fed to the
//     line discipline. It is first asked for when the line discipline's
//     reader waits (ldisc OnIdle), so a session that only reads records
//     never sends one.
//   - record mode, for termio.ReadRecord (the MPE interpreter): one
//     read request with the asked count, echo, edit mode, terminator
//     and timeout; its completion is the record. Nothing is re-armed:
//     the next read is the backend's.
//
// A new read replaces the pending one in both clients. A completion
// whose id is not the pending read's was sent before the client saw the
// new request: its keys are typed ahead and are neither lost nor
// duplicated (prefixed to the record read in progress, fed to the line
// discipline in character mode, kept for the next read otherwise).

const (
	kindChar = iota + 1
	kindRecord
)

// maxCounts bounds the remembered read counts of replaced reads.
const maxCounts = 16

// driverState is what the host last asked of the client's driver.
type driverState struct {
	echo, edit byte
	binary     bool
	term       byte // byte 14: the unedited terminator, or the edited reads' alternate one
}

// recordWait is a ReadRecord waiting for its completion.
type recordWait struct {
	o      termio.ReadOpts
	max    int
	prefix []byte // keys typed ahead, before the client saw the read
	ch     chan termio.Record
}

// reads is the conn's read state, under its own lock.
type reads struct {
	mu         sync.Mutex
	pending    uint16         // the read the client holds; 0: none
	kind       int            // its kind
	counts     map[uint16]int // the count of each read not completed
	charMode   bool           // the line discipline is the reader
	waiter     *recordWait
	ahead      []byte // typed ahead, for the next reader
	drv        driverState
	clientEcho bool
}

// setupReads records the driver state the negotiation left.
func (c *conn) setupReads(clientEcho bool) {
	r := &c.reads
	r.clientEcho = clientEcho
	r.drv = charDriver(clientEcho)
}

func charDriver(clientEcho bool) driverState {
	d := driverState{echo: echoOff, edit: editUnedited, term: '\r'}
	if clientEcho {
		d.echo = echoOn
	}
	return d
}

func recordDriver(o termio.ReadOpts, cur driverState) driverState {
	d := driverState{echo: echoOff, edit: editUnedited, binary: o.Binary, term: '\r'}
	if o.Echo {
		d.echo = echoOn
	}
	switch {
	case o.Binary:
		// Edit mode and terminator do not matter in a binary read.
		d.edit, d.term = cur.edit, cur.term
	case o.Edited:
		d.edit, d.term = editEdited, o.Terminator
	case o.Terminator != 0:
		d.term = o.Terminator
	}
	return d
}

// setDriver sends the driver control requests that take the client
// from r.drv to want (r.mu held).
func (c *conn) setDriver(want driverState) error {
	r := &c.reads
	cur := r.drv
	if cur == want {
		return nil
	}
	if cur.binary && !want.binary {
		if err := c.send(driverRequest(c.nextID(), driverEditMode, 0, editNoBinary, 0)); err != nil {
			return err
		}
		cur.binary = false
	}
	if want.binary {
		mask, edit := uint16(driverEcho), byte(0)
		if !cur.binary {
			mask |= driverEditMode
			edit = editBinary
		}
		if err := c.send(driverRequest(c.nextID(), mask, want.echo, edit, 0)); err != nil {
			return err
		}
	} else if cur != want {
		// All three together: freevt3k takes the unedited terminator
		// only with the edit mode.
		if err := c.send(driverRequest(c.nextID(), driverEcho|driverEditMode|driverTermChar, want.echo, want.edit, want.term)); err != nil {
			return err
		}
	}
	r.drv = want
	return nil
}

// sendRead sends a read request and makes it the pending one (r.mu
// held).
func (c *conn) sendRead(kind int, flags uint16, count int, timeout uint16) error {
	r := &c.reads
	id := c.nextID()
	if err := c.send(readRequestFull(id, flags, uint16(count), timeout)); err != nil {
		return err
	}
	if len(r.counts) >= maxCounts {
		clear(r.counts)
	}
	r.pending, r.kind = id, kind
	r.counts[id] = count
	return nil
}

// armChar makes sure a character-mode read is pending, unless a record
// read is in progress. It is the line discipline's idle hook.
func (c *conn) armChar() {
	r := &c.reads
	r.mu.Lock()
	if r.waiter != nil {
		r.mu.Unlock()
		return
	}
	r.charMode = true
	ahead := r.ahead
	r.ahead = nil
	if r.pending == 0 || r.kind != kindChar {
		if c.setDriver(charDriver(r.clientEcho)) == nil {
			c.sendRead(kindChar, readNoCRLF, 1, 0)
		}
	}
	r.mu.Unlock()
	if len(ahead) > 0 {
		c.s.Input(ahead)
	}
}

// breakReads ends the reads on a break and reports whether the host was
// in character mode. A record read in progress ends with ReasonBreak.
func (c *conn) breakReads() bool {
	r := &c.reads
	r.mu.Lock()
	defer r.mu.Unlock()
	// freevt3k ends its read with the break; TTerm's, if it completes
	// later, is typed ahead.
	r.pending = 0
	if w := r.waiter; w != nil {
		r.waiter = nil
		w.ch <- termio.Record{Data: w.prefix, Reason: termio.ReasonBreak}
		return false
	}
	return r.charMode
}

// typed is what the user typed for a read that is no longer awaited:
// the data, and the CR that ended it when it was not ended by count.
func typed(rc completion, count int) []byte {
	if rc.reason&(reasonAborted|reasonTimeout) != 0 {
		return rc.data
	}
	if len(rc.data) < count && rc.reason&reasonBreakRead == 0 {
		return append(append([]byte(nil), rc.data...), '\r')
	}
	return rc.data
}

// completed handles a read completion.
func (c *conn) completed(m msg) {
	rc, err := readCompletion(m)
	if err != nil {
		c.log.Info("The NS/VT client sent a malformed read completion", "err", err)
		return
	}
	r := &c.reads
	r.mu.Lock()
	count, known := r.counts[m.id]
	delete(r.counts, m.id)
	if !known {
		count = 1
	}
	if m.id == r.pending {
		r.pending = 0
		switch {
		case r.kind == kindRecord && r.waiter != nil:
			w := r.waiter
			r.waiter = nil
			r.mu.Unlock()
			w.ch <- c.record(w, rc)
			return
		case r.kind == kindRecord:
			// Nobody waits any more (the host gave up on it): typed
			// ahead.
			r.ahead = append(r.ahead, typed(rc, count)...)
			r.mu.Unlock()
			return
		}
		// Character mode: the next key's read first, then this one.
		r.mu.Unlock()
		c.armChar()
		if rc.reason&(reasonAborted|reasonTimeout) != 0 {
			return
		}
		data := rc.data
		if len(data) == 0 {
			// The CR that ends a line is not in the data: a key alone
			// is an empty read.
			data = []byte{'\r'}
		}
		c.s.Input(data)
		return
	}
	// A read the client completed before it saw the one that replaced
	// it.
	keys := typed(rc, count)
	if len(keys) == 0 {
		r.mu.Unlock()
		return
	}
	c.log.Debug("Kept the keys of a replaced NS/VT read", "bytes", len(keys))
	switch w := r.waiter; {
	case w != nil:
		if rec, rest, ok := fromTyped(append(w.prefix, keys...), w.o, w.max); ok {
			// The keys end the record by themselves: the read the
			// client now holds will be typed ahead.
			r.waiter = nil
			r.ahead = append(r.ahead, rest...)
			r.mu.Unlock()
			c.echoTyped(w.o, rec)
			w.ch <- rec
			return
		}
		w.prefix = append(w.prefix, keys...)
		r.mu.Unlock()
		if w.o.Echo {
			c.write(keys)
		}
		return
	case r.charMode:
		r.mu.Unlock()
		c.s.Input(keys)
		return
	}
	r.ahead = append(r.ahead, keys...)
	r.mu.Unlock()
}

// record turns the completion of a record read into a Record.
func (c *conn) record(w *recordWait, rc completion) termio.Record {
	data := append(append([]byte(nil), w.prefix...), rc.data...)
	rec := termio.Record{Data: data}
	switch {
	case rc.reason&reasonAborted != 0:
		rec.Reason = termio.ReasonBreak
	case rc.reason&reasonTimeout != 0:
		rec.Reason = termio.ReasonTimeout
	case rc.reason&reasonBreakRead != 0:
		rec.Reason = termio.ReasonTerminator
	case w.o.Binary || len(data) >= w.max:
		rec.Reason = termio.ReasonCount
	default:
		rec.Reason = termio.ReasonCR
		if !w.o.Echo {
			// Echo off, the client was asked not to echo the line's
			// end (readNoCRLF): the host moves to the next line, as
			// MPE does after a password.
			c.write([]byte("\r\n"))
		}
	}
	return rec
}

// fromTyped finds a whole record in keys typed ahead: the record, what
// follows it, and whether there was one.
func fromTyped(keys []byte, o termio.ReadOpts, max int) (termio.Record, []byte, bool) {
	end := byte('\r')
	if !o.Edited && o.Terminator != 0 {
		end = o.Terminator
	}
	for i, k := range keys {
		switch {
		case o.Binary:
		case k == end || (o.Edited && k == '\n'):
			return termio.Record{Data: bytes.Clone(keys[:i]), Reason: termio.ReasonCR}, keys[i+1:], true
		case o.Edited && o.Terminator != 0 && k == o.Terminator:
			return termio.Record{Data: bytes.Clone(keys[:i+1]), Reason: termio.ReasonTerminator}, keys[i+1:], true
		}
		if i+1 >= max {
			return termio.Record{Data: bytes.Clone(keys[:i+1]), Reason: termio.ReasonCount}, keys[i+1:], true
		}
	}
	return termio.Record{}, nil, false
}

// echoTyped shows a record taken from keys typed ahead, which no client
// echoed.
func (c *conn) echoTyped(o termio.ReadOpts, rec termio.Record) {
	var b []byte
	if o.Echo {
		b = append(b, rec.Data...)
	}
	if rec.Reason == termio.ReasonCR {
		b = append(b, '\r', '\n')
	}
	if len(b) > 0 {
		c.write(b)
	}
}

// ReadRecord implements termio.Driver: one read request with the
// record's options; its completion is the record.
func (c *conn) ReadRecord(ctx context.Context, o termio.ReadOpts) (termio.Record, error) {
	if o.Block {
		return termio.Record{}, termio.ErrBlock
	}
	max := o.Limit()
	r := &c.reads
	r.mu.Lock()
	// Keys typed in character mode and not read yet were echoed by the
	// line discipline: they start the record. Keys typed ahead since
	// were echoed by nobody.
	var echoed []byte
	if r.charMode {
		echoed = c.s.LD().Drain()
	}
	r.charMode = false
	keys := append(echoed, r.ahead...)
	unechoed := r.ahead
	r.ahead = nil
	if rec, rest, ok := fromTyped(keys, o, max); ok {
		r.ahead = rest
		r.mu.Unlock()
		if len(echoed) == 0 {
			c.echoTyped(o, rec)
		}
		return rec, nil
	}
	w := &recordWait{o: o, max: max, prefix: keys, ch: make(chan termio.Record, 1)}
	flags := uint16(readTypeAhead)
	if !o.Echo || o.Binary {
		flags |= readNoCRLF
	}
	timeout := uint16(0)
	if o.Timeout > 0 {
		timeout = uint16(min((o.Timeout+time.Second-1)/time.Second, 0xffff))
	}
	err := c.setDriver(recordDriver(o, r.drv))
	if err == nil {
		err = c.sendRead(kindRecord, flags, max-len(keys), timeout)
	}
	if err != nil {
		r.mu.Unlock()
		return termio.Record{}, io.EOF
	}
	r.waiter = w
	r.mu.Unlock()
	if len(unechoed) > 0 && o.Echo {
		c.write(unechoed)
	}

	// The client times the read; the host gives up a little later if
	// the client does not.
	var late <-chan time.Time
	if o.Timeout > 0 {
		t := time.NewTimer(time.Duration(timeout)*time.Second + 5*time.Second)
		defer t.Stop()
		late = t.C
	}
	giveUp := func() *recordWait {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.waiter != w {
			return nil // completed meanwhile
		}
		r.waiter = nil
		return w
	}
	select {
	case rec := <-w.ch:
		return rec, nil
	case <-late:
		if giveUp() == nil {
			return <-w.ch, nil
		}
		c.log.Info("The NS/VT client did not end a timed read", "timeout", o.Timeout)
		return termio.Record{Data: w.prefix, Reason: termio.ReasonTimeout}, nil
	case <-ctx.Done():
		if giveUp() == nil {
			return <-w.ch, nil
		}
		return termio.Record{}, ctx.Err()
	case <-c.done:
		if giveUp() == nil {
			return <-w.ch, nil
		}
		return termio.Record{}, io.EOF
	}
}

// WriteRecord implements termio.Driver: write requests with carriage
// control, the movement on the first piece (prespace) or the last.
func (c *conn) WriteRecord(data []byte, cc termio.CarriageControl) error {
	flags := uint16(writeCCTL)
	if cc.Prespace() {
		flags |= writePrespace
	}
	const room = maxWriteData - 1
	for first := true; first || len(data) > 0; first = false {
		k := min(len(data), room)
		code := cc.Code()
		if (cc.Prespace() && !first) || (!cc.Prespace() && k < len(data)) {
			code = termio.Prompt.Code()
		}
		b := append([]byte{code}, data[:k]...)
		if err := c.send(writeRequestFlags(c.nextID(), flags, b)); err != nil {
			return err
		}
		data = data[k:]
	}
	return nil
}
