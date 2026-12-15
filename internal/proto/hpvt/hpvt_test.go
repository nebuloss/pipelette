package hpvt_test

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/model"
	_ "github.com/nebuloss/pipelette/internal/plugins"
	"github.com/nebuloss/pipelette/internal/plugintest"
	"github.com/nebuloss/pipelette/internal/proto/hpvt"
)

// client is a scripted NS/VT terminal: it replies to the negotiation
// with the worked exchange's bytes, shows write requests (with their
// carriage control), and answers read requests from the keys typed, one
// completion per read. Character reads (count 1) complete key by key;
// record reads (type-ahead flag) are edited as freevt3k's terminal
// driver does: echo, BS and ^X in edited mode, the terminator, binary,
// the count, the timeout. It is written from the wire bytes,
// independently of the package's own encoder.
type client struct {
	t  testing.TB
	nc net.Conn

	mu         sync.Mutex
	cond       *sync.Cond
	screen     bytes.Buffer // what write requests showed
	seen       int
	keys       []byte // typed, not yet sent
	readID     []byte // the pending read's id, nil when none
	readCount  int
	readFlags  uint16
	readTO     int      // the read's timeout, seconds
	line       []byte   // the record read's data so far
	reads      [][]byte // every read request, in order
	readAt     []int    // the screen's length when each read came
	echo       byte     // driver control: 1 off, 3 on
	edit       byte     // 1 edited, 2 unedited
	binary     bool
	term       byte
	mode       byte // driver mode: 1 vanilla, 2 block
	noBlock    bool // refuse block driver mode, as freevt3k with a terminal type other than 10
	myID       uint16
	am         []byte   // the AM negotiation request
	tmReply    []byte   // the host's TM negotiation reply
	control    [][]byte // terminal control requests (class 4), in order
	breakOn    bool
	terminate  []byte // the host's terminate request
	closed     bool
	unexpected []string
}

const nodeName = "PC1.DEV.ORG"

func dial(t testing.TB, addr string) *client {
	t.Helper()
	nc, err := net.DialTimeout("tcp", addr, plugintest.Timeout)
	if err != nil {
		t.Fatal(err)
	}
	c := &client{t: t, nc: nc}
	c.cond = sync.NewCond(&c.mu)
	t.Cleanup(func() { nc.Close() })
	go c.run()
	return c
}

func unhex(s string) []byte {
	b, err := hex.DecodeString(strings.Join(strings.Fields(s), ""))
	if err != nil {
		panic(err)
	}
	return b
}

func (c *client) send(b []byte) {
	if _, err := c.nc.Write(b); err != nil {
		c.t.Logf("client send: %v", err)
	}
}

// run reads the host's messages and answers them.
func (c *client) run() {
	defer func() {
		c.mu.Lock()
		c.closed = true
		c.cond.Broadcast()
		c.mu.Unlock()
	}()
	for {
		var lb [2]byte
		if _, err := io.ReadFull(c.nc, lb[:]); err != nil {
			return
		}
		m := make([]byte, binary.BigEndian.Uint16(lb[:]))
		copy(m, lb[:])
		if _, err := io.ReadFull(c.nc, m[2:]); err != nil {
			return
		}
		c.handle(m)
	}
}

func (c *client) handle(m []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	defer c.cond.Broadcast()
	cls, b4, typ, id := m[3], m[4], m[5], m[6:8]
	switch {
	case m[2] != 2:
		c.unexpected = append(c.unexpected, "protocol id")
	case cls == 0 && typ == 1: // AM negotiation request
		c.am = m
		// AM negotiation reply, then TM negotiation request.
		reply := unhex("00 1a 02 01 00 01 00 00  80 00 80 00 c0 00 00 16  2e f4 06 1e 00 00 00 03 00 03")
		reply[4] = b4
		copy(reply[6:], id)
		c.send(reply)
		c.myID++
		tm := make([]byte, 71)
		copy(tm, unhex("00 47 02 00 00 00 00 00  01 00 00 04 20 20 20 20 20 20"))
		tm[4] = b4
		binary.BigEndian.PutUint16(tm[6:], c.myID)
		binary.BigEndian.PutUint16(tm[18:], uint16(len(nodeName)))
		copy(tm[20:], nodeName)
		c.send(tm)
	case cls == 1 && typ == 0: // TM negotiation reply
		c.tmReply = m
	case cls == 4: // set break, driver control
		c.control = append(c.control, m)
		if typ == 0 && m[8] == 1 {
			c.breakOn = m[9] != 0
		}
		if typ == 1 {
			mask := binary.BigEndian.Uint16(m[8:])
			if mask&0x8000 != 0 {
				c.echo = m[10]
			}
			if mask&0x4000 != 0 {
				switch m[11] {
				case 1, 2:
					c.edit = m[11]
				case 3:
					c.binary = true
				case 4:
					c.binary = false
				}
			}
			if mask&0x1000 != 0 {
				c.term = m[14]
			}
			if mask&0x2000 != 0 {
				if m[12] != 1 && c.noBlock {
					// freevt3k: bad op, "driver mode failed".
					c.send([]byte{0, 12, 2, 5, b4, typ, id[0], id[1], 0x10, 0, 0x10, 0})
					break
				}
				c.mode = m[12]
			}
		}
		r := []byte{0, 10, 2, 5, b4, typ, id[0], id[1], 0x80, 0}
		if typ == 1 {
			r = append(r, 0x80, 0)
			r[1] = 12
		}
		c.send(r)
	case cls == 2 && typ == 1: // write
		flags := binary.BigEndian.Uint16(m[14:])
		n := int(binary.BigEndian.Uint16(m[16:]))
		if flags&^0xc000 != 0 || n != len(m)-18 {
			c.unexpected = append(c.unexpected, "write "+hex.EncodeToString(m[:18]))
		}
		data := m[18:]
		if flags&0x8000 == 0 {
			c.screen.Write(data)
			break
		}
		// Carriage control: the first byte (Intrinsics manual, table
		// 4-10), before the data with prespace (0x4000), after it
		// otherwise.
		move := cctl(data[0])
		if flags&0x4000 != 0 {
			c.screen.WriteString(move)
			c.screen.Write(data[1:])
		} else {
			c.screen.Write(data[1:])
			c.screen.WriteString(move)
		}
	case cls == 2 && typ == 0: // read
		// Character reads: no CR LF echo, no timeout. Record reads:
		// type-ahead (never flags 0 with a timeout, TTerm's trap).
		flags, timeout := binary.BigEndian.Uint16(m[8:]), binary.BigEndian.Uint16(m[12:])
		if flags&^0xa000 != 0 || (flags&0x8000 == 0 && (flags != 0x2000 || timeout != 0)) {
			c.unexpected = append(c.unexpected, "read "+hex.EncodeToString(m))
		}
		c.reads = append(c.reads, m)
		c.readAt = append(c.readAt, c.screen.Len())
		c.readID = append([]byte(nil), id...)
		c.readCount = int(binary.BigEndian.Uint16(m[10:]))
		c.readFlags, c.readTO, c.line = flags, int(timeout), nil
		if c.mode == 2 {
			// freevt3k (terminal type 10) sends its terminal the read
			// trigger at each read.
			c.screen.WriteString("\x11")
		}
		if timeout > 0 {
			rid := binary.BigEndian.Uint16(id)
			time.AfterFunc(time.Duration(timeout)*time.Second, func() {
				c.mu.Lock()
				defer c.mu.Unlock()
				if c.readID != nil && binary.BigEndian.Uint16(c.readID) == rid {
					c.complete(0x0800, c.line)
				}
			})
		}
		c.flush()
	case cls == 0 && typ == 2: // terminate: reply, then disconnect as TTerm does
		c.terminate = m
		c.send([]byte{0, 10, 2, 1, b4, 2, id[0], id[1], 0x80, 0})
		c.nc.Close()
	default:
		c.unexpected = append(c.unexpected, "message "+hex.EncodeToString(m))
	}
}

// cctl is the movement of a carriage-control code, as freevt3k's
// terminal does it.
func cctl(cc byte) string {
	switch {
	case cc == 0o320 || (cc >= 0o100 && cc <= 0o103):
		return ""
	case cc == 0o53:
		return "\r"
	case cc == 0o60:
		return "\r\n\n"
	case cc == 0o55:
		return "\r\n\n\n"
	case cc == 0o61 || cc == 0o300:
		return "\r\f"
	case cc >= 0o200 && cc < 0o300:
		return "\r" + strings.Repeat("\n", int(cc-0o200))
	}
	return "\r\n"
}

// complete sends the pending read's completion (c.mu held).
func (c *client) complete(mask uint16, data []byte) {
	c.completeID(c.readID, mask, data)
	c.readID, c.line = nil, nil
}

// completeID sends a read completion for read id (c.mu held).
func (c *client) completeID(id []byte, mask uint16, data []byte) {
	r := []byte{0, 0, 2, 3, 0, 0, id[0], id[1], 0x80, 0, byte(mask >> 8), byte(mask), 0, 0}
	binary.BigEndian.PutUint16(r[12:], uint16(len(data)))
	r = append(r, data...)
	binary.BigEndian.PutUint16(r, uint16(len(r)))
	c.send(r)
}

// Completion masks.
const (
	compSuccess    = 0x8000
	compBreakRead  = 0x0008
	compTimeout    = 0x0800
	readTypeAhead  = 0x8000
	readNoCRLFFlag = 0x2000
)

// echoed shows what the client's driver echoes (c.mu held).
func (c *client) echoed(s string) {
	if c.echo == 3 {
		c.screen.WriteString(s)
	}
}

// recordKeys edits a record read from the keys typed (c.mu held).
func (c *client) recordKeys() {
	for c.readID != nil && len(c.keys) > 0 {
		k := c.keys[0]
		c.keys = c.keys[1:]
		if c.mode == 2 {
			// Block mode, as freevt3k: the terminal's DC2 is answered
			// locally (home, keyboard locked, DC1); the block ends
			// with the alternate terminator, which is in the data.
			switch {
			case len(c.line) == 0 && k == 0x12:
				c.screen.WriteString("\x1bh\x1bc\x11")
			case k == c.term && c.edit == 1:
				c.complete(compBreakRead, append(c.line, k))
			default:
				c.line = append(c.line, k)
				if len(c.line) >= c.readCount {
					c.complete(compSuccess, c.line)
				}
			}
			continue
		}
		switch {
		case c.binary:
			c.line = append(c.line, k)
		case c.edit == 1 && k == '\r', c.edit != 1 && k == c.term:
			if c.readFlags&readNoCRLFFlag == 0 {
				c.screen.WriteString("\r\n")
			}
			c.complete(compSuccess, c.line)
			continue
		case c.edit == 1 && c.term != 0 && k == c.term:
			c.echoed(string(k))
			c.screen.WriteString("\r")
			c.complete(compBreakRead, append(c.line, k))
			continue
		case c.edit == 1 && (k == 0x08 || k == 0x7f):
			if len(c.line) > 0 {
				c.line = c.line[:len(c.line)-1]
				c.echoed("\b \b")
			}
			continue
		case c.edit == 1 && k == 0x18:
			c.line = nil
			c.echoed("!!!\r\n")
			continue
		default:
			c.line = append(c.line, k)
			c.echoed(string(k))
		}
		if len(c.line) >= c.readCount {
			c.complete(compSuccess, c.line)
		}
	}
}

// flush answers the pending read with the next key, if any (c.mu held).
// A CR ends the line and is not sent: an empty completion.
func (c *client) flush() {
	if c.readID == nil || len(c.keys) == 0 {
		return
	}
	if c.readFlags&readTypeAhead != 0 {
		c.recordKeys()
		return
	}
	if c.readCount != 1 {
		c.unexpected = append(c.unexpected, "read count not 1")
	}
	k := c.keys[0]
	c.keys = c.keys[1:]
	r := []byte{0, 14, 2, 3, 0, 0, c.readID[0], c.readID[1], 0x80, 0, 0x80, 0, 0, 0}
	if k != '\r' {
		r = append(r, k)
		r[1], r[13] = 15, 1
	}
	c.readID = nil
	c.send(r)
}

// Type queues keys; each goes out on the next read request.
func (c *client) Type(s string) {
	c.mu.Lock()
	c.keys = append(c.keys, s...)
	c.flush()
	c.mu.Unlock()
}

// Break sends TTerm's break: class 6, index 1, the client's own id.
func (c *client) Break() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.breakOn {
		c.t.Fatal("break while the host has not enabled it")
	}
	c.myID++
	c.send([]byte{0, 10, 2, 6, 0, 0, byte(c.myID >> 8), byte(c.myID), 0, 1})
	// freevt3k's break ends the read in progress: the host asks again.
	c.readID, c.line = nil, nil
}

// lastRead returns the last read request and how many there were.
func (c *client) lastRead() ([]byte, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.reads) == 0 {
		return nil, 0
	}
	return c.reads[len(c.reads)-1], len(c.reads)
}

// waitRead waits for a read request after the n-th and returns it.
func (c *client) waitRead(n int) []byte {
	c.t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.wait("a read request", func() bool { return len(c.reads) > n })
	return c.reads[len(c.reads)-1]
}

// readAfterSeen waits for the first read request that came after what
// the last Expect saw: the host writes a prompt before it sends the
// read, so a read that came earlier (the character read armed after
// the logon, the line's own read) is not the prompt's.
func (c *client) readAfterSeen() []byte {
	c.t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	var r []byte
	c.wait("a read after the screen seen", func() bool {
		for i, at := range c.readAt {
			if at >= c.seen {
				r = c.reads[i]
				return true
			}
		}
		return false
	})
	return r
}

// wait waits for cond (c.mu held when called) and fails after the kit's
// timeout.
func (c *client) wait(what string, cond func() bool) {
	c.t.Helper()
	deadline := time.Now().Add(plugintest.Timeout)
	timer := time.AfterFunc(plugintest.Timeout, func() {
		c.mu.Lock()
		c.cond.Broadcast()
		c.mu.Unlock()
	})
	defer timer.Stop()
	for !cond() {
		if time.Now().After(deadline) {
			c.t.Fatalf("timed out waiting for %s; screen %q", what, c.screen.Bytes()[c.seen:])
		}
		c.cond.Wait()
	}
}

// Expect waits until s shows on the screen after the previous Expect and
// returns the text up to it.
func (c *client) Expect(s string) string {
	c.t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	var out string
	c.wait("screen "+strconv(s), func() bool {
		rest := c.screen.Bytes()[c.seen:]
		if i := bytes.Index(rest, []byte(s)); i >= 0 {
			out = string(rest[:i+len(s)])
			c.seen += i + len(s)
			return true
		}
		return false
	})
	return out
}

func strconv(s string) string { return `"` + s + `"` }

// ExpectTerminated waits for the host's terminate request and the end of
// the connection, and returns the terminate reason.
func (c *client) ExpectTerminated() int {
	c.t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.wait("terminate", func() bool { return c.closed })
	if c.terminate == nil {
		c.t.Fatalf("closed without a terminate request; screen %q", c.screen.Bytes()[c.seen:])
	}
	return int(binary.BigEndian.Uint16(c.terminate[10:]))
}

func (c *client) checkClean() {
	c.t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.unexpected) > 0 {
		c.t.Errorf("unexpected from the host: %v", c.unexpected)
	}
}

// hello logs on as the test account, TEST of PIPELINE, with HELLO and the
// user password prompt.
func (c *client) hello() {
	c.t.Helper()
	c.Expect("MPE XL:")
	c.Type("HELLO TEST.PIPELINE\r")
	c.Expect("HELLO TEST.PIPELINE\r\nENTER USER (TEST) PASSWORD:")
	c.Type(plugintest.Password + "\r")
}

// signIn logs on and waits for the shell's prompt.
func (c *client) signIn() {
	c.t.Helper()
	c.hello()
	c.Expect(shellPrompt)
}

// shellPrompt is the shell's prompt for the test account.
const shellPrompt = "TEST@pipelette:/$ "

func start(t *testing.T, o hpvt.Options, backend string) string {
	t.Helper()
	return plugintest.Start(t, model.Listener{Proto: "hpvt", Backend: backend, Term: "hp2392", Options: plugintest.Options(t, o)})["hpvt"]
}

func TestNegotiation(t *testing.T) {
	c := dial(t, start(t, hpvt.Options{}, ""))
	c.Expect("MPE XL:")
	c.mu.Lock()
	am, tm, control := c.am, c.tmReply, c.control
	c.mu.Unlock()
	// The host spoke first; what TTerm reads of it: echo off, the
	// delete keys BS and ^X, a safe delete echo style, a line-delete
	// echo string of 5 bytes.
	if len(am) < 42 || am[16] != 0 || am[18] != 0x08 || am[19] >= 4 || am[20] != 0x18 || am[40] != 0 || am[41] != 5 {
		t.Errorf("AM negotiation request: % x", am)
	}
	// The TM negotiation reply accepts the client's request (its id 1).
	if !bytes.Equal(tm, unhex("00 0e 02 01 00 00 00 01  80 00 00 00 00 04")) {
		t.Errorf("TM negotiation reply: % x", tm)
	}
	// System break enabled, then echo off and line editing off (then
	// the logon's record read asks for its own).
	if len(control) < 2 ||
		!bytes.Equal(control[0], unhex("00 0a 02 04 00 00 00 02  01 01")) ||
		!bytes.Equal(control[1], unhex("00 14 02 04 00 01 00 03  c0 00 01 02 00 00 0d 00 00 00 00 00")) {
		t.Errorf("terminal control: % x", control)
	}
	c.checkClean()
}

// The logon is MPE's whatever the emulation: HELLO, then the shell.
func TestLogonAndShell(t *testing.T) {
	c := dial(t, start(t, hpvt.Options{}, ""))
	c.Expect("MPE XL:")
	c.Type("HELLO TEST.PIPELINE\r")
	// The terminal echoes the line; the password is not echoed.
	c.Expect("HELLO TEST.PIPELINE\r\nENTER USER (TEST) PASSWORD:")
	c.Type(plugintest.Password + "\r")
	if got := c.Expect(shellPrompt); strings.Contains(got, plugintest.Password) {
		t.Errorf("password echoed: %q", got)
	}
	c.Type("echo hello\r")
	c.Expect("echo hello\r\nhello\r\n")
	// TERM is the server's setting (not negotiated).
	c.Type("info\r")
	c.Expect("TERM               hp2392\r\n")
	c.Expect("hpvt.node")
	c.Expect(nodeName)
	c.Expect(shellPrompt)
	c.Type("exit\r")
	if r := c.ExpectTerminated(); r != 0 {
		t.Errorf("terminate reason %d", r)
	}
	c.checkClean()
}

func TestPerKeyInput(t *testing.T) {
	c := dial(t, start(t, hpvt.Options{}, ""))
	c.signIn()
	// Each key reaches the shell's line editor at once: it echoes the
	// key before the line is ended.
	c.Type("e")
	c.Expect("e")
	c.Type("cho abx")
	c.Expect("cho abx")
	// Backspace (BS, as HP terminals send it) is the editor's, not the
	// terminal's: the line editing of the client is off.
	c.Type("\bc\r")
	c.Expect("abc\r\n")
	c.checkClean()
}

func TestBreakInterrupts(t *testing.T) {
	c := dial(t, start(t, hpvt.Options{}, ""))
	c.signIn()
	c.Type("sleep 30\r")
	c.Expect("sleep 30\r\n")
	time.Sleep(100 * time.Millisecond)
	c.Break()
	c.Expect(shellPrompt)
	// A read is pending again: keys still arrive.
	c.Type("echo after\r")
	c.Expect("after\r\n")
	c.checkClean()
}

func TestBreakDisabled(t *testing.T) {
	f := false
	c := dial(t, start(t, hpvt.Options{Break: &f}, ""))
	c.Expect("MPE XL:")
	c.mu.Lock()
	am, control, on := c.am, c.control, c.breakOn
	c.mu.Unlock()
	if on || len(control) < 1 || control[0][5] != 1 || binary.BigEndian.Uint16(am[26:]) != 0 {
		t.Errorf("break enabled: AM % x, control % x", am, control)
	}
}

func TestClientEcho(t *testing.T) {
	c := dial(t, start(t, hpvt.Options{Echo: "client"}, ""))
	c.Expect("MPE XL:")
	c.mu.Lock()
	am, control := c.am, c.control
	c.mu.Unlock()
	if am[16] != 1 || control[1][10] != 3 {
		t.Errorf("client echo not asked for: AM % x, driver % x", am, control[1])
	}
	// The logon's lines are record reads: the terminal echoes them
	// whatever the setting (the scripted client shows what it echoed).
	c.Type("HELLO TEST.PIPELINE\r")
	c.Expect("ENTER USER (TEST) PASSWORD:")
	c.Type(plugintest.Password + "\r")
	c.Expect(shellPrompt)
}

func TestNoLoginEcho(t *testing.T) {
	f := false
	c := dial(t, start(t, hpvt.Options{Login: &f, Account: "GUEST"}, "echo"))
	// Synchronise with the echo backend's raw mode, then: exact bytes
	// back, an empty read as CR.
	c.Type("x")
	c.Expect("x")
	c.Type("a\x1b[A\r")
	c.Expect("a\x1b[A\r")
	c.checkClean()
}

// Three failed HELLOs: CIERR 1408's text, then Terminate with reason 6,
// logon failed (VT 32).
func TestLogonFailedTerminates(t *testing.T) {
	c := dial(t, start(t, hpvt.Options{}, ""))
	for i := 0; i < 3; i++ {
		c.Expect("MPE XL:")
		c.Type("HELLO TEST/WRONG.PIPELINE\r")
		c.Expect("INCORRECT PASSWORD. (CIERR 1441)")
	}
	c.Expect("TOO MANY FAILED ATTEMPTS, THIS DEVICE IS NOW DISCONNECTED.")
	if r := c.ExpectTerminated(); r != 6 {
		t.Errorf("terminate reason %d after failed logons", r)
	}
	c.checkClean()
}

func TestClientCloses(t *testing.T) {
	c := dial(t, start(t, hpvt.Options{}, ""))
	c.signIn()
	// TTerm closes the socket without a message; the session ends (the
	// kit fails the test if the server does not stop in time).
	c.nc.Close()
}

func TestNotNSVT(t *testing.T) {
	addr := start(t, hpvt.Options{}, "")
	c := plugintest.Dial(t, addr)
	c.Send("GET / HTTP/1.0\r\n\r\n")
	c.ExpectClosed()
}

func TestOptionErrors(t *testing.T) {
	f := false
	for _, o := range []any{
		map[string]any{"bogus": 1},
		hpvt.Options{Account: "GUEST"}, // an account with the logon on
		hpvt.Options{Login: &f},        // logon off without an account
		hpvt.Options{Echo: "both"},
		map[string]any{"user": "GUEST"},
	} {
		cfg := model.Listener{Proto: "hpvt", Addr: "127.0.0.1:0", Options: plugintest.Options(t, o)}
		if err := plugintest.Prepare(t, cfg); err == nil {
			t.Errorf("options %+v accepted", o)
		}
	}
	for _, o := range []hpvt.Options{{Login: &f, Account: "GUEST"}, {Echo: "client", Break: &f}} {
		cfg := model.Listener{Proto: "hpvt", Addr: "127.0.0.1:0", Options: plugintest.Options(t, o)}
		if err := plugintest.Prepare(t, cfg); err != nil {
			t.Errorf("options %+v: %v", o, err)
		}
	}
}

// A client that refuses the AM negotiation gets a terminate request with
// reason 4, "bad negotiation" (VT error 36, negotiations failed).
func TestBadNegotiationTerminates(t *testing.T) {
	nc, err := net.Dial("tcp", start(t, hpvt.Options{}, ""))
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	nc.SetDeadline(time.Now().Add(plugintest.Timeout))
	read := func() []byte {
		t.Helper()
		h := make([]byte, 2)
		if _, err := io.ReadFull(nc, h); err != nil {
			t.Fatal(err)
		}
		b := make([]byte, binary.BigEndian.Uint16(h))
		copy(b, h)
		if _, err := io.ReadFull(nc, b[2:]); err != nil {
			t.Fatal(err)
		}
		return b
	}
	am := read()
	// AM negotiation reply (class 1, type 1, the request's id), status
	// 0x0001: not success.
	nc.Write([]byte{0, 10, 2, 1, 0, 1, am[6], am[7], 0x00, 0x01})
	m := read()
	if m[3] != 0 || m[5] != 2 {
		t.Fatalf("expected a terminate request, got % x", m)
	}
	if r := binary.BigEndian.Uint16(m[10:]); r != 4 {
		t.Errorf("terminate reason %d, want 4", r)
	}
}
