package hpvt

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/nebuloss/pipelette/internal/hp"
	"github.com/nebuloss/pipelette/internal/ldisc"
	"github.com/nebuloss/pipelette/internal/proto/hpvt/vtwire"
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
	mode       byte // byte 12: vtwire.ModeVanilla, or vtwire.ModeBlock for block reads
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
	// noBlock: the client refused block driver mode; every block read
	// is refused at once.
	noBlock bool
}

// maxAhead bounds the keys kept typed ahead, as the line discipline
// bounds its queue: completions a client sends while nobody reads are
// dropped beyond it.
const maxAhead = ldisc.MaxQueued

// typeAhead keeps keys for the next reader, up to maxAhead (r.mu held).
func (r *reads) typeAhead(keys []byte) {
	keys = keys[:min(len(keys), max(0, maxAhead-len(r.ahead)))]
	r.ahead = append(r.ahead, keys...)
}

// setupReads records the driver state the negotiation left.
func (c *conn) setupReads(clientEcho bool) {
	r := &c.reads
	r.clientEcho = clientEcho
	r.drv = charDriver(clientEcho)
}

func charDriver(clientEcho bool) driverState {
	d := driverState{echo: vtwire.EchoOff, edit: vtwire.EditUnedited, term: '\r', mode: vtwire.ModeVanilla}
	if clientEcho {
		d.echo = vtwire.EchoOn
	}
	return d
}

func recordDriver(o termio.ReadOpts, cur driverState) driverState {
	d := driverState{echo: vtwire.EchoOff, edit: vtwire.EditUnedited, binary: o.Binary, term: '\r', mode: vtwire.ModeVanilla}
	if o.Block {
		// freevt3k ends a read on the alternate terminator in edited
		// mode only (AltEol); in block mode it neither echoes nor edits.
		d.edit, d.term, d.mode = vtwire.EditEdited, o.Terminator, vtwire.ModeBlock
		if d.term == 0 {
			d.term = hp.RS
		}
		return d
	}
	if o.Echo {
		d.echo = vtwire.EchoOn
	}
	switch {
	case o.Binary:
		// Edit mode and terminator do not matter in a binary read.
		d.edit, d.term = cur.edit, cur.term
	case o.Edited:
		d.edit, d.term = vtwire.EditEdited, o.Terminator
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
	// A change of driver mode goes with the first request below (the
	// way back from block mode; the way in is blockMode's).
	modeMask, mode := uint16(0), byte(0)
	if cur.mode != want.mode {
		modeMask, mode = vtwire.DriverMode, want.mode
	}
	if cur.binary && !want.binary {
		if err := c.send(vtwire.DriverRequest(c.nextID(), vtwire.DriverEditMode|modeMask, 0, vtwire.EditNoBinary, mode, 0)); err != nil {
			return err
		}
		cur.binary, cur.mode, modeMask, mode = false, want.mode, 0, 0
	}
	if want.binary {
		mask, edit := uint16(vtwire.DriverEcho)|modeMask, byte(0)
		if !cur.binary {
			mask |= vtwire.DriverEditMode
			edit = vtwire.EditBinary
		}
		if err := c.send(vtwire.DriverRequest(c.nextID(), mask, want.echo, edit, mode, 0)); err != nil {
			return err
		}
	} else if cur != want {
		// All three together: freevt3k takes the unedited terminator
		// only with the edit mode.
		if err := c.send(vtwire.DriverRequest(c.nextID(), vtwire.DriverEcho|vtwire.DriverEditMode|vtwire.DriverTermChar|modeMask, want.echo, want.edit, mode, want.term)); err != nil {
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
	if err := c.send(vtwire.ReadRequestFull(id, flags, uint16(count), timeout)); err != nil {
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
			c.sendRead(kindChar, vtwire.ReadNoCRLF, 1, 0)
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
func typed(rc vtwire.Completion, count int) []byte {
	if rc.Reason&(vtwire.ReasonAborted|vtwire.ReasonTimeout) != 0 {
		return rc.Data
	}
	if len(rc.Data) < count && rc.Reason&vtwire.ReasonBreakRead == 0 {
		return append(append([]byte(nil), rc.Data...), '\r')
	}
	return rc.Data
}

// completed handles a read completion.
func (c *conn) completed(m vtwire.Msg) {
	rc, err := vtwire.ParseCompletion(m)
	if err != nil {
		c.log.Info("The NS/VT client sent a malformed read completion", "err", err)
		return
	}
	r := &c.reads
	r.mu.Lock()
	count, known := r.counts[m.ID]
	delete(r.counts, m.ID)
	if !known {
		count = 1
	}
	if m.ID == r.pending {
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
			r.typeAhead(typed(rc, count))
			r.mu.Unlock()
			return
		}
		// Character mode: the next key's read first, then this one.
		r.mu.Unlock()
		c.armChar()
		if rc.Reason&(vtwire.ReasonAborted|vtwire.ReasonTimeout) != 0 {
			return
		}
		data := rc.Data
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
			r.typeAhead(rest)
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
	r.typeAhead(keys)
	r.mu.Unlock()
}

// record turns the completion of a record read into a Record.
func (c *conn) record(w *recordWait, rc vtwire.Completion) termio.Record {
	data := append(append([]byte(nil), w.prefix...), rc.Data...)
	rec := termio.Record{Data: data}
	if w.o.Block {
		// The client's terminal ends the block with the terminator,
		// which is in the data (completion 0x0008); nothing is echoed.
		term := w.o.Terminator
		if term == 0 {
			term = hp.RS
		}
		switch {
		case rc.Reason&vtwire.ReasonAborted != 0:
			rec.Reason = termio.ReasonBreak
		case rc.Reason&vtwire.ReasonTimeout != 0:
			rec.Reason = termio.ReasonTimeout
		case rc.Reason&vtwire.ReasonBreakRead != 0 || bytes.HasSuffix(data, []byte{term}):
			rec.Reason = termio.ReasonTerminator
		case len(data) >= w.max:
			rec.Reason = termio.ReasonCount
		default:
			rec.Reason = termio.ReasonCR
		}
		return rec
	}
	switch {
	case rc.Reason&vtwire.ReasonAborted != 0:
		rec.Reason = termio.ReasonBreak
	case rc.Reason&vtwire.ReasonTimeout != 0:
		rec.Reason = termio.ReasonTimeout
	case rc.Reason&vtwire.ReasonBreakRead != 0:
		rec.Reason = termio.ReasonTerminator
	case w.o.Binary || len(data) >= w.max:
		rec.Reason = termio.ReasonCount
	default:
		rec.Reason = termio.ReasonCR
		if !w.o.Echo {
			// Echo off, the client was asked not to echo the line's
			// end (ReadNoCRLF): the host moves to the next line, as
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
		if err := c.blockMode(ctx); err != nil {
			return termio.Record{}, err
		}
	}
	max := o.Limit()
	r := &c.reads
	r.mu.Lock()
	var keys, unechoed []byte
	if o.Block {
		// The block comes whole from the client's terminal: keys typed
		// ahead in character mode stay for the next character read.
		r.charMode = false
	} else {
		// Keys typed in character mode and not read yet were echoed by
		// the line discipline: they start the record. Keys typed ahead
		// since were echoed by nobody.
		var echoed []byte
		if r.charMode {
			echoed = c.s.LD().Drain()
		}
		r.charMode = false
		keys = append(echoed, r.ahead...)
		unechoed = r.ahead
		r.ahead = nil
		if rec, rest, ok := fromTyped(keys, o, max); ok {
			r.ahead = rest
			r.mu.Unlock()
			if len(echoed) == 0 {
				c.echoTyped(o, rec)
			}
			return rec, nil
		}
	}
	w := &recordWait{o: o, max: max, prefix: keys, ch: make(chan termio.Record, 1)}
	flags := uint16(vtwire.ReadTypeAhead)
	if !o.Echo || o.Binary || o.Block {
		flags |= vtwire.ReadNoCRLF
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
	flags := uint16(vtwire.WriteCCTL)
	if cc.Prespace() {
		flags |= vtwire.WritePrespace
	}
	const room = vtwire.MaxWriteData - 1
	for first := true; first || len(data) > 0; first = false {
		k := min(len(data), room)
		code := cc.Code()
		if (cc.Prespace() && !first) || (!cc.Prespace() && k < len(data)) {
			code = termio.Prompt.Code()
		}
		b := append([]byte{code}, data[:k]...)
		if err := c.send(vtwire.WriteRequestFlags(c.nextID(), flags, b)); err != nil {
			return err
		}
		data = data[k:]
	}
	return nil
}

// controlTime is how long the host waits for the answer to the driver
// mode request of the first block read.
const controlTime = 10 * time.Second

// blockMode puts the client's driver in block mode before a block read,
// once: a driver control request with the driver mode alone, whose
// answer the host waits for. A client that refuses it (freevt3k unless
// its terminal type is 10: status not 0x8000, mask 0x1000 "driver mode
// failed") or does not answer leaves block reads refused for the
// session: termio.ErrBlockRefused.
func (c *conn) blockMode(ctx context.Context) error {
	r := &c.reads
	r.mu.Lock()
	switch {
	case r.noBlock:
		r.mu.Unlock()
		return termio.ErrBlockRefused
	case r.drv.mode == vtwire.ModeBlock:
		r.mu.Unlock()
		return nil
	}
	id := c.nextID()
	ch := c.expectControl(id)
	defer c.dropControl(id)
	err := c.send(vtwire.DriverRequest(id, vtwire.DriverMode, 0, 0, vtwire.ModeBlock, 0))
	r.mu.Unlock()
	if err != nil {
		return io.EOF
	}
	t := time.NewTimer(controlTime)
	defer t.Stop()
	var refused string
	select {
	case m := <-ch:
		if st := m.U16(8); st != vtwire.StatusSuccess {
			refused = fmt.Sprintf("status %#04x, mask %#04x", st, m.U16(10))
		}
	case <-t.C:
		refused = "no answer"
	case <-ctx.Done():
		return ctx.Err()
	case <-c.done:
		return io.EOF
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if refused != "" {
		r.noBlock = true
		c.log.Info("The NS/VT client refused block mode", "reason", refused)
		return termio.ErrBlockRefused
	}
	r.drv.mode = vtwire.ModeBlock
	c.log.Debug("The NS/VT client took block mode")
	return nil
}
