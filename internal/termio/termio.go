// Package termio is record-oriented terminal I/O, independent of the
// wire: the read and write requests MPE's FREAD, FWRITE and FCONTROL
// make of a terminal (docs/ARCHITECTURE.md, "The stream device").
//
// A protocol whose terminals read records themselves (HP NS/VT: the
// terminal edits the line and sends it whole) implements Driver. On any
// other protocol Stream carries the same requests over the session's
// line discipline: the server echoes, edits and times the read.
//
// The semantics are MPE's (Intrinsics Reference Manual, B3265090821,
// FREAD, FWRITE table 4-10, FCONTROL table 4-3):
//
//   - an edited read ends with CR (the end of record): CR is not in the
//     data and the terminal goes to the start of the next line;
//   - an alternate terminator (FCONTROL 25, AEOR) ends the read too: it
//     is in the data, and no CR or LF is sent;
//   - a read ends when Max bytes are in;
//   - a binary read (FCONTROL 27) takes every byte as data and ends only
//     on the count (or the timeout, or a break);
//   - a timed read (FCONTROL 4) ends after Timeout with what was typed.
package termio

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ReadOpts is one read request, as MPE's FREAD and FCONTROL make it.
type ReadOpts struct {
	// Max is the most bytes read; 0: DefaultMax.
	Max int
	// Echo: the typed characters show (FCONTROL 12; 13 is Echo false).
	Echo bool
	// Edited: a line edited with the terminal's erase and kill keys;
	// false: bytes as typed (unedited, FCONTROL 41).
	Edited bool
	// Binary: every byte is data, nothing ends the read but the count
	// (FCONTROL 27).
	Binary bool
	// Terminator ends the read besides CR (FCONTROL 25); 0: none. In an
	// unedited read it replaces CR.
	Terminator byte
	// Timeout ends the read when it runs out (FCONTROL 4); 0: none.
	Timeout time.Duration
	// Block is a block-mode read, as MPE's driver makes it for VPLUS
	// (block.go): the terminal, in page block mode, sends a whole screen
	// with one key after the DC1/DC2/DC1 handshake (HP 2392A table 6-3,
	// type 3); the read ends at Terminator (RS when 0), which is in the
	// data (ReasonTerminator). Echo, Edited and Binary do not apply. A
	// terminal that does not take block mode makes ReadRecord return
	// ErrBlockRefused, so that the caller can fall back.
	Block bool
}

// DefaultMax is the size of a read that does not say.
const DefaultMax = 256

// MaxRecord is the longest record read.
const MaxRecord = 8000

// Limit returns o.Max within 1..MaxRecord, DefaultMax when unset.
func (o ReadOpts) Limit() int {
	switch {
	case o.Max <= 0:
		return DefaultMax
	case o.Max > MaxRecord:
		return MaxRecord
	}
	return o.Max
}

// Reason says how a read ended.
type Reason int

const (
	// ReasonCR: the end of record (CR, or the unedited terminator).
	ReasonCR Reason = iota
	// ReasonTerminator: the alternate terminator, which is in the data.
	ReasonTerminator
	// ReasonCount: Max bytes were read.
	ReasonCount
	// ReasonTimeout: the timeout ran out; Data is what was typed.
	ReasonTimeout
	// ReasonBreak: the user pressed Break (or the interrupt key).
	ReasonBreak
	// ReasonEOF: the terminal sent end of file (^D on a stream, :EOD).
	ReasonEOF
)

func (r Reason) String() string {
	switch r {
	case ReasonCR:
		return "CR"
	case ReasonTerminator:
		return "terminator"
	case ReasonCount:
		return "count"
	case ReasonTimeout:
		return "timeout"
	case ReasonBreak:
		return "break"
	case ReasonEOF:
		return "eof"
	}
	return fmt.Sprintf("reason(%d)", int(r))
}

// Record is what a read returned.
type Record struct {
	Data   []byte
	Reason Reason
}

// Driver is what a protocol that reads records natively provides.
type Driver interface {
	// ReadRecord asks the terminal for one record. It returns io.EOF
	// when the session ends, ctx.Err() when ctx is done.
	ReadRecord(ctx context.Context, o ReadOpts) (Record, error)
	// WriteRecord displays data with carriage control cc.
	WriteRecord(data []byte, cc CarriageControl) error
}

// ErrBlockRefused is returned for a block-mode read the terminal does not
// take: an NS/VT client that refuses block driver mode, a stream
// terminal that sends keys instead of the block handshake. The caller
// falls back to character mode; on the stream the keys typed go back to
// the line discipline, for the session's next reader.
var ErrBlockRefused = errors.New("termio: the terminal refused block mode")
