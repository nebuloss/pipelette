package hpvt

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nebuloss/pipelette/internal/ldisc"
	"github.com/nebuloss/pipelette/internal/proto/hpvt/vtwire"
	"github.com/nebuloss/pipelette/internal/session"
)

// Timeouts: the negotiation, and the client's answer to Terminate.
const (
	negotiationTime = 30 * time.Second
	terminateTime   = 5 * time.Second
)

// errLeft says the client closed the connection before the session.
var errLeft = errors.New("hpvt: the client left")

// conn is one NS/VT connection, host side.
type conn struct {
	nc  net.Conn
	r   *bufio.Reader
	log *slog.Logger
	s   *session.Session

	wmu    sync.Mutex    // one message at a time on the wire
	lastID atomic.Uint32 // the host's request ids

	ending     atomic.Bool   // the host sent Terminate
	terminated chan struct{} // the client answered Terminate
	termOnce   sync.Once
	done       chan struct{} // the reader stopped: the client is gone

	reads reads // the read the client holds, character or record mode

	ctlMu   sync.Mutex
	ctlWait map[uint16]chan vtwire.Msg // terminal control answers awaited, by request id
}

func newConn(nc net.Conn, log *slog.Logger) *conn {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	c := &conn{
		nc:         nc,
		r:          bufio.NewReader(nc),
		log:        log.With("proto", "hpvt", "remote", nc.RemoteAddr().String()),
		terminated: make(chan struct{}),
		done:       make(chan struct{}),
	}
	c.reads.counts = map[uint16]int{}
	c.ctlWait = map[uint16]chan vtwire.Msg{}
	return c
}

// expectControl returns the channel the answer to terminal control
// request id will come on.
func (c *conn) expectControl(id uint16) <-chan vtwire.Msg {
	ch := make(chan vtwire.Msg, 1)
	c.ctlMu.Lock()
	c.ctlWait[id] = ch
	c.ctlMu.Unlock()
	return ch
}

func (c *conn) dropControl(id uint16) {
	c.ctlMu.Lock()
	delete(c.ctlWait, id)
	c.ctlMu.Unlock()
}

// controlAnswered hands a terminal control answer to its waiter, if
// any.
func (c *conn) controlAnswered(m vtwire.Msg) bool {
	c.ctlMu.Lock()
	ch, ok := c.ctlWait[m.ID]
	delete(c.ctlWait, m.ID)
	c.ctlMu.Unlock()
	if ok {
		ch <- m
	}
	return ok
}

// nextID numbers a host request.
func (c *conn) nextID() uint16 { return uint16(c.lastID.Add(1)) }

func (c *conn) send(m vtwire.Msg) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	_, err := c.nc.Write(m.Encode())
	return err
}

// negotiate runs the start of a session: the host's AM negotiation
// request, the client's reply and TM negotiation request, the host's TM
// negotiation reply; then the break and driver settings. It returns the
// client's node name.
func (c *conn) negotiate(ctx context.Context, clientEcho, breaks bool) (string, error) {
	c.nc.SetDeadline(time.Now().Add(negotiationTime))
	defer c.nc.SetDeadline(time.Time{})
	stop := context.AfterFunc(ctx, func() { c.nc.SetDeadline(time.Now()) })
	defer stop()

	if err := c.send(vtwire.AMNegotiation(c.nextID(), clientEcho, breaks)); err != nil {
		return "", err
	}
	for {
		m, err := vtwire.ReadMessage(c.r)
		if errors.Is(err, vtwire.ErrProtocol) {
			c.log.Debug("Ignored a message with another protocol id", "message", m.String())
			continue
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				c.log.Info("The client left during the NS/VT negotiation")
				return "", errLeft
			}
			c.log.Info("Ended a connection that does not negotiate NS/VT", "err", err)
			return "", fmt.Errorf("NS/VT negotiation: %w", err)
		}
		switch {
		case m.Class == vtwire.ClsEnvResp && m.Type == vtwire.TypAMNeg:
			if st := m.U16(8); st != vtwire.StatusSuccess {
				c.log.Info("The NS/VT client refused the AM negotiation", "status", fmt.Sprintf("%#04x", st))
				c.refuse(vtwire.TerminateBadNegotiation)
				return "", fmt.Errorf("NS/VT negotiation refused: status %#04x", st)
			}
		case m.Class == vtwire.ClsEnvReq && m.Type == vtwire.TypTMNeg:
			if err := c.send(vtwire.TMNegotiationReply(m)); err != nil {
				return "", err
			}
			if breaks {
				if err := c.send(vtwire.SetBreak(c.nextID(), vtwire.BreakSystem, true)); err != nil {
					return "", err
				}
			}
			if err := c.send(vtwire.DriverControl(c.nextID(), clientEcho)); err != nil {
				return "", err
			}
			return vtwire.TMNodeName(m), nil
		default:
			c.log.Debug("Ignored an NS/VT message during the negotiation", "message", m.String())
		}
	}
}

// attach starts the session part: the reader feeds s, and a stream
// reader waiting on the line discipline gets a character-mode read.
func (c *conn) attach(s *session.Session) {
	c.s = s
	c.log = s.Log()
	s.LD().OnIdle(c.armChar)
}

// writer is the session's output: write requests of at most MaxWriteData
// bytes each.
func (c *conn) writer() io.Writer { return writerFunc(c.write) }

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func (c *conn) write(p []byte) (int, error) {
	n := 0
	for len(p) > 0 {
		k := min(len(p), vtwire.MaxWriteData)
		if err := c.send(vtwire.WriteRequest(c.nextID(), p[:k])); err != nil {
			return n, err
		}
		n += k
		p = p[k:]
	}
	return n, nil
}

// read handles the client's messages until it goes away.
func (c *conn) read() {
	defer close(c.done)
	defer func() {
		// After Terminate the client closing is the expected end: the
		// handler closes the session with its own reason.
		if !c.ending.Load() {
			c.s.Close("client closed")
		}
	}()
	for {
		m, err := vtwire.ReadMessage(c.r)
		if errors.Is(err, vtwire.ErrProtocol) {
			c.log.Debug("Ignored a message with another protocol id", "message", m.String())
			continue
		}
		if err != nil {
			if errors.Is(err, vtwire.ErrLength) || errors.Is(err, io.ErrUnexpectedEOF) {
				c.log.Info("The NS/VT client sent a malformed message", "err", err)
			} else if !errors.Is(err, io.EOF) && !errors.Is(err, net.ErrClosed) {
				c.log.Debug("The NS/VT connection ended", "err", err)
			}
			return
		}
		switch m.Class {
		case vtwire.ClsIOResp:
			if m.Type == vtwire.TypRead {
				c.completed(m)
			}
			// Write completions and abort replies: answers, nothing to do.
		case vtwire.ClsApplReq:
			c.brk(m)
		case vtwire.ClsEnvResp:
			if m.Type == vtwire.TypTerminate {
				c.termOnce.Do(func() { close(c.terminated) })
			}
		case vtwire.ClsEnvReq:
			if m.Type == vtwire.TypTMNeg {
				// A second TM negotiation: accept it again.
				c.send(vtwire.TMNegotiationReply(m))
			}
		case vtwire.ClsTermResp:
			if c.controlAnswered(m) {
				break
			}
			if st := m.U16(8); st != vtwire.StatusSuccess {
				c.log.Info("The NS/VT client refused a terminal control request", "type", m.Type, "status", fmt.Sprintf("%#04x", st))
			}
		default:
			c.log.Debug("Ignored an NS/VT message", "message", m.String())
		}
	}
}

// brk handles the client's break (class 6): the Break key, or ^Y. In
// character mode it is the session's interrupt and a new read follows
// (freevt3k ends its read with the break; TTerm takes the new one in
// place of the pending one). A record read in progress ends with
// termio.ReasonBreak.
func (c *conn) brk(m vtwire.Msg) {
	c.log.Info("The NS/VT client sent a break", "index", m.U16(8))
	char := c.breakReads()
	c.s.Break()
	if char {
		c.s.LD().Special(ldisc.VINTR)
		c.armChar()
	}
}

// terminate ends the session: a Terminate request, then the client's
// answer (or terminateTime); the caller closes the connection.
// refuse sends a terminate request during negotiation, when no reader
// runs to collect the answer, and does not wait for it.
func (c *conn) refuse(reason uint16) {
	c.ending.Store(true)
	if c.send(vtwire.Terminate(c.nextID(), reason)) == nil {
		c.log.Info("Ended the NS/VT session", "reason", vtwire.ReasonText(reason))
	}
}

func (c *conn) terminate(reason uint16) {
	select {
	case <-c.done:
		return
	default:
	}
	c.ending.Store(true)
	if err := c.send(vtwire.Terminate(c.nextID(), reason)); err != nil {
		return
	}
	t := time.NewTimer(terminateTime)
	defer t.Stop()
	select {
	case <-c.terminated:
		c.log.Info("Ended the NS/VT session", "reason", vtwire.ReasonText(reason))
	case <-c.done:
	case <-t.C:
		c.log.Info("The NS/VT client did not answer the terminate request", "after", terminateTime)
	}
}
