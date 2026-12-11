// Package kexlog reads, without changing anything, what an SSH client
// offers before encryption starts: its identification string (RFC 4253
// section 4.2) and its first SSH_MSG_KEXINIT (section 7.1), both sent in
// clear text. The SSH library reports what was chosen; this reports what
// the client proposed, which is what a client test needs.
//
// It is a parser of two clear-text messages, not a cryptographic
// component: nothing here touches keys or encrypted data.
package kexlog

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net"
	"strings"
	"sync"
)

// MaxCapture bounds what is copied before giving up (version line plus
// the first packet; RFC 4253 section 6.1 caps packets at 35000 bytes).
const MaxCapture = 40000

const msgKexInit = 20

// Offer is what the client proposed.
type Offer struct {
	ClientVersion   string
	Kex             []string
	HostKeys        []string
	CiphersC2S      []string
	CiphersS2C      []string
	MACsC2S         []string
	MACsS2C         []string
	CompressionC2S  []string
	CompressionS2C  []string
	LanguagesC2S    []string
	LanguagesS2C    []string
	FirstKexFollows bool
}

// ErrMalformed means the client's opening did not parse.
var ErrMalformed = errors.New("kexlog: malformed client opening")

// Parse reads a client opening. complete is false while more bytes are
// needed.
func Parse(b []byte) (o Offer, complete bool, err error) {
	// The identification line ends with CR LF (RFC 4253 4.2); a bare LF
	// is accepted, as OpenSSH does.
	i := bytes.IndexByte(b, '\n')
	if i < 0 {
		if len(b) > 255 {
			return o, false, ErrMalformed
		}
		return o, false, nil
	}
	o.ClientVersion = strings.TrimRight(string(b[:i]), "\r")
	if !strings.HasPrefix(o.ClientVersion, "SSH-") {
		return o, false, ErrMalformed
	}
	p := b[i+1:]
	if len(p) < 5 {
		return o, false, nil
	}
	plen := binary.BigEndian.Uint32(p)
	if plen < 5 || plen > 35000 {
		return o, false, ErrMalformed
	}
	if uint32(len(p)-4) < plen {
		return o, false, nil
	}
	pad := int(p[4])
	if pad >= int(plen) {
		return o, false, ErrMalformed
	}
	payload := p[5 : 4+int(plen)-pad]
	if len(payload) < 17 || payload[0] != msgKexInit {
		return o, false, ErrMalformed
	}
	r := payload[17:]
	lists := []*[]string{&o.Kex, &o.HostKeys, &o.CiphersC2S, &o.CiphersS2C, &o.MACsC2S, &o.MACsS2C,
		&o.CompressionC2S, &o.CompressionS2C, &o.LanguagesC2S, &o.LanguagesS2C}
	for _, l := range lists {
		if len(r) < 4 {
			return o, false, ErrMalformed
		}
		n := binary.BigEndian.Uint32(r)
		r = r[4:]
		if uint32(len(r)) < n {
			return o, false, ErrMalformed
		}
		if n > 0 {
			*l = strings.Split(string(r[:n]), ",")
		}
		r = r[n:]
	}
	if len(r) < 1 {
		return o, false, ErrMalformed
	}
	o.FirstKexFollows = r[0] != 0
	return o, true, nil
}

// Conn copies what the client sends until the offer is parsed.
type Conn struct {
	net.Conn
	mu       sync.Mutex
	buf      []byte
	done     bool
	offer    *Offer
	err      error
	onResult func(Offer, error)
}

// Wrap returns conn with capture; onResult (optional) is called once,
// from the reading goroutine, with the offer or the parse error.
func Wrap(conn net.Conn, onResult func(Offer, error)) *Conn {
	return &Conn{Conn: conn, onResult: onResult}
}

func (c *Conn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.capture(p[:n])
	}
	return n, err
}

func (c *Conn) capture(p []byte) {
	c.mu.Lock()
	if c.done {
		c.mu.Unlock()
		return
	}
	c.buf = append(c.buf, p...)
	o, complete, err := Parse(c.buf)
	if err == nil && !complete && len(c.buf) < MaxCapture {
		c.mu.Unlock()
		return
	}
	if err == nil && !complete {
		err = ErrMalformed
	}
	c.done, c.buf, c.err = true, nil, err
	if err == nil {
		c.offer = &o
	}
	cb := c.onResult
	c.mu.Unlock()
	if cb != nil {
		cb(o, err)
	}
}

// Offer returns the parsed offer once available.
func (c *Conn) Offer() (Offer, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.offer == nil {
		return Offer{}, false
	}
	return *c.offer, true
}
