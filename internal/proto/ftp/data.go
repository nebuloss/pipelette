package ftp

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nebuloss/pipelette/internal/vfs"
)

// acceptTime bounds the wait for the client's data connection after PASV
// or EPSV.
const acceptTime = 30 * time.Second

// dataIdle bounds a data connection that moves nothing.
const dataIdle = 2 * time.Minute

// passive is a data port waiting for its one connection.
type passive struct {
	ln   net.Listener
	port int
	ch   chan accepted // one value, always
}

type accepted struct {
	c   net.Conn
	err error
}

// listenPassive opens a listener on ip, on a port of the range if one is
// set.
func (h *handler) listenPassive(ip net.IP) (net.Listener, error) {
	host := ip.String()
	if h.lo == 0 {
		return net.Listen("tcp", net.JoinHostPort(host, "0"))
	}
	n := h.hi - h.lo + 1
	start := rand.IntN(n)
	for i := 0; i < n; i++ {
		port := h.lo + (start+i)%n
		if ln, err := net.Listen("tcp", net.JoinHostPort(host, fmt.Sprint(port))); err == nil {
			return ln, nil
		}
	}
	return nil, fmt.Errorf("no free port in %d-%d", h.lo, h.hi)
}

// openPassive replaces any waiting data port with a new one on the
// control connection's local address.
func (c *conn) openPassive() (*passive, error) {
	c.closePassive()
	ip := ipOf(c.c.LocalAddr())
	if ip == nil {
		return nil, errors.New("the control connection has no IP address")
	}
	ln, err := c.h.listenPassive(ip)
	if err != nil {
		return nil, err
	}
	p := &passive{ln: ln, port: ln.Addr().(*net.TCPAddr).Port, ch: make(chan accepted, 1)}
	go p.accept(ipOf(c.c.RemoteAddr()), c.log)
	c.pasv = p
	c.log.Debug("Opened a passive FTP data port", "port", p.port)
	return p, nil
}

// accept takes the first connection from want within acceptTime, and
// refuses any from elsewhere, so no other host can take the data
// (the port-stealing advice of RFC 2577).
func (p *passive) accept(want net.IP, log *slog.Logger) {
	defer p.ln.Close()
	if tl, ok := p.ln.(*net.TCPListener); ok {
		tl.SetDeadline(time.Now().Add(acceptTime))
	}
	for {
		nc, err := p.ln.Accept()
		if err != nil {
			p.ch <- accepted{err: err}
			return
		}
		if ip := ipOf(nc.RemoteAddr()); want == nil || !ip.Equal(want) {
			log.Warn("Refused an FTP data connection from another address", "from", nc.RemoteAddr().String(), "port", p.port)
			nc.Close()
			continue
		}
		p.ch <- accepted{c: nc}
		return
	}
}

// discard closes a data port that no transfer took.
func (p *passive) discard() {
	p.ln.Close()
	go func() {
		if a := <-p.ch; a.c != nil {
			a.c.Close()
		}
	}()
}

func (c *conn) closePassive() {
	if c.pasv != nil {
		c.pasv.discard()
		c.pasv = nil
	}
}

func (c *conn) cmdPasv(string) {
	if c.epsvAll {
		c.reply(503, "Only EPSV after EPSV ALL.")
		return
	}
	announce := c.h.pasvIP
	if announce == nil {
		if ip := ipOf(c.c.LocalAddr()); ip != nil {
			announce = ip.To4()
		}
		if announce == nil {
			c.reply(425, "PASV gives IPv4 addresses only: use EPSV.")
			return
		}
	}
	p, err := c.openPassive()
	if err != nil {
		c.log.Warn("Could not open a passive FTP data port", "err", err)
		c.reply(425, "Cannot open a passive data port.")
		return
	}
	c.reply(227, fmt.Sprintf("Entering Passive Mode (%d,%d,%d,%d,%d,%d).",
		announce[0], announce[1], announce[2], announce[3], p.port>>8, p.port&0xFF))
}

// cmdEpsv (RFC 2428 3): an optional network protocol (1 IPv4, 2 IPv6),
// or ALL.
func (c *conn) cmdEpsv(arg string) {
	family := "2"
	if ip := ipOf(c.c.LocalAddr()); ip != nil && ip.To4() != nil {
		family = "1"
	}
	switch a := strings.ToUpper(strings.TrimSpace(arg)); a {
	case "ALL":
		c.epsvAll = true
		c.reply(200, "EPSV ALL: only EPSV from now on.")
		return
	case "", family:
	case "1", "2":
		c.reply(522, "Network protocol not supported, use ("+family+").")
		return
	default:
		c.reply(501, "Unknown network protocol.")
		return
	}
	p, err := c.openPassive()
	if err != nil {
		c.log.Warn("Could not open a passive FTP data port", "err", err)
		c.reply(425, "Cannot open a passive data port.")
		return
	}
	c.reply(229, fmt.Sprintf("Entering Extended Passive Mode (|||%d|)", p.port))
}

// transfer is a data transfer in progress.
type transfer struct {
	p       *passive
	mu      sync.Mutex
	dc      net.Conn
	aborted bool
	n       atomic.Int64 // bytes on the wire so far
	done    chan error
}

// abort stops the transfer: the port, or the data connection.
func (t *transfer) abort() {
	t.p.ln.Close()
	t.mu.Lock()
	defer t.mu.Unlock()
	t.aborted = true
	if t.dc != nil {
		t.dc.Close()
	}
}

// errors of a transfer, told apart for the reply.
type (
	errOpen    struct{ error } // the data connection did not come
	errData    struct{ error } // the data connection failed
	errAborted struct{}
)

func (errAborted) Error() string { return "aborted" }

// idleConn bounds every read and write on a data connection.
type idleConn struct{ net.Conn }

func (c idleConn) Read(p []byte) (int, error) {
	c.SetReadDeadline(time.Now().Add(dataIdle))
	return c.Conn.Read(p)
}

func (c idleConn) Write(p []byte) (int, error) {
	c.SetWriteDeadline(time.Now().Add(dataIdle))
	return c.Conn.Write(p)
}

// maxPending bounds the commands kept while a transfer runs.
const maxPending = 64

// transfer runs fn on the data connection: 150, then the transfer, then
// its reply. Meanwhile ABOR aborts it (426 then 226, RFC 959 4.1.3),
// STAT reports progress, QUIT waits for the end, and other commands wait
// their turn. It returns the bytes moved and the outcome, for the log.
func (c *conn) transfer(mark string, fn func(dc io.ReadWriter, t *transfer) error) (int64, error) {
	p := c.pasv
	c.pasv = nil
	if p == nil {
		c.reply(425, "Use PASV or EPSV first.")
		return 0, errOpen{errors.New("no PASV or EPSV")}
	}
	c.reply(150, mark)
	t := &transfer{p: p, done: make(chan error, 1)}
	go func() {
		a := <-p.ch
		if a.err != nil {
			t.done <- errOpen{a.err}
			return
		}
		t.mu.Lock()
		if t.aborted {
			t.mu.Unlock()
			a.c.Close()
			t.done <- errAborted{}
			return
		}
		t.dc = a.c
		t.mu.Unlock()
		err := fn(idleConn{a.c}, t)
		if cerr := a.c.Close(); err == nil && cerr != nil {
			err = errData{cerr}
		}
		t.done <- err
	}()
	quit := false
	for {
		lines := c.lines
		if len(c.pending) >= maxPending {
			// Enough waiting: the client's next commands wait in the
			// connection, not in memory.
			lines = nil
		}
		select {
		case err := <-t.done:
			c.replyTransfer(err)
			if quit {
				c.cmdQuit("")
			}
			return t.n.Load(), err
		case l, ok := <-lines:
			if !ok {
				t.abort()
				<-t.done
				c.quit = true
				return t.n.Load(), errAborted{}
			}
			verb, _, _ := strings.Cut(l.text, " ")
			switch strings.ToUpper(verb) {
			case "ABOR":
				t.abort()
				<-t.done
				c.reply(426, "Connection closed; transfer aborted.")
				c.reply(226, "Abort successful.")
				return t.n.Load(), errAborted{}
			case "STAT":
				c.reply(213, fmt.Sprintf("Transferring: %d bytes so far.", t.n.Load()))
			case "QUIT":
				quit = true
			default:
				c.pending = append(c.pending, l)
			}
		}
	}
}

func (c *conn) replyTransfer(err error) {
	var open errOpen
	var data errData
	switch {
	case err == nil:
		c.reply(226, "Transfer complete.")
	case errors.As(err, &open):
		c.reply(425, "Cannot open the data connection.")
	case errors.As(err, &data):
		c.reply(426, "Connection closed; transfer aborted.")
	case errors.Is(err, vfs.ErrQuota):
		c.reply(552, "Quota exceeded: transfer aborted.")
	default:
		_, msg := fsReply(err)
		c.reply(451, "Local error: "+msg)
	}
}

func typeName(ascii bool) string {
	if ascii {
		return "ASCII"
	}
	return "BINARY"
}

// chunk is the size of file reads and writes.
const chunk = 32 << 10

func (c *conn) cmdRetr(arg string) {
	p, rest, ascii := c.path(arg), c.rest, c.ascii
	st, err := c.regular(p)
	if err == nil {
		// Read access, checked before the data connection.
		if _, err = c.fs.ReadAt(p, nil, 0); err == io.EOF {
			err = nil
		}
	}
	if err != nil {
		c.replyErr(err)
		return
	}
	start, mid := rest, false
	if ascii && rest > 0 {
		start, mid, err = asciiOffset(c.fs, p, st.Size(), rest)
		if err != nil {
			c.replyErr(err)
			return
		}
	}
	if start > st.Size() {
		c.reply(554, "Restart point beyond the end of the file.")
		return
	}
	n, err := c.transfer(fmt.Sprintf("Opening %s mode data connection for %s (%d bytes).", typeName(ascii), p, st.Size()),
		func(dc io.ReadWriter, t *transfer) error {
			conv := &toCRLF{prevCR: mid}
			buf := make([]byte, chunk)
			var out []byte
			for off := start; ; {
				k, err := c.fs.ReadAt(p, buf, off)
				off += int64(k)
				data := buf[:k]
				if ascii {
					out = conv.conv(out[:0], data)
					data = out
				}
				if len(data) > 0 {
					w, werr := dc.Write(data)
					t.n.Add(int64(w))
					if werr != nil {
						return errData{werr}
					}
				}
				if err == io.EOF {
					return nil
				}
				if err != nil {
					return err
				}
			}
		})
	c.logTransfer("Sent a file over FTP", p, ascii, rest, n, err)
}

// cmdStore is STOR (replace, or with REST write from the marker on) and
// APPE (append; a REST marker does not apply).
func (c *conn) cmdStore(arg string, appendMode bool) {
	p, rest, ascii := c.path(arg), c.rest, c.ascii
	st, err := c.fs.Stat(p)
	exists := err == nil
	if exists && st.IsDir() {
		c.reply(550, "Not a regular file.")
		return
	}
	var off int64
	create, truncate := false, false
	err = nil
	switch {
	case appendMode:
		if !exists {
			create = true
		} else {
			off = st.Size()
		}
	case rest > 0:
		if !exists {
			c.reply(554, "Restart point beyond the end of the file.")
			return
		}
		off = rest
		if ascii {
			off, _, err = asciiOffset(c.fs, p, st.Size(), rest)
		}
		if err == nil && off > st.Size() {
			c.reply(554, "Restart point beyond the end of the file.")
			return
		}
		// The resumed upload is the rest of the file.
		truncate = true
	default:
		create = true
	}
	if err == nil && c.pasv == nil {
		// Before the file is touched: a 425 leaves it as it was.
		c.reply(425, "Use PASV or EPSV first.")
		return
	}
	switch {
	case err != nil:
	case create:
		err = c.fs.WriteFile(p, nil, 0o644)
	case truncate:
		err = c.fs.Truncate(p, off)
	}
	if err == nil {
		// Write access, checked before the data connection.
		_, err = c.fs.WriteAt(p, nil, off)
	}
	if err != nil {
		c.replyErr(err)
		return
	}
	n, err := c.transfer(fmt.Sprintf("Opening %s mode data connection for %s.", typeName(ascii), p),
		func(dc io.ReadWriter, t *transfer) error {
			conv := &fromCRLF{}
			buf := make([]byte, chunk)
			var out []byte
			for {
				k, rerr := dc.Read(buf)
				t.n.Add(int64(k))
				data := buf[:k]
				if ascii {
					out = conv.conv(out[:0], data)
					if rerr == io.EOF {
						out = conv.flush(out)
					}
					data = out
				}
				if len(data) > 0 {
					w, err := c.fs.WriteAt(p, data, off)
					off += int64(w)
					if err != nil {
						return err
					}
				}
				if rerr == io.EOF {
					return nil
				}
				if rerr != nil {
					return errData{rerr}
				}
			}
		})
	c.logTransfer("Received a file over FTP", p, ascii, rest, n, err)
}

func (c *conn) logTransfer(msg, p string, ascii bool, rest, n int64, err error) {
	var open errOpen
	if errors.As(err, &open) {
		c.log.Info("Could not open an FTP data connection", "path", p, "err", open.error)
		return
	}
	attrs := []any{"path", p, "type", typeName(ascii), "bytes", n}
	if rest > 0 {
		attrs = append(attrs, "restart", rest)
	}
	if err != nil {
		c.log.Info(strings.Replace(msg, "a file", "part of a file", 1)+", then stopped", append(attrs, "err", err)...)
		return
	}
	c.log.Info(msg, attrs...)
}

// toCRLF turns the file's line ends (LF) into the NVT's (CR LF) for TYPE
// A. An LF already preceded by CR is sent as it is.
type toCRLF struct{ prevCR bool }

func (t *toCRLF) conv(dst, src []byte) []byte {
	for _, b := range src {
		if b == '\n' && !t.prevCR {
			dst = append(dst, '\r')
		}
		dst = append(dst, b)
		t.prevCR = b == '\r'
	}
	return dst
}

// fromCRLF turns CR LF into LF for TYPE A uploads; a lone CR is kept.
type fromCRLF struct{ cr bool }

func (f *fromCRLF) conv(dst, src []byte) []byte {
	for _, b := range src {
		if f.cr {
			f.cr = false
			if b == '\n' {
				dst = append(dst, '\n')
				continue
			}
			dst = append(dst, '\r')
		}
		if b == '\r' {
			f.cr = true
			continue
		}
		dst = append(dst, b)
	}
	return dst
}

// flush gives back a CR held at the end of the data.
func (f *fromCRLF) flush(dst []byte) []byte {
	if f.cr {
		f.cr = false
		dst = append(dst, '\r')
	}
	return dst
}

// scan reads a file in chunks; fn returns false to stop.
func scan(f *vfs.FS, p string, fn func(b []byte, off int64) bool) error {
	buf := make([]byte, chunk)
	for off := int64(0); ; {
		k, err := f.ReadAt(p, buf, off)
		if k > 0 && !fn(buf[:k], off) {
			return nil
		}
		off += int64(k)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// asciiSize is the file's size on the wire in TYPE A.
func asciiSize(f *vfs.FS, p string, size int64) (int64, error) {
	var t toCRLF
	n := size
	err := scan(f, p, func(b []byte, _ int64) bool {
		for _, c := range b {
			if c == '\n' && !t.prevCR {
				n++
			}
			t.prevCR = c == '\r'
		}
		return true
	})
	return n, err
}

// asciiOffset maps a TYPE A restart marker (bytes on the wire, RFC 3659
// 5.1) to the file offset, with the toCRLF state to resume with: true
// when the byte before the marker is a CR (the file's, or the one sent
// for a line end, the marker falling between it and its LF). A marker
// past the end gives size+1.
func asciiOffset(f *vfs.FS, p string, size, wire int64) (int64, bool, error) {
	var w int64
	prevCR := false
	off, mid, found := size, false, false
	err := scan(f, p, func(b []byte, base int64) bool {
		for i, c := range b {
			if w == wire {
				off, mid, found = base+int64(i), prevCR, true
				return false
			}
			if c == '\n' && !prevCR {
				w++
				if w == wire {
					off, mid, found = base+int64(i), true, true
					return false
				}
			}
			w++
			prevCR = c == '\r'
		}
		return true
	})
	if !found && w != wire {
		off = size + 1
	}
	return off, mid, err
}
