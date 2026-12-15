// Package kermit is the Kermit file transfer protocol, the remote side
// of a transfer as C-Kermit's "kermit -s" and "kermit -r" are: it sends
// files to, or receives them from, the terminal emulator's Kermit, in
// band over the terminal session.
//
// It follows the Kermit Protocol Manual, 6th edition (Frank da Cruz,
// 1987), with the long-packet and attribute-packet extensions as
// C-Kermit implements them. Sliding windows are declined (window 1).
// CONFORMANCE.md lists what is implemented.
//
// The package knows nothing of sessions or file systems: it talks to a
// Port and reads and stores files through the caller.
package kermit

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"time"
)

// Port is the connection to the other Kermit: the session in raw mode.
type Port interface {
	io.Reader
	io.Writer
	// SetReadDeadline makes a Read waiting at t return an error
	// satisfying errors.Is(err, os.ErrDeadlineExceeded).
	SetReadDeadline(t time.Time) error
}

// Config tunes a transfer. The zero value is usable.
type Config struct {
	// Timeout, when set, is how long to wait for each packet, whatever
	// the other Kermit asks (tests use short ones). Zero: the TIME the
	// other Kermit sent, or DefaultTimeout.
	Timeout time.Duration
	// Retries is how many times a packet is sent again (or a NAK sent)
	// before the transfer is given up; default 10.
	Retries int
	// BlockCheck is the block check type proposed when sending: 1, 2 or
	// 3 (default 3, the CRC).
	BlockCheck int
	// Quiet is how long the input must stay silent after a transfer
	// before it ends, so that a late retransmission is not taken for a
	// command; default 300 ms, negative for none.
	Quiet time.Duration
	// Delay is how long Send waits before its first packet, for the
	// user to get back to the local Kermit (C-Kermit's SET DELAY).
	Delay time.Duration
	// Interrupted is polled while waiting; true cancels the transfer
	// (the session's interrupt or end).
	Interrupted func() bool
	// Log receives the transfer's events; nil discards them.
	Log *slog.Logger
}

// DefaultTimeout is the packet timeout when nobody says otherwise; it is
// also the TIME this side asks for.
const DefaultTimeout = 10 * time.Second

func (c *Config) timeSeconds() int {
	return int(DefaultTimeout / time.Second)
}

func (c *Config) blockCheck() int {
	if c.BlockCheck >= 1 && c.BlockCheck <= 3 {
		return c.BlockCheck
	}
	return 3
}

func (c *Config) retries() int {
	if c.Retries > 0 {
		return c.Retries
	}
	return 10
}

func (c *Config) log() *slog.Logger {
	if c.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return c.Log
}

// Errors ending a transfer.
var (
	// ErrTimeout: a packet went unanswered (or kept arriving damaged)
	// through every retry.
	ErrTimeout = errors.New("timed out: too many retries")
	// ErrCancelled: the other side typed Ctrl-C twice.
	ErrCancelled = errors.New("cancelled by the other Kermit (Ctrl-C Ctrl-C)")
	// ErrInterrupted: this side's Interrupted said so.
	ErrInterrupted = errors.New("interrupted")
	// ErrProtocol: the other Kermit broke the protocol.
	ErrProtocol = errors.New("protocol error")
)

// RemoteError is an Error (E) packet from the other Kermit.
type RemoteError struct{ Msg string }

func (e *RemoteError) Error() string { return "the other Kermit said: " + e.Msg }

// File is the outcome of one file.
type File struct {
	Name string // as sent in the F packet
	Size int64  // bytes transferred
	Err  error  // nil when the file was transferred whole
}

// Result is the outcome of a transfer.
type Result struct {
	Files []File
	Err   error // what ended the transfer early; nil when it completed
}

// Bytes is the number of bytes of the files transferred whole.
func (r Result) Bytes() int64 {
	var n int64
	for _, f := range r.Files {
		if f.Err == nil {
			n += f.Size
		}
	}
	return n
}

// OK counts the files transferred whole.
func (r Result) OK() int {
	n := 0
	for _, f := range r.Files {
		if f.Err == nil {
			n++
		}
	}
	return n
}

var errTimeout = errors.New("kermit: timeout")

// link is the packet layer over the port: reading packets with timeouts,
// sending them with the other side's padding and EOL.
type link struct {
	port  Port
	cfg   *Config
	log   *slog.Logger
	rbuf  []byte
	in    []byte // read, not yet parsed
	ctrlC bool   // the last byte between packets was Ctrl-C
	a     agreed // after the Send-Init exchange
	wait  time.Duration
	body  []byte
	out   []byte
}

func newLink(p Port, cfg *Config) *link {
	l := &link{port: p, cfg: cfg, log: cfg.log(), rbuf: make([]byte, 4096)}
	l.a = negotiate(defaults(), defaults())
	l.wait = cfg.Timeout
	if l.wait <= 0 {
		l.wait = DefaultTimeout
	}
	return l
}

// agree installs the outcome of the Send-Init exchange.
func (l *link) agree(a agreed) {
	l.a = a
	switch {
	case l.cfg.Timeout > 0:
		l.wait = l.cfg.Timeout
	case a.time > 0:
		l.wait = a.time
	}
}

// pollSlice is how often a waiting read looks at Interrupted.
const pollSlice = 250 * time.Millisecond

// byte returns the next byte from the other side.
func (l *link) byte(deadline time.Time) (byte, error) {
	for len(l.in) == 0 {
		if f := l.cfg.Interrupted; f != nil && f() {
			return 0, ErrInterrupted
		}
		now := time.Now()
		if !now.Before(deadline) {
			return 0, errTimeout
		}
		slice := now.Add(pollSlice)
		if deadline.Before(slice) {
			slice = deadline
		}
		l.port.SetReadDeadline(slice)
		n, err := l.port.Read(l.rbuf)
		l.in = l.rbuf[:n]
		if n == 0 && err != nil {
			if errors.Is(err, os.ErrDeadlineExceeded) {
				continue
			}
			return 0, err
		}
	}
	b := l.in[0]
	l.in = l.in[1:]
	return b, nil
}

// read waits for the next packet until deadline. check is the block
// check expected; S, N and E packets are also accepted with the others
// (an S's is type 1, and either side may say no or fail before the new
// type took effect).
func (l *link) read(deadline time.Time, check int) (packet, error) {
	for {
		b, err := l.byte(deadline)
		if err != nil {
			return packet{}, err
		}
		// Two Ctrl-C in a row between packets cancel, as the user types
		// them. (Inside a packet a Ctrl-C may be data: C-Kermit leaves
		// most control characters unprefixed by default.)
		if b == 3 {
			if l.ctrlC {
				return packet{}, ErrCancelled
			}
			l.ctrlC = true
			continue
		}
		l.ctrlC = false
		if b != mark {
			continue
		}
	again:
		l.body = l.body[:0]
		for {
			need := bodyLen(l.body)
			if need < 0 {
				return packet{}, errBadPacket
			}
			if need > 0 && len(l.body) == need {
				break
			}
			b, err := l.byte(deadline)
			if err != nil {
				return packet{}, err
			}
			if b == mark {
				goto again // a new packet begins: the other was cut short
			}
			// Other control characters may be data: C-Kermit's default
			// "prefixing cautious" leaves most of them bare.
			l.body = append(l.body, b)
		}
		try := []int{check}
		if t := l.body[2]; t == 'S' || t == 'N' || t == 'E' {
			try = append(try, 1, 2, 3)
		}
		p, err := parseBody(l.body, try)
		if err != nil {
			return packet{}, err
		}
		p.data = append([]byte(nil), p.data...)
		return p, nil
	}
}

// send writes a packet with the other side's padding and EOL; check is
// the block check type to use.
func (l *link) send(seq int, typ byte, data []byte, check int) error {
	l.out = l.out[:0]
	for range l.a.npad {
		l.out = append(l.out, l.a.padc)
	}
	l.out = appendPacket(l.out, seq, typ, data, check)
	l.out = append(l.out, l.a.eol)
	_, err := l.port.Write(l.out)
	return err
}

// sendError sends an E packet, once, without waiting for anything.
func (l *link) sendError(seq int, msg string) {
	data, _ := l.a.send.encode(nil, []byte(msg), l.a.dataRoom())
	l.send(seq, 'E', data, l.a.check)
}

// drain reads and drops input until it stays quiet, so that what the
// other side still sends is not taken for a command.
func (l *link) drain() {
	q := l.cfg.Quiet
	if q == 0 {
		q = 300 * time.Millisecond
	}
	if q < 0 {
		return
	}
	end := time.Now().Add(10 * q)
	for time.Now().Before(end) {
		l.port.SetReadDeadline(time.Now().Add(q))
		n, err := l.port.Read(l.rbuf)
		if n == 0 && err != nil {
			break
		}
	}
	l.in = nil
}

// finish ends a transfer: on an error the other side may not know of,
// it is told with an E packet; then the line is drained.
func (l *link) finish(seq int, err error) {
	switch {
	case err == nil, errors.Is(err, ErrCancelled):
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrClosedPipe):
		return // the session is gone
	default:
		var re *RemoteError
		if !errors.As(err, &re) {
			l.sendError(seq, errorText(err))
		}
	}
	l.drain()
	l.port.SetReadDeadline(time.Time{})
}

// errorText is the message of an E packet.
func errorText(err error) string {
	switch {
	case errors.Is(err, ErrTimeout):
		return "Too many retries"
	case errors.Is(err, ErrInterrupted):
		return "Transfer cancelled"
	}
	return fmt.Sprint(err)
}
