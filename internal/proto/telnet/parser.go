package telnet

// Events receives what the Parser finds in the client's byte stream, in
// order.
type Events interface {
	// Data is client data, NVT rules applied; p is only valid during
	// the call.
	Data(p []byte)
	// Command is IAC followed by a command byte other than SB, the
	// negotiation verbs and IAC (NOP, DM, BRK, IP, AO, AYT, EC, EL, GA,
	// EOR, ABORT, SUSP, EOF, a stray SE).
	Command(cmd byte)
	// Negotiate is IAC WILL/WONT/DO/DONT option.
	Negotiate(verb, opt byte)
	// Sub is IAC SB opt ... IAC SE, IAC IAC already undoubled; data is
	// only valid during the call.
	Sub(opt byte, data []byte)
	// Error reports a malformed sequence the parser recovered from.
	Error(msg string)
}

// MaxSub bounds one subnegotiation: longer ones are dropped (the longest
// legitimate ones, NEW-ENVIRON lists and LINEMODE SLC tables, are far
// shorter).
const MaxSub = 8192

type pstate uint8

const (
	psData pstate = iota
	psIAC
	psVerb
	psSBOpt
	psSB
	psSBIAC
)

// Parser splits the client's stream into data, commands, negotiations
// and subnegotiations (RFC 854, RFC 855). It keeps its state across
// Feed calls, so a sequence may be split anywhere.
type Parser struct {
	ev Events
	// Binary reports whether the client transmits in binary (RFC 856):
	// then the NVT CR rules do not apply. It is consulted for every CR,
	// so a negotiation takes effect at the exact point of the stream.
	Binary func() bool

	state    pstate
	verb     byte
	cr       bool
	sbOpt    byte
	sb       []byte
	overflow bool
	data     []byte
}

// NewParser returns a parser delivering to ev.
func NewParser(ev Events) *Parser { return &Parser{ev: ev} }

func (p *Parser) binary() bool { return p.Binary != nil && p.Binary() }

func (p *Parser) flush() {
	if len(p.data) > 0 {
		p.ev.Data(p.data)
		p.data = p.data[:0]
	}
}

// Feed parses the next bytes of the stream.
func (p *Parser) Feed(b []byte) {
	for _, c := range b {
		p.byte(c)
	}
	p.flush()
}

func (p *Parser) byte(c byte) {
	switch p.state {
	case psData:
		if c == IAC {
			p.state = psIAC
			return
		}
		p.dataByte(c)
	case psIAC:
		p.state = psData
		switch {
		case c == IAC:
			p.dataByte(IAC)
		case c == SB:
			p.state = psSBOpt
		case c >= WILL:
			p.verb = c
			p.state = psVerb
		case c >= EOF:
			p.flush()
			p.ev.Command(c)
		default:
			// Not a command. Most likely the client sent a Synch
			// (IAC DM with DM as TCP urgent data) and the socket
			// removed the urgent byte from the stream (no
			// SO_OOBINLINE): the IAC is an orphan. Keep the byte as
			// data rather than lose it.
			p.flush()
			p.ev.Error("Ignored a telnet IAC followed by a data byte")
			p.dataByte(c)
		}
	case psVerb:
		p.state = psData
		p.flush()
		p.ev.Negotiate(p.verb, c)
	case psSBOpt:
		p.sbOpt = c
		p.sb = p.sb[:0]
		p.overflow = false
		p.state = psSB
	case psSB:
		if c == IAC {
			p.state = psSBIAC
			return
		}
		p.sbByte(c)
	case psSBIAC:
		switch c {
		case IAC:
			p.sbByte(IAC)
			p.state = psSB
		case SE:
			p.state = psData
			p.endSub()
		default:
			// RFC 855 only allows IAC IAC and IAC SE inside a
			// subnegotiation. Like BSD telnetd, take the IAC as the
			// end of a subnegotiation whose IAC SE was lost, and
			// process the command.
			p.flush()
			p.ev.Error("Received a telnet command" + CommandName(c) + " inside a subnegotiation")
			p.endSub()
			p.state = psIAC
			p.byte(c)
		}
	}
}

func (p *Parser) dataByte(c byte) {
	if p.cr {
		p.cr = false
		// RFC 854: CR LF is a new line, CR NUL a bare carriage return;
		// both reach the line discipline as CR (which maps CR to NL in
		// canonical mode), as BSD telnetd hands them to the pty.
		if (c == '\n' || c == 0) && !p.binary() {
			return
		}
	}
	if c == '\r' && !p.binary() {
		p.cr = true
	}
	p.data = append(p.data, c)
}

func (p *Parser) sbByte(c byte) {
	if len(p.sb) >= MaxSub {
		p.overflow = true
		return
	}
	p.sb = append(p.sb, c)
}

func (p *Parser) endSub() {
	p.flush()
	if p.overflow {
		p.ev.Error("Dropped a telnet subnegotiation that was too long")
		return
	}
	p.ev.Sub(p.sbOpt, p.sb)
}
