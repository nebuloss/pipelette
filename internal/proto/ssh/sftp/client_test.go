package sftp

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/vfs"
)

// This file holds a minimal SFTP version 3 client, enough to drive the
// server from tests. It speaks the wire format directly so the tests can
// also send malformed and pipelined packets.

type duplex struct {
	io.Reader
	io.Writer
}

type client struct {
	t     testing.TB
	in    chan packet
	w     io.WriteCloser
	mu    sync.Mutex // serialises writes from pipelining goroutines
	id    uint32
	ver   uint32
	exts  map[string]string
	done  chan error
	fsys  *vfs.FS
	close func()
}

type packet struct {
	typ  byte
	body []byte
	err  error
}

// fxStatus is a STATUS answer seen as an error.
type fxStatus struct {
	code uint32
	msg  string
}

func (e *fxStatus) Error() string { return fmt.Sprintf("sftp status %d: %s", e.code, e.msg) }

func codeOf(err error) int {
	var st *fxStatus
	if errors.As(err, &st) {
		return int(st.code)
	}
	if err == nil {
		return fxOK
	}
	return -1
}

// startRaw runs Serve on a pipe pair without sending INIT.
func startRaw(t testing.TB, fsys *vfs.FS) *client {
	t.Helper()
	cr, sw := io.Pipe()
	sr, cw := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	c := &client{t: t, in: make(chan packet, 1<<14), w: cw, done: make(chan error, 1), fsys: fsys}
	// Answers are drained as they come so that a client with requests in
	// flight never blocks the server on the synchronous pipe.
	go func() {
		for {
			typ, body, _, err := readPacket(cr, nil)
			c.in <- packet{typ, body, err}
			if err != nil {
				return
			}
		}
	}()
	log := slog.New(slog.DiscardHandler)
	if testing.Verbose() {
		log = slog.New(slog.NewTextHandler(testWriter{t}, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	go func() {
		err := Serve(ctx, duplex{sr, sw}, fsys, log)
		sw.CloseWithError(io.EOF)
		sr.CloseWithError(io.ErrClosedPipe)
		c.done <- err
	}()
	var once sync.Once
	c.close = func() {
		once.Do(func() {
			cw.Close()
			select {
			case <-c.done:
			case <-time.After(5 * time.Second):
				t.Error("server did not stop")
			}
			cancel()
		})
	}
	t.Cleanup(c.close)
	return c
}

type testWriter struct{ t testing.TB }

func (w testWriter) Write(p []byte) (int, error) { w.t.Log(string(p)); return len(p), nil }

// start runs Serve on a clone of the seeded tree and does the INIT
// exchange.
func start(t testing.TB, quota int64) *client {
	t.Helper()
	c := startRaw(t, vfs.Seed().Clone(quota))
	c.hello(3)
	return c
}

func (c *client) hello(v uint32) {
	c.t.Helper()
	var w writer
	w.start(fxpInit)
	w.u32(v)
	c.write(w.finish())
	typ, body := c.recv()
	if typ != fxpVersion {
		c.t.Fatalf("answer to INIT has type %d", typ)
	}
	r := &reader{b: body}
	c.ver = r.u32()
	c.exts = map[string]string{}
	for len(r.b) > 0 {
		k, v := r.str(), r.str()
		c.exts[k] = v
	}
	if r.bad {
		c.t.Fatal("malformed VERSION")
	}
}

func (c *client) write(b []byte) {
	c.t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, err := c.w.Write(b); err != nil {
		c.t.Fatalf("write: %v", err)
	}
}

func (c *client) recv() (byte, []byte) {
	c.t.Helper()
	select {
	case p := <-c.in:
		if p.err != nil {
			c.t.Fatalf("read answer: %v", p.err)
		}
		return p.typ, p.body
	case <-time.After(10 * time.Second):
		c.t.Fatal("no answer")
	}
	return 0, nil
}

// req builds a request with a fresh id; fill adds the fields.
func (c *client) req(typ byte, fill func(w *writer)) (uint32, []byte) {
	c.id++
	var w writer
	w.start(typ)
	w.u32(c.id)
	if fill != nil {
		fill(&w)
	}
	return c.id, append([]byte(nil), w.finish()...)
}

// call sends one request and returns the answer, checking its id.
func (c *client) call(typ byte, fill func(w *writer)) (byte, *reader) {
	c.t.Helper()
	id, pkt := c.req(typ, fill)
	c.write(pkt)
	rt, body := c.recv()
	r := &reader{b: body}
	if got := r.u32(); got != id {
		c.t.Fatalf("answer id %d, want %d", got, id)
	}
	return rt, r
}

func asStatus(typ byte, r *reader) error {
	if typ != fxpStatus {
		return fmt.Errorf("answer type %d, not STATUS", typ)
	}
	code, msg, lang := r.u32(), r.str(), r.str()
	if r.bad || len(r.b) != 0 {
		return errors.New("malformed STATUS")
	}
	if lang != "en" {
		return fmt.Errorf("language tag %q", lang)
	}
	if code == fxOK {
		return nil
	}
	return &fxStatus{code, msg}
}

func (c *client) statusCall(typ byte, fill func(w *writer)) error {
	c.t.Helper()
	return asStatus(c.call(typ, fill))
}

func (c *client) handleCall(typ byte, fill func(w *writer)) (string, error) {
	c.t.Helper()
	rt, r := c.call(typ, fill)
	if rt != fxpHandle {
		return "", asStatus(rt, r)
	}
	h := r.str()
	if r.bad || len(h) > 256 {
		c.t.Fatalf("bad HANDLE answer")
	}
	return h, nil
}

func (c *client) open(p string, pflags uint32, a attrs) (string, error) {
	return c.handleCall(fxpOpen, func(w *writer) { w.str(p); w.u32(pflags); w.attrs(a) })
}

func (c *client) closeH(h string) error {
	return c.statusCall(fxpClose, func(w *writer) { w.str(h) })
}

func (c *client) read(h string, off uint64, n uint32) ([]byte, error) {
	c.t.Helper()
	rt, r := c.call(fxpRead, func(w *writer) { w.str(h); w.u64(off); w.u32(n) })
	if rt != fxpData {
		return nil, asStatus(rt, r)
	}
	d := r.bytes()
	if r.bad || len(r.b) != 0 {
		c.t.Fatal("malformed DATA")
	}
	return d, nil
}

func (c *client) writeAt(h string, off uint64, data []byte) error {
	return c.statusCall(fxpWrite, func(w *writer) { w.str(h); w.u64(off); w.bytes(data) })
}

func (c *client) attrsCall(typ byte, fill func(w *writer)) (attrs, error) {
	c.t.Helper()
	rt, r := c.call(typ, fill)
	if rt != fxpAttrs {
		return attrs{}, asStatus(rt, r)
	}
	a := r.attrs()
	if r.bad || len(r.b) != 0 {
		c.t.Fatal("malformed ATTRS")
	}
	return a, nil
}

func (c *client) stat(p string) (attrs, error) {
	return c.attrsCall(fxpStat, func(w *writer) { w.str(p) })
}

type name struct {
	name, long string
	a          attrs
}

func readNames(c *client, rt byte, r *reader) ([]name, error) {
	if rt != fxpName {
		return nil, asStatus(rt, r)
	}
	n := r.u32()
	var out []name
	for i := uint32(0); i < n && !r.bad; i++ {
		out = append(out, name{r.str(), r.str(), r.attrs()})
	}
	if r.bad || len(r.b) != 0 {
		c.t.Fatal("malformed NAME")
	}
	return out, nil
}

func (c *client) realpath(p string) (string, error) {
	c.t.Helper()
	rt, r := c.call(fxpRealpath, func(w *writer) { w.str(p) })
	names, err := readNames(c, rt, r)
	if err != nil {
		return "", err
	}
	if len(names) != 1 {
		c.t.Fatalf("REALPATH returned %d names", len(names))
	}
	return names[0].name, nil
}

// readDir lists a directory through OPENDIR, READDIR until EOF, CLOSE.
func (c *client) readDir(p string) ([]name, int, error) {
	c.t.Helper()
	h, err := c.handleCall(fxpOpendir, func(w *writer) { w.str(p) })
	if err != nil {
		return nil, 0, err
	}
	var all []name
	batches := 0
	for {
		rt, r := c.call(fxpReaddir, func(w *writer) { w.str(h) })
		names, err := readNames(c, rt, r)
		if codeOf(err) == fxEOF {
			break
		}
		if err != nil {
			return nil, batches, err
		}
		batches++
		all = append(all, names...)
	}
	if err := c.closeH(h); err != nil {
		c.t.Fatalf("close dir: %v", err)
	}
	return all, batches, nil
}

func (c *client) extended(req string, fill func(w *writer)) (byte, *reader) {
	return c.call(fxpExtended, func(w *writer) {
		w.str(req)
		if fill != nil {
			fill(w)
		}
	})
}

// readAll reads a file through the server with up to depth requests in
// flight, the way OpenSSH's sftp pipelines downloads.
func (c *client) readAll(h string, size int64, chunk uint32, depth int) []byte {
	c.t.Helper()
	out := make([]byte, size)
	type pending struct {
		id  uint32
		off int64
	}
	var queue []pending
	next := int64(0)
	got := int64(0)
	for got < size {
		for len(queue) < depth && next < size {
			id, pkt := c.req(fxpRead, func(w *writer) { w.str(h); w.u64(uint64(next)); w.u32(chunk) })
			c.write(pkt)
			queue = append(queue, pending{id, next})
			next += int64(chunk)
		}
		p := queue[0]
		queue = queue[1:]
		rt, body := c.recv()
		r := &reader{b: body}
		if id := r.u32(); id != p.id {
			c.t.Fatalf("answer id %d, want %d", id, p.id)
		}
		if rt != fxpData {
			c.t.Fatalf("read at %d: %v", p.off, asStatus(rt, r))
		}
		d := r.bytes()
		if int64(len(d)) != min(int64(chunk), size-p.off) {
			c.t.Fatalf("read at %d: %d bytes", p.off, len(d))
		}
		copy(out[p.off:], d)
		got += int64(len(d))
	}
	return out
}

// rawPacket frames typ and body by hand, independently of writer.
func rawPacket(typ byte, body ...byte) []byte {
	b := binary.BigEndian.AppendUint32(nil, uint32(len(body)+1))
	b = append(b, typ)
	return append(b, body...)
}
