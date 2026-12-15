package telnet

import (
	"fmt"
	"log/slog"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/nebuloss/pipelette/internal/ldisc"
	"github.com/nebuloss/pipelette/internal/session"
)

// Conn is one telnet connection: the option state (RFC 1143), the
// handlers of the registered options, and the session it feeds. Handlers
// receive it to answer the client.
//
// Locking: everything about negotiation runs under one lock (taken by
// the reader goroutine for each command, and by the idle hook); handler
// methods are called with it held, and the Conn methods they call
// expect it held. Client data goes to the session without it.
type Conn struct {
	mu       sync.Mutex
	nc       net.Conn
	w        *writer
	s        *session.Session
	log      *slog.Logger
	q        [256][2]qside
	opts     map[byte]Option
	handlers map[byte]Handler
	offered  map[byte][2]bool
	unknown  map[byte]bool
	binIn    atomic.Bool
	kick     chan struct{}
	ao       bool
	rec      records // block mode (records.go)
	envRaw   map[string]string
}

func newConn(nc net.Conn, offers []Option) *Conn {
	c := &Conn{
		nc:       nc,
		w:        &writer{w: nc},
		opts:     map[byte]Option{},
		handlers: map[byte]Handler{},
		offered:  map[byte][2]bool{},
		unknown:  map[byte]bool{},
		kick:     make(chan struct{}, 1),
	}
	// The options turned on (Settings can turn one off: then it is
	// refused as an unknown one).
	for _, n := range Options.Names() {
		if o, _, err := Options.Lookup(n); err == nil {
			c.opts[o.Code] = o
		}
	}
	for _, o := range offers {
		c.offered[o.Code] = [2]bool{o.OfferUs, o.OfferHim}
	}
	return c
}

// attach binds the session and builds the option handlers.
func (c *Conn) attach(s *session.Session) {
	c.s = s
	c.log = s.Log()
	codes := make([]int, 0, len(c.opts))
	for code := range c.opts {
		codes = append(codes, int(code))
	}
	sort.Ints(codes)
	for _, code := range codes {
		if o := c.opts[byte(code)]; o.New != nil {
			c.handlers[byte(code)] = o.New(c)
		}
	}
}

// Session is the session the connection feeds.
func (c *Conn) Session() *session.Session { return c.s }

// Log is the session's logger.
func (c *Conn) Log() *slog.Logger { return c.log }

// State is the RFC 1143 state of one side of an option.
func (c *Conn) State(side Side, code byte) QState { return c.q[code][side].state }

// Enabled reports whether an option is enabled (state YES) on one side.
func (c *Conn) Enabled(side Side, code byte) bool { return c.q[code][side].state == QYes }

// Handler returns the handler of another option, for options that work
// together (ENVIRON defers to NEW-ENVIRON).
func (c *Conn) Handler(code byte) Handler { return c.handlers[code] }

// Request asks for an option to be enabled or disabled on one side,
// through the Q method: asking twice, or while a negotiation is under
// way, never sends a second request.
func (c *Conn) Request(side Side, code byte, on bool) {
	q := &c.q[code][side]
	before := q.state == QYes
	var r reply
	var err string
	if on {
		r, err = q.askYes()
	} else {
		r, err = q.askNo()
	}
	if err != "" {
		c.log.Debug("Asked for a telnet option", "option", OptionName(code), "side", side.String(), "on", on, "note", err)
	}
	c.sendReply(side, code, r)
	c.after(side, code, before)
}

// Forget sets one side of an option back to NO without sending anything.
// TIMING-MARK uses it: each DO TIMING-MARK must be answered, so the
// option cannot stay YES (RFC 860).
func (c *Conn) Forget(side Side, code byte) {
	q := &c.q[code][side]
	before := q.state == QYes
	q.state, q.queue = QNo, false
	c.after(side, code, before)
}

// SendSub sends IAC SB code data IAC SE, doubling IAC in data (RFC 855).
func (c *Conn) SendSub(code byte, data ...byte) {
	b := make([]byte, 0, len(data)+6)
	b = append(b, IAC, SB, code)
	for _, x := range data {
		if x == IAC {
			b = append(b, IAC)
		}
		b = append(b, x)
	}
	b = append(b, IAC, SE)
	c.log.Debug("Sent a telnet subnegotiation", "option", OptionName(code), "data", fmt.Sprintf("% x", data))
	c.send(b)
}

// SendCommand sends IAC cmd.
func (c *Conn) SendCommand(cmd byte) {
	c.log.Debug("Sent telnet data", "command", CommandName(cmd))
	c.send([]byte{IAC, cmd})
}

// SetEnvRaw keeps the value a client sent for a variable the session
// environment shows only in a display form: RFC 4777's binary seed and
// its password (or password substitute), which must not reach logs or
// the admin UI. Called with the negotiation lock held.
func (c *Conn) SetEnvRaw(name, value string) {
	if c.envRaw == nil {
		c.envRaw = map[string]string{}
	}
	c.envRaw[name] = value
}

// EnvRaw returns a value kept by SetEnvRaw. Called with the negotiation
// lock held.
func (c *Conn) EnvRaw(name string) (string, bool) {
	v, ok := c.envRaw[name]
	return v, ok
}

// SetFact records a negotiated item as "telnet.<key>".
func (c *Conn) SetFact(key, value string) { c.s.SetFact("telnet."+key, value) }

// Logout ends the session and the connection (LOGOUT, RFC 727).
func (c *Conn) Logout(reason string) {
	c.log.Info("The telnet client logged out (LOGOUT)", "reason", reason)
	c.s.Close(reason)
	c.nc.Close()
}

func (c *Conn) send(b []byte) {
	if err := c.w.command(b); err != nil {
		c.log.Debug("Could not send telnet data", "err", err)
	}
}

var verbs = [2][3]byte{
	Us:  {0, WILL, WONT},
	Him: {0, DO, DONT},
}

func (c *Conn) sendReply(side Side, code byte, r reply) {
	if r == sendNone {
		return
	}
	v := verbs[side][r]
	c.log.Debug("Sent telnet data", "verb", CommandName(v), "option", OptionName(code))
	c.send([]byte{IAC, v, code})
}

// after notifies a change of enabled state and records it.
func (c *Conn) after(side Side, code byte, before bool) {
	now := c.q[code][side].state == QYes
	if _, known := c.opts[code]; known {
		c.SetFact(OptionName(code), fmt.Sprintf("server=%s client=%s", c.q[code][Us].state, c.q[code][Him].state))
	}
	defer func() {
		for _, h := range c.sortedHandlers() {
			if o, ok := h.(Observer); ok {
				o.Observe(code, side, c.q[code][side].state)
			}
		}
	}()
	if before == now {
		return
	}
	c.log.Info("Negotiated a telnet option", "option", OptionName(code), "side", side.String(), "enabled", now)
	if code == OptBinary {
		// The NVT rules belong to the core (RFC 854, RFC 856).
		if side == Us {
			c.w.setBinary(now)
		} else {
			c.binIn.Store(now)
		}
	}
	if h := c.handlers[code]; h != nil {
		h.Changed(side, now)
	}
}

// negotiate handles a received WILL, WONT, DO or DONT.
func (c *Conn) negotiate(verb, code byte) {
	side := Him
	if verb == DO || verb == DONT {
		side = Us
	}
	c.log.Debug("Received telnet data", "verb", CommandName(verb), "option", OptionName(code))
	o, known := c.opts[code]
	accept := o.AcceptUs
	if side == Him {
		accept = o.AcceptHim
	}
	agree := known && o.Refused == "" && (accept || c.offered[code][side])
	q := &c.q[code][side]
	before := q.state == QYes
	wasNo := q.state == QNo
	var r reply
	var err string
	if verb == WILL || verb == DO {
		r, err = q.recvYes(agree)
	} else {
		r, err = q.recvNo()
	}
	if err != "" {
		c.log.Warn("A telnet option negotiation failed", "option", OptionName(code), "side", side.String(), "error", err)
	}
	if (verb == WILL || verb == DO) && wasNo && !agree {
		switch {
		case !known:
			c.unknown[code] = true
			list := make([]string, 0, len(c.unknown))
			for k := range c.unknown {
				list = append(list, strconv.Itoa(int(k)))
			}
			sort.Strings(list)
			c.SetFact("refused", strings.Join(list, ","))
			c.log.Info("Refused a telnet option", "option", code, "verb", CommandName(verb), "reason", "unknown option")
		case o.Refused != "":
			c.log.Info("Refused a telnet option", "option", OptionName(code), "verb", CommandName(verb), "reason", o.Refused)
			c.SetFact(OptionName(code), "refused")
		default:
			c.log.Info("Refused a telnet option", "option", OptionName(code), "verb", CommandName(verb), "reason", "not offered on this side")
		}
	}
	c.sendReply(side, code, r)
	c.after(side, code, before)
}

// sub dispatches a subnegotiation.
func (c *Conn) sub(code byte, data []byte) {
	c.log.Debug("Received a telnet subnegotiation", "option", OptionName(code), "data", fmt.Sprintf("% x", data))
	h := c.handlers[code]
	if h == nil || (!c.Enabled(Us, code) && !c.Enabled(Him, code)) {
		// RFC 855: subnegotiation only follows an agreement.
		c.log.Debug("Ignored a telnet subnegotiation", "option", OptionName(code), "reason", "option not enabled")
		return
	}
	h.Sub(data)
}

// command handles the RFC 854 (and RFC 1184 section 2.5) commands.
func (c *Conn) command(cmd byte) {
	c.log.Debug("Received a telnet command", "command", CommandName(cmd))
	ld := c.s.LD()
	switch cmd {
	case BRK:
		c.s.Break()
	case IP:
		ld.Special(ldisc.VINTR)
	case ABORT:
		ld.Special(ldisc.VQUIT)
	case SUSP:
		ld.Special(ldisc.VSUSP)
	case EOF:
		ld.Special(ldisc.VEOF)
	case EC:
		ld.Special(ldisc.VERASE)
	case EL:
		ld.Special(ldisc.VKILL)
	case AO:
		// RFC 854: let the program run on without showing its
		// output, until it waits for input again (see idle); then
		// "send a Synch to the user". A program already waiting has
		// no output to abort. The Synch's DM goes in band, without
		// TCP urgent mode (see CONFORMANCE.md).
		if !ld.Waiting() {
			ld.SetDiscard(true)
			c.ao = true
		}
		c.SendCommand(DM)
	case AYT:
		if _, err := c.w.Write([]byte("\r\n" + aytReply + "\r\n")); err != nil {
			c.log.Debug("Could not answer a telnet Are You There", "err", err)
		}
	case EOR:
		// Record mode (records.go): the end of a block-mode record.
		// Otherwise RFC 885 treats it as a NOP.
		c.recordEnd()
	case DM, NOP, GA, SE:
		// DM: TCP urgent data is not readable portably, so a Synch
		// is only its DM, a no-op (RFC 854: "when in normal mode, a
		// DM is a no operation"). EOR marks a record end the line
		// discipline has no use for (RFC 885 says to treat it as a
		// NOP when the option is off).
	}
}

// idle runs when the program waits for input.
func (c *Conn) idle() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ao {
		c.ao = false
		c.s.LD().SetDiscard(false)
	}
	for _, h := range c.sortedHandlers() {
		if i, ok := h.(Idler); ok {
			i.Idle()
		}
	}
	// RFC 885: EOR marks the end of what the program sent; RFC 854 and
	// RFC 858: without SUPPRESS-GO-AHEAD, GA tells the client it may
	// transmit.
	if c.Enabled(Us, OptEOR) {
		c.SendCommand(EOR)
	}
	if !c.Enabled(Us, OptSGA) {
		c.SendCommand(GA)
	}
}

func (c *Conn) sortedHandlers() []Handler {
	codes := make([]int, 0, len(c.handlers))
	for k := range c.handlers {
		codes = append(codes, int(k))
	}
	sort.Ints(codes)
	out := make([]Handler, len(codes))
	for i, k := range codes {
		out[i] = c.handlers[byte(k)]
	}
	return out
}

// offer sends the initial requests.
func (c *Conn) offer(order []Option) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, o := range order {
		if o.OfferUs {
			c.Request(Us, o.Code, true)
		}
		if o.OfferHim {
			c.Request(Him, o.Code, true)
		}
	}
}

// settled reports whether every offer got its answer and no handler is
// still busy.
func (c *Conn) settled() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for code := range c.offered {
		for _, q := range c.q[code] {
			if q.state == QWantYes || q.state == QWantNo {
				return false
			}
		}
	}
	for _, h := range c.handlers {
		if b, ok := h.(Busy); ok && b.Busy() {
			return false
		}
	}
	return true
}

func (c *Conn) poke() {
	select {
	case c.kick <- struct{}{}:
	default:
	}
}

// events adapts the parser's callbacks to the connection.
type events struct{ c *Conn }

func (e events) Data(p []byte) {
	if !e.c.recordData(p) {
		e.c.s.Input(p)
	}
}

func (e events) Command(cmd byte) {
	e.c.mu.Lock()
	e.c.command(cmd)
	e.c.mu.Unlock()
	e.c.poke()
}

func (e events) Negotiate(verb, opt byte) {
	e.c.mu.Lock()
	e.c.negotiate(verb, opt)
	e.c.mu.Unlock()
	e.c.poke()
}

func (e events) Sub(opt byte, data []byte) {
	e.c.mu.Lock()
	e.c.sub(opt, data)
	e.c.mu.Unlock()
	e.c.poke()
}

func (e events) Error(msg string) { e.c.log.Warn("Telnet protocol error", "error", msg) }

// read feeds the parser until the client goes away.
func (c *Conn) read() {
	defer c.s.Close("client closed")
	p := NewParser(events{c})
	p.Binary = c.binIn.Load
	buf := make([]byte, 4096)
	for {
		n, err := c.nc.Read(buf)
		if n > 0 {
			p.Feed(buf[:n])
		}
		if err != nil {
			return
		}
	}
}
