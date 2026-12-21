package termclient

import (
	"bufio"
	"net"
	"strings"
	"sync"
	"sync/atomic"
)

// telnetRecords is telnet's record channel: BINARY and EOR both ways
// (RFC 856, RFC 885), the terminal type (RFC 1091), records ended by IAC
// EOR with IAC doubled. What the device says in its Identity adds two
// options: TN3270E (RFC 2355: the device type asked, no functions, the
// five-byte header on every record) when it names a device type, and
// NEW-ENVIRON (RFC 1572: its values, answered to SEND) when it gives an
// environment. The device sees records without framing.
type telnetRecords struct {
	conn     net.Conn
	id       Identity
	mu       sync.Mutex // writes, us and them, lu
	us, them map[byte]bool
	// records, and text sent before record mode (a host that refused
	// the terminal), go to the caller.
	recs chan []byte
	text chan []byte

	// TN3270E, set by the reader.
	eMode   atomic.Bool // functions agreed: records carry the header
	refused atomic.Bool // the host rejected the device type
	lu      string      // the device name the host connected
	seqMu   sync.Mutex
	seq     uint16
}

const (
	optBinary = 0
	optEOR    = 25
	tEOR      = 239
)

// TN3270E (RFC 2355 section 8).
const (
	optTN3270E = 40

	eDeviceType = 2
	eFunctions  = 3
	eIs         = 4
	eReject     = 6
	eRequest    = 7
	eSend       = 8
	eConnect    = 1

	dt3270Data = 0x00
)

// NEW-ENVIRON (RFC 1572).
const (
	optNewEnviron = 39
	envIS         = 0
	envSEND       = 1
	envVAR        = 0
	envVALUE      = 1
	envESC        = 2
	envUSERVAR    = 3
)

func newTelnetRecords(conn net.Conn, id Identity) *telnetRecords {
	return &telnetRecords{conn: conn, id: id, us: map[byte]bool{}, them: map[byte]bool{},
		recs: make(chan []byte, 16), text: make(chan []byte, 16)}
}

func (c *telnetRecords) Recv() <-chan []byte { return c.recs }
func (c *telnetRecords) Text() <-chan []byte { return c.text }

// DeviceName is the LU name of a TN3270E session.
func (c *telnetRecords) DeviceName() string {
	if !c.eMode.Load() {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lu
}

func (c *telnetRecords) write(b []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err := c.conn.Write(b)
	return err
}

// Send sends a record: the TN3270E header (3270-DATA) when it is on,
// IAC doubled, IAC EOR at the end.
func (c *telnetRecords) Send(rec []byte) error {
	return c.write(append(escapeIAC(c.frame(rec)), tIAC, tEOR))
}

// frame adds the TN3270E header when it is on.
func (c *telnetRecords) frame(rec []byte) []byte {
	if !c.eMode.Load() {
		return rec
	}
	c.seqMu.Lock()
	defer c.seqMu.Unlock()
	out := append([]byte{dt3270Data, 0, 0, byte(c.seq >> 8), byte(c.seq)}, rec...)
	c.seq++
	return out
}

// escapeIAC doubles IAC.
func escapeIAC(b []byte) []byte {
	out := make([]byte, 0, len(b)+8)
	for _, x := range b {
		out = append(out, x)
		if x == tIAC {
			out = append(out, tIAC)
		}
	}
	return out
}

// sendSub sends IAC SB opt data IAC SE, IAC doubled.
func (c *telnetRecords) sendSub(opt byte, data []byte) error {
	return c.write(append(append([]byte{tIAC, tSB, opt}, escapeIAC(data)...), tIAC, tSE))
}

// recordMode reports whether records are on: EOR both ways.
func (c *telnetRecords) recordMode() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.us[optEOR] && c.them[optEOR]
}

// Run parses the server's stream until it ends; it closes recs and text.
func (c *telnetRecords) Run() error {
	defer close(c.recs)
	defer close(c.text)
	r := bufio.NewReader(c.conn)
	var data []byte
	for {
		b, err := r.ReadByte()
		if err != nil {
			return err
		}
		if b != tIAC {
			data = append(data, b)
			if !c.recordMode() && r.Buffered() == 0 {
				c.text <- data
				data = nil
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
		case tEOR:
			rec := data
			data = nil
			if c.eMode.Load() {
				// RFC 2355: 3270-DATA is the device's; the other data
				// types (responses, NVT, SSCP-LU) carry nothing for it.
				if len(rec) < 5 || rec[0] != dt3270Data {
					continue
				}
				rec = rec[5:]
			}
			c.recs <- rec
		case tDO, tDONT, tWILL, tWONT:
			opt, err := r.ReadByte()
			if err != nil {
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
			if len(sub) == 0 {
				continue
			}
			if err := c.sub(sub[0], sub[1:]); err != nil {
				return err
			}
		}
	}
}

// will says whether the client agrees to do opt when the server asks.
func (c *telnetRecords) will(opt byte) bool {
	switch opt {
	case optBinary, optEOR, optTType, optSGA:
		return true
	case optTN3270E:
		return c.id.DeviceType != "" && !c.refused.Load()
	case optNewEnviron:
		return c.id.Environ != nil
	}
	return false
}

func (c *telnetRecords) negotiate(cmd, opt byte) error {
	c.mu.Lock()
	var reply []byte
	switch cmd {
	case tDO:
		want := c.will(opt)
		if want != c.us[opt] || !want {
			c.us[opt] = want
			if want {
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
	case tWILL:
		want := opt == optBinary || opt == optEOR || opt == optSGA
		if want != c.them[opt] || !want {
			c.them[opt] = want
			if want {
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
	return c.write(reply)
}

// sub answers a subnegotiation.
func (c *telnetRecords) sub(opt byte, d []byte) error {
	switch {
	case opt == optTType && len(d) >= 1 && d[0] == ttypeSEND:
		return c.sendSub(optTType, append([]byte{ttypeIS}, c.id.TermType...))
	case opt == optNewEnviron && c.id.Environ != nil && len(d) > 0 && d[0] == envSEND:
		// Every value, whatever the SEND names.
		return c.sendSub(optNewEnviron, encodeEnviron(c.id.Environ))
	case opt == optTN3270E && c.id.DeviceType != "":
		return c.tn3270e(d)
	}
	return nil
}

// tn3270e answers TN3270E's negotiation: the device type, no functions.
// A rejected device type turns TN3270E off: the host goes on in classic
// TN3270.
func (c *telnetRecords) tn3270e(d []byte) error {
	if len(d) < 2 {
		return nil
	}
	switch {
	case d[0] == eSend && d[1] == eDeviceType:
		return c.sendSub(optTN3270E, append([]byte{eDeviceType, eRequest}, c.id.DeviceType...))
	case d[0] == eDeviceType && d[1] == eIs:
		rest := d[2:]
		if i := strings.IndexByte(string(rest), eConnect); i >= 0 {
			c.mu.Lock()
			c.lu = string(rest[i+1:])
			c.mu.Unlock()
		}
		return c.sendSub(optTN3270E, []byte{eFunctions, eRequest})
	case d[0] == eDeviceType && d[1] == eReject:
		c.refused.Store(true)
		c.mu.Lock()
		c.us[optTN3270E] = false
		c.mu.Unlock()
		return c.write([]byte{tIAC, tWONT, optTN3270E})
	case d[0] == eFunctions && d[1] == eRequest:
		// A counter-proposal: none was asked, so none is taken.
		c.eMode.Store(true)
		return c.sendSub(optTN3270E, []byte{eFunctions, eIs})
	case d[0] == eFunctions && d[1] == eIs:
		c.eMode.Store(true)
	}
	return nil
}

// encodeEnviron is NEW-ENVIRON's IS: each value VAR or USERVAR, its
// name, VALUE and the value, the bytes that are codes escaped.
func encodeEnviron(vars []EnvVar) []byte {
	b := []byte{envIS}
	for _, v := range vars {
		kind := byte(envVAR)
		if v.User {
			kind = envUSERVAR
		}
		b = append(append(b, kind), v.Name...)
		b = append(b, envVALUE)
		for _, x := range []byte(v.Value) {
			if x <= envUSERVAR {
				b = append(b, envESC)
			}
			b = append(b, x)
		}
	}
	return b
}
