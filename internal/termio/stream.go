package termio

import (
	"context"
	"errors"
	"io"
	"os"
	"sync"
	"time"

	"github.com/nebuloss/pipelette/internal/ldisc"
)

// Stream implements the record requests on a byte stream: the session's
// line discipline in raw input, with the server echoing, editing the
// line and timing the read, as MPE's terminal driver does for a
// character-mode terminal.
//
// Edited reads take the line discipline's erase character, BS and DEL
// as erase, and its kill character and ^X (MPE's cancel) as kill, which
// echoes "!!!" and a new line (FCONTROL 34). The interrupt character
// (^C) is a break, as is Break (Session.Break calls Stream.Break). A CR
// followed by LF or NUL (a telnet Enter) is one end of record.
//
// Bytes that arrive after the end of a record in the same burst are
// typed ahead: the next ReadRecord starts with them. The first
// ReadRecord leaves the line discipline in raw input for good, so keys
// typed between reads are kept as typed; the interrupt key typed while
// no read is in progress therefore breaks the next read (Session.Break,
// a protocol's Break, still ends one at once).
type Stream struct {
	// LD is the session's line discipline: input, the special
	// characters, whether the server echoes at all.
	LD *ldisc.Discipline
	// Out is the terminal, without output processing.
	Out io.Writer

	mu      sync.Mutex
	reading bool
	broke   bool
	raw     bool // the line discipline is in raw input (records only)
	ahead   []byte
	afterCR bool
}

// cancelChar is MPE's line-deletion character (^X, CAN).
const cancelChar = 0x18

// Break ends the read in progress, if any, with ReasonBreak.
func (st *Stream) Break() {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.reading {
		st.broke = true
		st.LD.SetReadDeadline(time.Now())
	}
}

// WriteRecord writes data with its carriage control.
func (st *Stream) WriteRecord(data []byte, cc CarriageControl) error {
	_, err := st.Out.Write(cc.Frame(data))
	return err
}

// ReadRecord reads one record.
func (st *Stream) ReadRecord(ctx context.Context, o ReadOpts) (Record, error) {
	ld := st.LD
	st.mu.Lock()
	st.reading, st.broke = true, false
	in := st.ahead
	st.ahead = nil
	if !st.raw {
		// The first record read takes the input over for good: keys
		// typed between two reads must reach the next one as typed
		// (a binary read takes BS and ^C as data), not edited by the
		// line discipline. What it holds already comes first.
		ld.SetRawInput(true)
		st.raw = true
		in = append(in, ld.Drain()...)
	}
	st.mu.Unlock()
	defer func() {
		st.mu.Lock()
		st.reading = false
		st.mu.Unlock()
		ld.SetReadDeadline(time.Time{})
	}()
	if o.Timeout > 0 {
		ld.SetReadDeadline(time.Now().Add(o.Timeout))
	}
	stop := context.AfterFunc(ctx, func() { ld.SetReadDeadline(time.Now()) })
	defer stop()

	if o.Block {
		return st.blockRead(ctx, o, in)
	}
	r := reader{st: st, o: o, max: o.Limit(), echo: o.Echo && ld.ServerEcho(), cc: ld.Modes().CC}
	buf := make([]byte, 512)
	for {
		for i, c := range in {
			if rec, done := r.byte(c); done {
				st.mu.Lock()
				st.ahead = append(st.ahead, in[i+1:]...)
				st.mu.Unlock()
				r.flush()
				return rec, nil
			}
		}
		r.flush()
		n, err := ld.Read(buf)
		in = buf[:n]
		st.mu.Lock()
		broke := st.broke
		st.mu.Unlock()
		if broke {
			// What came with the break is dropped, as a break flushes
			// the terminal's input.
			return Record{Data: r.data, Reason: ReasonBreak}, nil
		}
		if err == nil {
			continue
		}
		switch {
		case ctx.Err() != nil:
			return Record{}, ctx.Err()
		case errors.Is(err, os.ErrDeadlineExceeded):
			return Record{Data: r.data, Reason: ReasonTimeout}, nil
		case errors.Is(err, ldisc.ErrInterrupted):
			continue
		}
		return Record{}, err
	}
}

// reader is one read in progress.
type reader struct {
	st   *Stream
	o    ReadOpts
	max  int
	echo bool
	cc   [ldisc.NCC]byte
	data []byte
	out  []byte // echo to write
}

func (r *reader) flush() {
	if len(r.out) > 0 {
		r.st.Out.Write(r.out)
		r.out = r.out[:0]
	}
}

func (r *reader) is(c byte, f ldisc.CC) bool { return r.cc[f] != ldisc.Disabled && c == r.cc[f] }

// byte handles one input byte and says whether the record is complete.
func (r *reader) byte(c byte) (Record, bool) {
	o := r.o
	if o.Binary {
		r.st.afterCR = false
		r.data = append(r.data, c)
		if r.echo {
			r.out = append(r.out, c)
		}
		if len(r.data) >= r.max {
			return Record{Data: r.data, Reason: ReasonCount}, true
		}
		return Record{}, false
	}
	afterCR := r.st.afterCR
	r.st.afterCR = c == '\r'
	if afterCR && (c == '\n' || c == 0) {
		return Record{}, false
	}
	end := byte('\r')
	if !o.Edited && o.Terminator != 0 {
		end = o.Terminator
	}
	switch {
	case r.is(c, ldisc.VINTR):
		return Record{Data: r.data, Reason: ReasonBreak}, true
	case c == end || (o.Edited && c == '\n'):
		// The end of record: the terminal goes to the next line, echo
		// or not (a password read too).
		r.out = append(r.out, '\r', '\n')
		return Record{Data: r.data, Reason: ReasonCR}, true
	case o.Edited && o.Terminator != 0 && c == o.Terminator:
		r.data = append(r.data, c)
		if r.echo {
			r.out = append(r.out, c)
		}
		return Record{Data: r.data, Reason: ReasonTerminator}, true
	case o.Edited && (r.is(c, ldisc.VERASE) || c == 0x08 || c == 0x7f):
		if len(r.data) > 0 {
			r.data = r.data[:len(r.data)-1]
			if r.echo {
				r.out = append(r.out, '\b', ' ', '\b')
			}
		}
		return Record{}, false
	case o.Edited && (r.is(c, ldisc.VKILL) || c == cancelChar):
		r.data = r.data[:0]
		if r.echo {
			r.out = append(r.out, "!!!\r\n"...)
		}
		return Record{}, false
	}
	r.data = append(r.data, c)
	if r.echo {
		r.out = append(r.out, c)
	}
	if len(r.data) >= r.max {
		return Record{Data: r.data, Reason: ReasonCount}, true
	}
	return Record{}, false
}
