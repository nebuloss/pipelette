package termclient

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/nebuloss/pipelette/internal/proto/hpvt/vtwire"
	"github.com/nebuloss/pipelette/internal/termio"
)

// The NS/VT client (the Terminal Monitor) behaves as freevt3k does for a
// terminal that is not an HP block-mode terminal (a terminal type other
// than 10): xterm.js is no HP terminal.
//
//   - It answers the host's AM negotiation and sends its TM negotiation
//     request, node name hpvtNode.
//   - Reads are edited here, as freevt3k's driver edits them: echo as
//     the driver control says, Backspace and the line delete (^X, its
//     echo from the AM negotiation) in edited reads, CR (or the
//     unedited line terminator) ends a line and is not in the data, the
//     alternate terminator ends an edited read and is in the data, the
//     count, the timeout, binary reads that take every byte. A read of
//     count 1 (the host's character mode) completes key by key.
//   - Keys typed while no read is pending are kept for the next one
//     (freevt3k with type-ahead).
//   - Writes honour MPE carriage control (termio.CarriageControl, as
//     freevt3k's ProcessCCTL), and a write completion is sent when asked.
//   - Driver mode 2 (block mode) is refused with freevt3k's answer
//     (status 0x1000, mask 0x1000 "driver mode failed"), the other bits
//     of the request applied: the host's forms go on in character mode.
//   - Ctrl-Y is the break (index 1, the system break, as freevt3k's ^Y
//     and TTerm's Break) while the host has enabled it, except in a
//     binary read; it ends the read in progress and drops the keys typed
//     ahead, as freevt3k does.
//   - Backspace sends BS, as an HP terminal's: xterm.js sends DEL.
//   - Terminate is answered, the reason shown, and the session ends.
//   - NS/VT carries no window size: a resize changes nothing, the
//     session is 80x24.

// hpvtNode is the node name the client announces.
const hpvtNode = "PIPELETTE.ADMIN"

// Keys with a meaning for the client.
const (
	keyBreak = vtwire.BreakChar // ^Y
	keyDEL   = 0x7f
	keyBS    = 0x08
)

// errVTEnded: the host terminated the session, and was answered.
var errVTEnded = errors.New("NS/VT session terminated")

type vtClient struct {
	conn net.Conn
	out  func([]byte) error
	wmu  sync.Mutex // one message at a time on the wire

	mu     sync.Mutex
	lastID uint16 // the client's own request ids
	am     vtwire.AMInfo
	breaks bool // the system break is enabled
	// The driver, as the host set it.
	echo     bool
	edited   bool
	binary   bool
	lineTerm byte // ends an unedited read
	altTerm  byte // ends an edited read, kept in the data; 0: none
	read     *vtRead
	ahead    []byte // keys typed while no read was pending
}

// vtRead is the read the host holds.
type vtRead struct {
	req   vtwire.Msg
	r     vtwire.ReadReq
	line  []byte
	timer *time.Timer
}

func init() { RegisterProtocol("hpvt", hpvtProtocol{}) }

// hpvtProtocol is NS/VT: a stream to the device. Its reads are records,
// but the client edits them for a character terminal (above); no client
// device takes NS/VT records (HP block mode is not on the web terminal).
type hpvtProtocol struct{}

func (hpvtProtocol) Stream(ctx context.Context, conn net.Conn, t Term) error {
	return runHPVT(ctx, conn, t)
}

func runHPVT(ctx context.Context, conn net.Conn, t Term) error {
	c := &vtClient{conn: conn, out: t.Output, lineTerm: '\r'}
	errc := make(chan error, 2)
	go func() { errc <- c.run() }()
	// Resizes are dropped: NS/VT has no window size.
	go func() { errc <- pump(ctx, t, c.typed, nil) }()
	err := <-errc
	if errors.Is(err, errVTEnded) {
		return nil
	}
	return quiet(err)
}

func (c *vtClient) send(m vtwire.Msg) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	_, err := c.conn.Write(m.Encode())
	return err
}

// show writes to the terminal.
func (c *vtClient) show(b []byte) {
	if len(b) > 0 {
		c.out(b)
	}
}

// run reads the host's messages and answers them until the end.
func (c *vtClient) run() error {
	r := bufio.NewReader(c.conn)
	for {
		m, err := vtwire.ReadMessage(r)
		if errors.Is(err, vtwire.ErrProtocol) {
			continue
		}
		if err != nil {
			return err
		}
		if err := c.handle(m); err != nil {
			return err
		}
	}
}

func (c *vtClient) handle(m vtwire.Msg) error {
	switch {
	case m.Class == vtwire.ClsEnvReq && m.Type == vtwire.TypAMNeg:
		c.mu.Lock()
		c.am = vtwire.ParseAMNegotiation(m)
		c.echo, c.breaks = c.am.Echo, c.am.Breaks
		c.lastID++
		id := c.lastID
		c.mu.Unlock()
		if err := c.send(vtwire.AMNegotiationReply(m)); err != nil {
			return err
		}
		return c.send(vtwire.TMNegotiationRequest(id, m.Unused, hpvtNode))
	case m.Class == vtwire.ClsEnvResp && m.Type == vtwire.TypTMNeg:
		if st := m.U16(8); st != vtwire.StatusSuccess {
			c.show(fmt.Appendf(nil, "\r\n\x1b[2mNS/VT: the host refused the terminal (status %#04x)\x1b[0m\r\n", st))
			return errVTEnded
		}
	case m.Class == vtwire.ClsEnvReq && m.Type == vtwire.TypTerminate:
		// The reply, then the end (freevt3k exits).
		c.send(vtwire.StatusReply(m, vtwire.StatusSuccess))
		c.show(fmt.Appendf(nil, "\r\n\x1b[2mNS/VT session ended: %s\x1b[0m\r\n", vtwire.ReasonText(m.U16(10))))
		return errVTEnded
	case m.Class == vtwire.ClsTermReq && m.Type == vtwire.TypSetBreak:
		index, on := vtwire.ParseSetBreak(m)
		if index == vtwire.BreakSystem {
			c.mu.Lock()
			c.breaks = on
			c.mu.Unlock()
		}
		return c.send(vtwire.ControlReply(m, vtwire.StatusSuccess, 0))
	case m.Class == vtwire.ClsTermReq && m.Type == vtwire.TypDriverCtl:
		return c.driver(m)
	case m.Class == vtwire.ClsIOReq && m.Type == vtwire.TypWrite:
		flags, data := vtwire.ParseWrite(m)
		if flags&vtwire.WriteCCTL != 0 && len(data) > 0 {
			cc := termio.CarriageControl(data[0])
			if flags&vtwire.WritePrespace != 0 {
				cc |= termio.Pre
			}
			c.show(cc.Frame(data[1:]))
		} else {
			c.show(append([]byte(nil), data...))
		}
		if flags&vtwire.WriteWantCompletion != 0 {
			return c.send(vtwire.StatusReply(m, vtwire.StatusSuccess))
		}
	case m.Class == vtwire.ClsIOReq && m.Type == vtwire.TypRead:
		c.mu.Lock()
		defer c.mu.Unlock()
		// A new read replaces the pending one, which is not completed.
		c.stopRead()
		rd := &vtRead{req: m, r: vtwire.ParseRead(m)}
		c.read = rd
		if rd.r.Timeout > 0 {
			rd.timer = time.AfterFunc(time.Duration(rd.r.Timeout)*time.Second, func() {
				c.mu.Lock()
				defer c.mu.Unlock()
				if c.read == rd {
					c.complete(vtwire.ReasonTimeout, rd.line)
				}
			})
		}
		keys := c.ahead
		c.ahead = nil
		c.keys(keys)
	case m.Class == vtwire.ClsIOReq && (m.Type == vtwire.TypAbort || m.Type == vtwire.TypAbortAlt):
		c.mu.Lock()
		if c.read != nil {
			c.complete(vtwire.ReasonAborted, nil)
		}
		c.mu.Unlock()
		return c.send(vtwire.StatusReply(m, vtwire.StatusSuccess))
	}
	// Anything else (logon info, MPE control, FDC, replies) needs
	// nothing from a terminal.
	return nil
}

// driver applies a terminal driver control request and answers it.
func (c *vtClient) driver(m vtwire.Msg) error {
	d := vtwire.ParseDriver(m)
	c.mu.Lock()
	if d.Mask&vtwire.DriverEcho != 0 {
		// 3 (and TTerm's 2) is on; freevt3k's 2 is "off next".
		c.echo = d.Echo == vtwire.EchoOn
	}
	if d.Mask&vtwire.DriverEditMode != 0 {
		switch d.Edit {
		case vtwire.EditEdited:
			c.edited = true
		case vtwire.EditUnedited:
			c.edited = false
			c.lineTerm = d.Term
			if c.lineTerm == 0 {
				c.lineTerm = '\r'
			}
		case vtwire.EditBinary:
			c.binary = true
		case vtwire.EditNoBinary:
			c.binary = false
		}
	}
	if d.Mask&vtwire.DriverTermChar != 0 {
		c.altTerm = d.Term
	}
	c.mu.Unlock()
	if d.Mask&vtwire.DriverMode != 0 && d.Mode != vtwire.ModeVanilla {
		// Not an HP block-mode terminal: freevt3k's refusal.
		return c.send(vtwire.ControlReply(m, vtwire.StatusBadOp, vtwire.DriverModeFailed))
	}
	return c.send(vtwire.ControlReply(m, vtwire.StatusSuccess, vtwire.DriverEcho))
}

// typed takes keys from the terminal.
func (c *vtClient) typed(b []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, k := range b {
		if k == keyBreak && c.breaks && (c.read == nil || !c.binary) {
			c.keys(b[:i])
			return c.brk()
		}
	}
	c.keys(b)
	return nil
}

// brk sends the break: the read in progress ends, the keys typed ahead
// are dropped (c.mu held).
func (c *vtClient) brk() error {
	c.stopRead()
	c.ahead = nil
	c.lastID++
	return c.send(vtwire.Break(c.lastID, vtwire.BreakSystem))
}

// stopRead forgets the pending read (c.mu held).
func (c *vtClient) stopRead() {
	if c.read != nil && c.read.timer != nil {
		c.read.timer.Stop()
	}
	c.read = nil
}

// complete sends the pending read's completion (c.mu held).
func (c *vtClient) complete(reason uint16, data []byte) {
	rd := c.read
	c.stopRead()
	c.send(vtwire.ReadCompletion(rd.req, reason, data))
}

// keys feeds keys to the pending read, keeping what it does not take
// (c.mu held).
func (c *vtClient) keys(b []byte) {
	var echo []byte
	defer func() { c.show(echo) }()
	for i, k := range b {
		rd := c.read
		if rd == nil {
			c.ahead = append(c.ahead, b[i:]...)
			return
		}
		if k == keyDEL {
			k = keyBS
		}
		limit := max(int(rd.r.Count), 1)
		switch {
		case c.binary:
			rd.line = append(rd.line, k)
		case (c.edited && (k == '\r' || k == '\n')) || (!c.edited && k == c.lineTerm):
			// The end of the line, not in the data. Asked not to echo
			// the LF after the CR, the client echoes the CR alone.
			switch {
			case rd.r.Flags&vtwire.ReadNoCRLF == 0:
				echo = append(echo, '\r', '\n')
			case c.echo:
				echo = append(echo, '\r')
			}
			c.show(echo)
			echo = nil
			c.complete(vtwire.ReasonSuccess, rd.line)
			continue
		case c.edited && c.altTerm != 0 && k == c.altTerm:
			if c.echo {
				echo = append(echo, k)
			}
			c.show(echo)
			echo = nil
			c.complete(vtwire.ReasonBreakRead, append(rd.line, k))
			continue
		case c.edited && (k == keyBS || k == c.am.CharDelete):
			if len(rd.line) > 0 {
				rd.line = rd.line[:len(rd.line)-1]
				if c.echo {
					echo = append(echo, '\b', ' ', '\b')
				}
			}
			continue
		case c.edited && c.am.LineDelete != 0 && k == c.am.LineDelete:
			rd.line = rd.line[:0]
			if c.echo {
				echo = append(echo, c.am.LineDeleteEcho...)
			}
			continue
		default:
			rd.line = append(rd.line, k)
			if c.echo {
				echo = append(echo, k)
			}
		}
		if len(rd.line) >= limit {
			c.show(echo)
			echo = nil
			c.complete(vtwire.ReasonSuccess, rd.line)
		}
	}
}
