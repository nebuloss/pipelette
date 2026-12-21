package termclient

import (
	"bufio"
	"context"
	"net"
	"sync"
)

// Telnet bytes (RFC 854) and the options this client agrees to.
const (
	tIAC  = 255
	tDONT = 254
	tDO   = 253
	tWONT = 252
	tWILL = 251
	tSB   = 250
	tSE   = 240

	optEcho  = 1
	optSGA   = 3
	optTType = 24
	optNAWS  = 31

	ttypeIS   = 0
	ttypeSEND = 1
)

func init() { RegisterProtocol("telnet", telnetProtocol{}) }

// telnetProtocol is telnet: a stream as an NVT (telnetClient), or the
// record channel (telnetrec.go) for a device that needs one.
type telnetProtocol struct{}

func (telnetProtocol) Stream(ctx context.Context, conn net.Conn, t Term) error {
	return runTelnet(ctx, conn, t)
}

func (telnetProtocol) Records(conn net.Conn, id Identity) Records {
	return newTelnetRecords(conn, id)
}

// telnetClient answers the server's offers as a plain terminal does: it
// lets the server echo and drop go-aheads, tells its terminal type and
// size, and refuses the rest. Every request is answered once (a request
// for the state already in force is not answered, RFC 854's loop rule).
type telnetClient struct {
	term string // the TERM announced
	conn net.Conn
	mu   sync.Mutex // writes
	size Size

	// What is in force: options the client does (us) and the server
	// does (them).
	us, them map[byte]bool
}

func runTelnet(ctx context.Context, conn net.Conn, t Term) error {
	c := &telnetClient{conn: conn, size: t.Size, term: t.termType(), us: map[byte]bool{}, them: map[byte]bool{}}
	errc := make(chan error, 2)
	go func() { errc <- c.read(t.Output) }()
	go func() {
		errc <- pump(ctx, t, c.send, func(s Size) {
			c.mu.Lock()
			c.size = s
			on := c.us[optNAWS]
			c.mu.Unlock()
			if on {
				c.naws()
			}
		})
	}()
	return quiet(<-errc)
}

func (c *telnetClient) write(b []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err := c.conn.Write(b)
	return err
}

// send writes typed data, IAC doubled. Enter is CR NUL in NVT unless the
// server is in binary mode, which this client never asks for; xterm.js
// sends a bare CR.
func (c *telnetClient) send(b []byte) error {
	out := make([]byte, 0, len(b)+4)
	for i, x := range b {
		switch {
		case x == tIAC:
			out = append(out, tIAC, tIAC)
		case x == '\r' && (i+1 >= len(b) || b[i+1] != '\n'):
			out = append(out, '\r', 0)
		default:
			out = append(out, x)
		}
	}
	return c.write(out)
}

func (c *telnetClient) naws() error {
	c.mu.Lock()
	s := c.size
	c.mu.Unlock()
	b := []byte{tIAC, tSB, optNAWS}
	for _, v := range []int{s.Cols, s.Rows} {
		hi, lo := byte(v>>8), byte(v)
		for _, x := range []byte{hi, lo} {
			b = append(b, x)
			if x == tIAC {
				b = append(b, tIAC)
			}
		}
	}
	return c.write(append(b, tIAC, tSE))
}

// read parses the server's stream: data to the terminal, commands
// answered.
func (c *telnetClient) read(out func([]byte) error) error {
	r := bufio.NewReader(c.conn)
	var data []byte
	flush := func() error {
		if len(data) == 0 {
			return nil
		}
		err := out(data)
		data = nil
		return err
	}
	lastCR := false // NVT: CR NUL is a bare CR (RFC 854); the NUL is not shown
	for {
		b, err := r.ReadByte()
		if err != nil {
			flush()
			return err
		}
		if b != tIAC {
			cr := lastCR
			lastCR = b == '\r'
			if !(cr && b == 0) {
				data = append(data, b)
			}
			if r.Buffered() == 0 {
				if err := flush(); err != nil {
					return err
				}
			}
			continue
		}
		cmd, err := r.ReadByte()
		if err != nil {
			return err
		}
		switch cmd {
		case tIAC:
			data = append(data, tIAC)
		case tDO, tDONT, tWILL, tWONT:
			opt, err := r.ReadByte()
			if err != nil {
				return err
			}
			if err := flush(); err != nil {
				return err
			}
			if err := c.negotiate(cmd, opt); err != nil {
				return err
			}
		case tSB:
			sub, err := readSub(r)
			if err != nil {
				return err
			}
			if len(sub) >= 2 && sub[0] == optTType && sub[1] == ttypeSEND {
				msg := append([]byte{tIAC, tSB, optTType, ttypeIS}, c.term...)
				if err := c.write(append(msg, tIAC, tSE)); err != nil {
					return err
				}
			}
		default:
			// NOP, GA, DM, AYT...: nothing for a terminal to do.
		}
	}
}

// readSub reads a subnegotiation up to IAC SE, IAC IAC undoubled.
func readSub(r *bufio.Reader) ([]byte, error) {
	var sub []byte
	for {
		b, err := r.ReadByte()
		if err != nil {
			return nil, err
		}
		if b != tIAC {
			sub = append(sub, b)
			continue
		}
		n, err := r.ReadByte()
		if err != nil {
			return nil, err
		}
		if n == tSE {
			return sub, nil
		}
		sub = append(sub, n)
	}
}

func (c *telnetClient) negotiate(cmd, opt byte) error {
	c.mu.Lock()
	var reply []byte
	switch cmd {
	case tDO: // the server asks the client to do opt
		want := opt == optSGA || opt == optTType || opt == optNAWS
		if want != c.us[opt] || !want {
			if want {
				c.us[opt] = true
				reply = []byte{tIAC, tWILL, opt}
			} else {
				reply = []byte{tIAC, tWONT, opt}
			}
		}
	case tDONT:
		if c.us[opt] {
			c.us[opt] = false
			reply = []byte{tIAC, tWONT, opt}
		}
	case tWILL: // the server offers to do opt
		want := opt == optEcho || opt == optSGA
		if want != c.them[opt] || !want {
			if want {
				c.them[opt] = true
				reply = []byte{tIAC, tDO, opt}
			} else {
				reply = []byte{tIAC, tDONT, opt}
			}
		}
	case tWONT:
		if c.them[opt] {
			c.them[opt] = false
			reply = []byte{tIAC, tDONT, opt}
		}
	}
	c.mu.Unlock()
	if reply == nil {
		return nil
	}
	if err := c.write(reply); err != nil {
		return err
	}
	if cmd == tDO && opt == optNAWS && reply[1] == tWILL {
		return c.naws()
	}
	return nil
}
