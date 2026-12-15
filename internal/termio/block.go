package termio

import (
	"context"
	"errors"
	"os"

	"github.com/nebuloss/pipelette/internal/hp"
	"github.com/nebuloss/pipelette/internal/ldisc"
)

// blockRead is a block-mode read (ReadOpts.Block) on the stream, as
// MPE's terminal driver makes it for a terminal on a serial line (HP
// 2392A Reference Manual 6-15, table 6-3, the type 3 handshake of a
// long block transfer):
//
//  1. the host sends DC1: the read is open;
//  2. when the user presses a key that sends a block (Enter, a transmit
//     user key), the terminal sends DC2;
//  3. the host answers hp.BlockGo: the cursor home, the keyboard
//     locked, DC1;
//  4. the terminal sends the block, up to the terminator.
//
// Anything but DC2 before the block (a key typed: the terminal is not
// in block mode, or not an HP terminal) refuses the read: the bytes go
// back to the line discipline as input and ReadRecord returns
// ErrBlockRefused. A CR, LF or NUL
// before DC2 is the end of an earlier transfer or a telnet Return and is
// dropped.
func (st *Stream) blockRead(ctx context.Context, o ReadOpts, in []byte) (Record, error) {
	term := o.Terminator
	if term == 0 {
		term = hp.RS
	}
	max := o.Limit()
	st.afterCR = false
	if _, err := st.Out.Write([]byte{hp.DC1}); err != nil {
		return Record{}, err
	}
	ready := false
	var data []byte
	buf := make([]byte, 512)
	for {
		for i, c := range in {
			if !ready {
				switch c {
				case hp.DC2:
					ready = true
					if _, err := st.Out.Write([]byte(hp.BlockGo)); err != nil {
						return Record{}, err
					}
				case '\r', '\n', 0, hp.DC1:
				default:
					// Given back to the line discipline, after what it
					// holds already: the next reader of the session,
					// a stream reader or a record read, gets them.
					rest := append(append([]byte(nil), in[i:]...), st.LD.Drain()...)
					st.LD.Input(rest)
					return Record{}, ErrBlockRefused
				}
				continue
			}
			data = append(data, c)
			switch {
			case c == term:
				st.keep(in[i+1:])
				return Record{Data: data, Reason: ReasonTerminator}, nil
			case len(data) >= max:
				st.keep(in[i+1:])
				return Record{Data: data, Reason: ReasonCount}, nil
			}
		}
		n, err := st.LD.Read(buf)
		in = buf[:n]
		st.mu.Lock()
		broke := st.broke
		st.mu.Unlock()
		if broke {
			return Record{Data: data, Reason: ReasonBreak}, nil
		}
		if err == nil {
			continue
		}
		switch {
		case ctx.Err() != nil:
			return Record{}, ctx.Err()
		case errors.Is(err, os.ErrDeadlineExceeded):
			return Record{Data: data, Reason: ReasonTimeout}, nil
		case errors.Is(err, ldisc.ErrInterrupted):
			continue
		}
		return Record{}, err
	}
}

// keep types b ahead, for the next read.
func (st *Stream) keep(b []byte) {
	if len(b) == 0 {
		return
	}
	st.mu.Lock()
	st.ahead = append(st.ahead, b...)
	st.mu.Unlock()
}
