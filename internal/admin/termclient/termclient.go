// Package termclient is the client side of the admin UI's terminal: it
// speaks a listener's protocol over a connection from server.Connect and
// relays a terminal, the browser's, to it. It has the server's layers
// (client.go): client protocols by name, each giving a byte stream and,
// where the wire has one, a record channel (telnet.go: RFC 854 with
// ECHO, SGA, TTYPE, NAWS, or BINARY and EOR records with TN3270E and
// NEW-ENVIRON; ssh.go: the x/crypto/ssh client with a pty; hpvt.go: an
// HP NS/VT terminal monitor that edits the host's reads; raw TCP, a
// plain byte stream), and client devices by the terminal type's class
// and family: a character terminal passed through to xterm.js, or a
// 3270 or 5250 display drawn on it (block.go, tn3270.go, tn5250.go).
// Other protocols (proxies, small services, FTP) carry no terminal
// session: Supports says which do.
//
// It never opens a connection itself: the connection is given, and it is
// pipelette's own.
package termclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"

	"github.com/nebuloss/pipelette/internal/charset"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/term"
)

// Term is the terminal on the browser side.
type Term struct {
	// Input carries what is typed; closed when the browser goes.
	Input <-chan []byte
	// Resize carries the new size after the first.
	Resize <-chan Size
	// Output sends to the terminal.
	Output func([]byte) error
	// Size is the size at connection.
	Size Size
	// User, when set, is the account the connection is signed in as
	// already (auth.SignedInAddr): SSH logs in as it without a prompt.
	// Resize and Size mean nothing to NS/VT, which has no window size.
	User string
	// TermType is the TERM announced; empty: TermType (xterm-256color).
	TermType string
	// Charset, if set, is the character set the host sends and reads
	// now (the session's, which it follows: auth.SignedInAddr.OnCharset);
	// the browser is UTF-8, so a single-byte set is translated both ways,
	// as a client whose Remote character set is right does. Nil: UTF-8.
	Charset func() *charset.Set
	// CodePage is the EBCDIC code page of an IBM 3270 or 5250 host
	// (internal/ibm/ebcdic); empty: 037.
	CodePage string
}

// translate makes t's Output and Input carry UTF-8 when the host sends
// another set; done ends the input relay.
func (t Term) translate(done <-chan struct{}) Term {
	if t.Charset == nil {
		return t
	}
	single := func() *charset.Set {
		if cs := t.Charset(); cs != nil && !cs.UTF8() {
			return cs
		}
		return nil
	}
	out := t.Output
	t.Output = func(p []byte) error {
		if cs := single(); cs != nil {
			p, _ = cs.DecodeText(nil, p)
		}
		return out(p)
	}
	in := t.Input
	ch := make(chan []byte)
	go func() {
		defer close(ch)
		for p := range in {
			if cs := single(); cs != nil {
				p, _ = cs.Encode(nil, p)
			}
			select {
			case ch <- p:
			case <-done:
				return
			}
		}
	}()
	t.Input = ch
	return t
}

// termType is the TERM t announces.
func (t Term) termType() string {
	if t.TermType != "" {
		return t.TermType
	}
	return TermType
}

// Size is a terminal size in characters.
type Size struct {
	Cols int `json:"cols"`
	Rows int `json:"rows"`
}

// TermType is the TERM the browser terminal (xterm.js) answers to, and
// what is announced unless another is chosen.
const TermType = "xterm-256color"

// Run relays t over conn until either side ends: the client protocol
// of proto carries the client device of t's terminal type (client.go).
func Run(ctx context.Context, proto string, conn net.Conn, t Term) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	defer conn.Close()
	b, err := bind(proto, t.termType())
	if err != nil {
		return fmt.Errorf("termclient: %w", err)
	}
	return quiet(b.device.Run(ctx, Channels{proto: b.proto, conn: conn}, t, b.prof))
}

// The character terminal: the session passes through to xterm.js, text
// translated from the host's character set.
func init() {
	RegisterDevice(plugin.ClassStream, "", ClientDevice{Run: func(ctx context.Context, ch Channels, t Term, _ term.Profile) error {
		return ch.Stream(ctx, t.translate(ctx.Done()))
	}})
	RegisterProtocol("raw", rawProtocol{})
}

// rawProtocol is raw TCP: a byte stream, nothing negotiated.
type rawProtocol struct{}

func (rawProtocol) Stream(ctx context.Context, conn net.Conn, t Term) error {
	return runRaw(ctx, conn, t)
}

// runRaw copies bytes both ways.
func runRaw(ctx context.Context, conn net.Conn, t Term) error {
	errc := make(chan error, 2)
	go func() { errc <- copyOut(conn, t.Output) }()
	go func() { errc <- pump(ctx, t, func(b []byte) error { _, err := conn.Write(b); return err }, nil) }()
	return quiet(<-errc)
}

// copyOut sends what r gives to the terminal.
func copyOut(r io.Reader, out func([]byte) error) error {
	buf := make([]byte, 8192)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			if werr := out(append([]byte(nil), buf[:n]...)); werr != nil {
				return werr
			}
		}
		if err != nil {
			return err
		}
	}
}

// pump hands typed input to send and sizes to resize (if not nil) until
// the browser goes.
func pump(ctx context.Context, t Term, send func([]byte) error, resize func(Size)) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case b, ok := <-t.Input:
			if !ok {
				return io.EOF
			}
			if err := send(b); err != nil {
				return err
			}
		case s := <-t.Resize:
			if resize != nil {
				resize(s)
			}
		}
	}
}

// quiet turns the ordinary ends of a session into nil.
func quiet(err error) error {
	if err == nil || errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) ||
		errors.Is(err, io.ErrClosedPipe) || errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

// lineReader reads lines typed in the terminal, for prompts shown before
// the session starts (SSH's "login as:"). It echoes them itself, or not
// for a password.
type lineReader struct {
	mu   sync.Mutex
	t    Term
	ctx  context.Context
	rest []byte
}

func (lr *lineReader) readLine(echo bool) (string, error) {
	lr.mu.Lock()
	defer lr.mu.Unlock()
	var line []byte
	for {
		for len(lr.rest) > 0 {
			c := lr.rest[0]
			lr.rest = lr.rest[1:]
			switch c {
			case '\r', '\n':
				lr.t.Output([]byte("\r\n"))
				if c == '\r' && len(lr.rest) > 0 && lr.rest[0] == '\n' {
					lr.rest = lr.rest[1:]
				}
				return string(line), nil
			case 0x7f, 0x08:
				if len(line) > 0 {
					line = line[:len(line)-1]
					if echo {
						lr.t.Output([]byte("\b \b"))
					}
				}
			case 0x03, 0x04: // ^C, ^D
				lr.t.Output([]byte("\r\n"))
				return "", io.EOF
			case 0x15: // ^U
				if echo {
					for range line {
						lr.t.Output([]byte("\b \b"))
					}
				}
				line = line[:0]
			default:
				if c >= 0x20 {
					line = append(line, c)
					if echo {
						lr.t.Output([]byte{c})
					}
				}
			}
		}
		select {
		case <-lr.ctx.Done():
			return "", lr.ctx.Err()
		case b, ok := <-lr.t.Input:
			if !ok {
				return "", io.EOF
			}
			lr.rest = append(lr.rest, b...)
		}
	}
}
