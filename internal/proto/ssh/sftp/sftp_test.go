package sftp

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/vfs"
)

const testQuota = 64 << 20

func mustOpen(t *testing.T, c *client, p string, pflags uint32, a attrs) string {
	t.Helper()
	h, err := c.open(p, pflags, a)
	if err != nil {
		t.Fatalf("open %s: %v", p, err)
	}
	return h
}

func wantCode(t *testing.T, what string, err error, code int) {
	t.Helper()
	if got := codeOf(err); got != code {
		t.Errorf("%s: status %d (%v), want %d", what, got, err, code)
	}
}

// waitEnd returns Serve's result once the server stopped on its own.
func (c *client) waitEnd(t *testing.T) error {
	t.Helper()
	select {
	case err := <-c.done:
		c.done <- err
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("server still running")
	}
	return nil
}

// Section 4: the server answers INIT with the lowest version and its
// extension pairs. The bytes are written by hand, as the draft prints
// the format, so the test does not share the server's encoder.
func TestInitVersion(t *testing.T) {
	c := startRaw(t, vfs.Seed().Clone(testQuota))
	c.write(rawPacket(fxpInit, 0, 0, 0, 3))
	typ, body := c.recv()
	if typ != fxpVersion {
		t.Fatalf("type %d", typ)
	}
	if v := binary.BigEndian.Uint32(body); v != 3 {
		t.Fatalf("version %d", v)
	}
	want := []string{
		"posix-rename@openssh.com", "1",
		"statvfs@openssh.com", "2",
		"fstatvfs@openssh.com", "2",
		"fsync@openssh.com", "1",
		"limits@openssh.com", "1",
	}
	r := &reader{b: body[4:]}
	var got []string
	for len(r.b) > 0 && !r.bad {
		got = append(got, r.str())
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("extensions %q, want %q", got, want)
	}
	if strings.Contains(string(body), "hardlink") {
		t.Error("hardlink@openssh.com announced")
	}
}

func TestInitLowerVersionAndClientExtensions(t *testing.T) {
	c := startRaw(t, vfs.Seed().Clone(testQuota))
	var w writer
	w.start(fxpInit)
	w.u32(2)
	// Section 4: unknown extensions MUST be silently ignored.
	w.str("unknown@example.com")
	w.str("data")
	c.write(w.finish())
	typ, body := c.recv()
	if typ != fxpVersion || binary.BigEndian.Uint32(body) != 2 {
		t.Fatalf("type %d version %d", typ, binary.BigEndian.Uint32(body))
	}
	if _, err := c.realpath("."); err != nil {
		t.Fatal(err)
	}
}

func TestFirstPacketMustBeInit(t *testing.T) {
	c := startRaw(t, vfs.Seed().Clone(testQuota))
	_, pkt := c.req(fxpStat, func(w *writer) { w.str("/") })
	c.write(pkt)
	if err := c.waitEnd(t); err == nil {
		t.Fatal("Serve accepted a request before INIT")
	}
}

func TestSecondInitRefused(t *testing.T) {
	c := start(t, testQuota)
	c.write(rawPacket(fxpInit, 0, 0, 0, 3))
	if typ, body := c.recv(); typ != fxpStatus || binary.BigEndian.Uint32(body[4:]) != fxOpUnsupported {
		t.Fatalf("second INIT: type %d", typ)
	}
}

func TestCleanEOF(t *testing.T) {
	c := start(t, testQuota)
	c.w.Close()
	if err := c.waitEnd(t); err != nil {
		t.Fatalf("Serve after clean close: %v", err)
	}
}

func TestContextCancel(t *testing.T) {
	fsys := vfs.Seed().Clone(testQuota)
	sr, cw := io.Pipe()
	cr, sw := io.Pipe()
	go io.Copy(io.Discard, cr)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, closer{duplex{sr, sw}, sr}, fsys, nil) }()
	cw.Write(rawPacket(fxpInit, 0, 0, 0, 3))
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("Serve: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve ignored the context")
	}
}

type closer struct {
	io.ReadWriter
	r *io.PipeReader
}

func (c closer) Close() error { return c.r.Close() }

// Section 3: a length beyond the limit ends the session without the
// server allocating it.
func TestPacketTooLong(t *testing.T) {
	c := start(t, testQuota)
	c.write([]byte{0x40, 0, 0, 0, fxpStat})
	if err := c.waitEnd(t); !errors.Is(err, errTooLong) {
		t.Fatalf("Serve: %v", err)
	}
}

func TestZeroLengthPacket(t *testing.T) {
	c := start(t, testQuota)
	c.write([]byte{0, 0, 0, 0})
	if err := c.waitEnd(t); err == nil {
		t.Fatal("empty packet accepted")
	}
}

func TestTruncatedPacket(t *testing.T) {
	c := start(t, testQuota)
	c.write([]byte{0, 0, 0, 20, fxpStat, 0})
	c.w.Close()
	if err := c.waitEnd(t); !errors.Is(err, errShort) {
		t.Fatalf("Serve: %v", err)
	}
}

func TestOpenReadClose(t *testing.T) {
	c := start(t, testQuota)
	want, err := c.fsys.ReadFile("/README.txt", 0)
	if err != nil {
		t.Fatal(err)
	}
	h := mustOpen(t, c, "/README.txt", fxfRead, attrs{})
	got, err := c.read(h, 0, 1<<16)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("read: %v %q", err, got)
	}
	// Section 7: EOF is a STATUS once nothing is left.
	_, err = c.read(h, uint64(len(want)), 10)
	wantCode(t, "read at end", err, fxEOF)
	_, err = c.read(h, 1<<62, 10)
	wantCode(t, "read far beyond end", err, fxEOF)
	_, err = c.read(h, 1<<63, 10)
	wantCode(t, "read at offset 2^63", err, fxEOF)
	if err := c.closeH(h); err != nil {
		t.Fatal(err)
	}
	// Section 6.3: the handle is invalid after CLOSE.
	_, err = c.read(h, 0, 10)
	wantCode(t, "read after close", err, fxFailure)
	wantCode(t, "double close", c.closeH(h), fxFailure)
}

func TestReadEmptyFile(t *testing.T) {
	c := start(t, testQuota)
	h := mustOpen(t, c, "/empty", fxfRead, attrs{})
	_, err := c.read(h, 0, 100)
	wantCode(t, "read empty", err, fxEOF)
	h = mustOpen(t, c, "/one-byte", fxfRead, attrs{})
	if d, err := c.read(h, 0, 100); err != nil || len(d) != 1 {
		t.Fatalf("one-byte: %v %q", err, d)
	}
}

func TestBigFileOffsets(t *testing.T) {
	c := start(t, testQuota)
	const size = 10 << 20
	h := mustOpen(t, c, "/big/10MiB.bin", fxfRead, attrs{})
	a, err := c.attrsCall(fxpFstat, func(w *writer) { w.str(h) })
	if err != nil || a.size != size {
		t.Fatalf("fstat: %v %d", err, a.size)
	}
	pattern := func(off int64, n int) []byte {
		b := make([]byte, n)
		vfs.BinaryPattern(off, b)
		return b
	}
	for _, tc := range []struct {
		off  int64
		n    uint32
		want int
	}{
		{0, 32768, 32768},
		{1<<20 + 7, 4096, 4096},
		{size - 10, 4096, 10},
		{size - 1, 1, 1},
		{12345, 1 << 20, MaxData}, // shortened to the announced limit
	} {
		got, err := c.read(h, uint64(tc.off), tc.n)
		if err != nil {
			t.Fatalf("read %d@%d: %v", tc.n, tc.off, err)
		}
		if !bytes.Equal(got, pattern(tc.off, tc.want)) {
			t.Errorf("read %d@%d: %d bytes, wrong content", tc.n, tc.off, len(got))
		}
	}
	_, err = c.read(h, size, 1)
	wantCode(t, "read at size", err, fxEOF)

	// The whole file, 64 requests in flight, as OpenSSH's sftp does.
	all := c.readAll(h, size, 32768, 64)
	if !bytes.Equal(all, pattern(0, size)) {
		t.Error("pipelined download differs from the pattern")
	}
}

// Section 7: every answer carries the id of its request, whatever the
// ids and however many requests are outstanding.
func TestPipelining(t *testing.T) {
	c := start(t, testQuota)
	ids := []uint32{100, 7, 0xffffffff, 42, 0, 7}
	var batch []byte
	for i, id := range ids {
		var w writer
		w.start(fxpStat)
		w.u32(id)
		if i%2 == 0 {
			w.str("/README.txt")
		} else {
			w.str("/missing")
		}
		batch = append(batch, w.finish()...)
	}
	c.write(batch)
	for i, id := range ids {
		typ, body := c.recv()
		r := &reader{b: body}
		if got := r.u32(); got != id {
			t.Fatalf("answer %d has id %d, want %d", i, got, id)
		}
		want := byte(fxpAttrs)
		if i%2 == 1 {
			want = fxpStatus
		}
		if typ != want {
			t.Errorf("answer %d type %d, want %d", i, typ, want)
		}
	}
}

// Section 6.1: requests on one file take effect in order, so a write
// followed by a read in the same batch reads the new data.
func TestPipelinedWriteThenRead(t *testing.T) {
	c := start(t, testQuota)
	h := mustOpen(t, c, "/upload/p.txt", fxfRead|fxfWrite|fxfCreat, attrs{})
	_, w1 := c.req(fxpWrite, func(w *writer) { w.str(h); w.u64(0); w.str("hello") })
	_, w2 := c.req(fxpWrite, func(w *writer) { w.str(h); w.u64(5); w.str(" world") })
	rid, rd := c.req(fxpRead, func(w *writer) { w.str(h); w.u64(0); w.u32(100) })
	c.write(append(append(w1, w2...), rd...))
	for range 2 {
		if typ, body := c.recv(); typ != fxpStatus || binary.BigEndian.Uint32(body[4:]) != fxOK {
			t.Fatal("write failed")
		}
	}
	typ, body := c.recv()
	r := &reader{b: body}
	if r.u32() != rid || typ != fxpData || string(r.bytes()) != "hello world" {
		t.Fatalf("read after pipelined writes: type %d %q", typ, body)
	}
}

func TestWriteCreate(t *testing.T) {
	c := start(t, testQuota)
	const p = "/upload/new.txt"
	_, err := c.open(p, fxfRead, attrs{})
	wantCode(t, "open missing without CREAT", err, fxNoSuchFile)

	h := mustOpen(t, c, p, fxfWrite|fxfCreat|fxfTrunc, attrs{flags: attrPermissions, perm: 0o600})
	if err := c.writeAt(h, 0, []byte("abc")); err != nil {
		t.Fatal(err)
	}
	// Section 6.4: writing beyond the end fills the gap with zeros.
	if err := c.writeAt(h, 6, []byte("xyz")); err != nil {
		t.Fatal(err)
	}
	_, err = c.read(h, 0, 10)
	wantCode(t, "read on a write-only handle", err, fxFailure)
	if err := c.closeH(h); err != nil {
		t.Fatal(err)
	}
	got, _ := c.fsys.ReadFile(p, 0)
	if string(got) != "abc\x00\x00\x00xyz" {
		t.Errorf("content %q", got)
	}
	a, err := c.stat(p)
	if err != nil || a.perm != sIFREG|0o600 || a.size != 9 {
		t.Errorf("stat: %v %o %d", err, a.perm, a.size)
	}

	// EXCL fails on an existing file.
	_, err = c.open(p, fxfWrite|fxfCreat|fxfExcl, attrs{})
	wantCode(t, "CREAT|EXCL on existing", err, fxFailure)

	// TRUNC empties it.
	h = mustOpen(t, c, p, fxfWrite|fxfCreat|fxfTrunc, attrs{})
	c.closeH(h)
	if a, _ := c.stat(p); a.size != 0 {
		t.Errorf("size after TRUNC: %d", a.size)
	}

	// APPEND writes at the end whatever the offset.
	h = mustOpen(t, c, p, fxfWrite|fxfAppend, attrs{})
	c.writeAt(h, 0, []byte("one"))
	c.writeAt(h, 0, []byte("two"))
	c.closeH(h)
	if got, _ := c.fsys.ReadFile(p, 0); string(got) != "onetwo" {
		t.Errorf("append: %q", got)
	}

	// A read-only handle refuses writes.
	h = mustOpen(t, c, p, fxfRead, attrs{})
	wantCode(t, "write on read-only handle", c.writeAt(h, 0, []byte("x")), fxFailure)

	// Opening a directory as a file fails.
	_, err = c.open("/upload", fxfRead, attrs{})
	wantCode(t, "open directory", err, fxFailure)
}

// POSIX lets the creator write through the descriptor it opened even
// when the new file's mode is read-only; the mode holds after CLOSE.
func TestCreateReadOnlyMode(t *testing.T) {
	c := start(t, testQuota)
	const p = "/upload/ro.txt"
	h := mustOpen(t, c, p, fxfWrite|fxfCreat, attrs{flags: attrPermissions, perm: 0o444})
	if err := c.writeAt(h, 0, []byte("data")); err != nil {
		t.Fatal(err)
	}
	c.closeH(h)
	a, _ := c.stat(p)
	if a.perm&0o777 != 0o444 {
		t.Errorf("mode %o", a.perm)
	}
	_, err := c.open(p, fxfWrite, attrs{})
	wantCode(t, "reopen read-only file for write", err, fxPermissionDenied)
}

func TestReadOnlyTree(t *testing.T) {
	c := start(t, testQuota)
	_, err := c.open("/readonly/new.txt", fxfWrite|fxfCreat, attrs{})
	wantCode(t, "create in read-only dir", err, fxPermissionDenied)
	_, err = c.open("/readonly/locked.txt", fxfWrite, attrs{})
	wantCode(t, "write read-only file", err, fxPermissionDenied)
	_, err = c.open("/big/10MiB.bin", fxfRead|fxfWrite, attrs{})
	wantCode(t, "write generated file", err, fxPermissionDenied)
	h := mustOpen(t, c, "/readonly/locked.txt", fxfRead, attrs{})
	if _, err := c.read(h, 0, 100); err != nil {
		t.Error(err)
	}
	wantCode(t, "mkdir in read-only dir", c.statusCall(fxpMkdir, func(w *writer) { w.str("/readonly/d"); w.attrs(attrs{}) }), fxPermissionDenied)
	wantCode(t, "remove in read-only dir", c.statusCall(fxpRemove, func(w *writer) { w.str("/readonly/locked.txt") }), fxPermissionDenied)
	wantCode(t, "rename out of read-only dir", c.statusCall(fxpRename, func(w *writer) { w.str("/readonly/locked.txt"); w.str("/upload/x") }), fxPermissionDenied)
	wantCode(t, "truncate read-only file", c.statusCall(fxpSetstat, func(w *writer) {
		w.str("/readonly/locked.txt")
		w.attrs(attrs{flags: attrSize, size: 0})
	}), fxPermissionDenied)
}

func TestQuota(t *testing.T) {
	c := start(t, 1000)
	h := mustOpen(t, c, "/upload/q", fxfWrite|fxfCreat, attrs{})
	if err := c.writeAt(h, 0, make([]byte, 600)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		what string
		err  error
	}{
		{"write over quota", c.writeAt(h, 600, make([]byte, 600))},
		{"write far beyond the end", c.writeAt(h, 1<<40, []byte("x"))},
		{"write at offset 2^63", c.writeAt(h, 1<<63, []byte("x"))},
		{"grow by setstat", c.statusCall(fxpSetstat, func(w *writer) {
			w.str("/upload/q")
			w.attrs(attrs{flags: attrSize, size: 1 << 40})
		})},
	} {
		var st *fxStatus
		if !errors.As(tc.err, &st) || st.code != fxFailure || st.msg != "quota exceeded" {
			t.Errorf("%s: %v", tc.what, tc.err)
		}
	}
}

func TestStat(t *testing.T) {
	c := start(t, testQuota)
	seed := time.Date(1978, 8, 1, 12, 0, 0, 0, time.UTC).Unix()
	for _, typ := range []byte{fxpStat, fxpLstat} {
		a, err := c.attrsCall(typ, func(w *writer) { w.str("/lines.txt") })
		st, _ := c.fsys.Stat("/lines.txt")
		want := attrs{
			flags: attrSize | attrUIDGID | attrPermissions | attrACModTime,
			size:  uint64(st.Size()), uid: 1000, gid: 1000, perm: sIFREG | 0o644,
			atime: uint32(seed), mtime: uint32(seed),
		}
		if err != nil || a != want {
			t.Errorf("type %d: %v %+v, want %+v", typ, err, a, want)
		}
		a, err = c.attrsCall(typ, func(w *writer) { w.str("/big") })
		if err != nil || a.perm != sIFDIR|0o755 || a.size != 0 {
			t.Errorf("dir: %v %+v", err, a)
		}
		_, err = c.attrsCall(typ, func(w *writer) { w.str("/nope") })
		wantCode(t, "stat missing", err, fxNoSuchFile)
		_, err = c.attrsCall(typ, func(w *writer) { w.str("/lines.txt/below") })
		wantCode(t, "stat below a file", err, fxNoSuchFile)
	}
	// Relative names start at "/" (section 6.2's default directory).
	if a, err := c.stat("big/../README.txt"); err != nil || a.perm&sIFMT != sIFREG {
		t.Errorf("relative stat: %v", err)
	}
	if a, err := c.stat(""); err != nil || a.perm&sIFMT != sIFDIR {
		t.Errorf("empty path: %v", err)
	}
	// FSTAT works on directory handles too.
	h, err := c.handleCall(fxpOpendir, func(w *writer) { w.str("/unicode") })
	if err != nil {
		t.Fatal(err)
	}
	if a, err := c.attrsCall(fxpFstat, func(w *writer) { w.str(h) }); err != nil || a.perm&sIFMT != sIFDIR {
		t.Errorf("fstat dir: %v", err)
	}
	_, err = c.attrsCall(fxpFstat, func(w *writer) { w.str("bogus") })
	wantCode(t, "fstat bogus handle", err, fxFailure)
}

func TestSetstat(t *testing.T) {
	c := start(t, testQuota)
	const p = "/upload/s.txt"
	if err := c.fsys.WriteFile(p, []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	mtime := uint32(time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC).Unix())
	err := c.statusCall(fxpSetstat, func(w *writer) {
		w.str(p)
		w.attrs(attrs{flags: attrSize | attrPermissions | attrACModTime, size: 4, perm: 0o100640, atime: 1, mtime: mtime})
	})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := c.stat(p)
	if a.size != 4 || a.perm != sIFREG|0o640 || a.mtime != mtime {
		t.Errorf("after setstat: %+v", a)
	}
	// Our own owner is accepted, another is refused.
	if err := c.statusCall(fxpSetstat, func(w *writer) { w.str(p); w.attrs(attrs{flags: attrUIDGID, uid: 1000, gid: 1000}) }); err != nil {
		t.Error(err)
	}
	wantCode(t, "chown", c.statusCall(fxpSetstat, func(w *writer) { w.str(p); w.attrs(attrs{flags: attrUIDGID, uid: 0, gid: 0}) }), fxPermissionDenied)
	wantCode(t, "setstat missing", c.statusCall(fxpSetstat, func(w *writer) { w.str("/upload/none"); w.attrs(attrs{flags: attrPermissions, perm: 0o600}) }), fxNoSuchFile)
	wantCode(t, "truncate a directory", c.statusCall(fxpSetstat, func(w *writer) { w.str("/upload"); w.attrs(attrs{flags: attrSize}) }), fxFailure)

	h := mustOpen(t, c, p, fxfRead|fxfWrite, attrs{})
	err = c.statusCall(fxpFsetstat, func(w *writer) { w.str(h); w.attrs(attrs{flags: attrSize, size: 8}) })
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := c.fsys.ReadFile(p, 0); string(got) != "0123\x00\x00\x00\x00" {
		t.Errorf("after fsetstat: %q", got)
	}
	wantCode(t, "fsetstat bogus handle", c.statusCall(fxpFsetstat, func(w *writer) { w.str("x"); w.attrs(attrs{}) }), fxFailure)
}

func TestReaddir(t *testing.T) {
	c := start(t, testQuota)
	names, _, err := c.readDir("/names")
	if err != nil {
		t.Fatal(err)
	}
	list, _ := c.fsys.List("/names")
	want := []string{".", ".."}
	for _, e := range list {
		want = append(want, e.Name())
	}
	var got []string
	for _, n := range names {
		got = append(got, n.name)
		if !strings.HasSuffix(n.long, " "+n.name) {
			t.Errorf("longname %q does not end with the name", n.long)
		}
		if n.a.flags&attrPermissions == 0 {
			t.Errorf("%s: no permissions", n.name)
		}
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("names %q, want %q", got, want)
	}
	if names[0].long[0] != 'd' || !strings.HasPrefix(names[2].long, "-rw-r--r--    1 pipelette pipelette ") {
		t.Errorf("longnames %q %q", names[0].long, names[2].long)
	}

	_, _, err = c.readDir("/README.txt")
	wantCode(t, "opendir a file", err, fxFailure)
	_, _, err = c.readDir("/nope")
	wantCode(t, "opendir missing", err, fxNoSuchFile)

	// READDIR on a file handle is refused.
	h := mustOpen(t, c, "/README.txt", fxfRead, attrs{})
	wantCode(t, "readdir on file handle", c.statusCall(fxpReaddir, func(w *writer) { w.str(h) }), fxFailure)
	// READ on a directory handle too.
	dh, _ := c.handleCall(fxpOpendir, func(w *writer) { w.str("/") })
	_, err = c.read(dh, 0, 10)
	wantCode(t, "read on dir handle", err, fxFailure)
}

func TestReaddirUnreadable(t *testing.T) {
	c := start(t, testQuota)
	c.fsys.Mkdir("/upload/secret", 0o300)
	_, _, err := c.readDir("/upload/secret")
	wantCode(t, "opendir without read permission", err, fxPermissionDenied)
}

func TestReaddirBatches(t *testing.T) {
	c := start(t, testQuota)
	c.fsys.Mkdir("/upload/many", 0o755)
	for i := range 250 {
		c.fsys.WriteFile(fmt.Sprintf("/upload/many/f%03d", i), nil, 0o644)
	}
	names, batches, err := c.readDir("/upload/many")
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 252 || batches != 3 {
		t.Errorf("%d names in %d batches", len(names), batches)
	}
}

func TestRemoveMkdirRmdir(t *testing.T) {
	c := start(t, testQuota)
	mkdir := func(p string, a attrs) error {
		return c.statusCall(fxpMkdir, func(w *writer) { w.str(p); w.attrs(a) })
	}
	rmdir := func(p string) error { return c.statusCall(fxpRmdir, func(w *writer) { w.str(p) }) }
	remove := func(p string) error { return c.statusCall(fxpRemove, func(w *writer) { w.str(p) }) }

	if err := mkdir("/upload/d", attrs{flags: attrPermissions, perm: 0o700}); err != nil {
		t.Fatal(err)
	}
	if a, _ := c.stat("/upload/d"); a.perm != sIFDIR|0o700 {
		t.Errorf("mkdir mode %o", a.perm)
	}
	wantCode(t, "mkdir existing", mkdir("/upload/d", attrs{}), fxFailure)
	wantCode(t, "mkdir without parent", mkdir("/upload/x/y", attrs{}), fxNoSuchFile)
	c.fsys.WriteFile("/upload/d/f", []byte("x"), 0o644)
	wantCode(t, "rmdir non-empty", rmdir("/upload/d"), fxFailure)
	wantCode(t, "rmdir a file", rmdir("/upload/d/f"), fxFailure)
	wantCode(t, "remove a directory", remove("/upload/d"), fxFailure)
	wantCode(t, "remove missing", remove("/upload/d/none"), fxNoSuchFile)
	wantCode(t, "rmdir missing", rmdir("/upload/none"), fxNoSuchFile)
	wantCode(t, "rmdir root", rmdir("/"), fxFailure)
	if err := remove("/upload/d/f"); err != nil {
		t.Fatal(err)
	}
	if err := rmdir("/upload/d"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.stat("/upload/d"); codeOf(err) != fxNoSuchFile {
		t.Errorf("directory still there: %v", err)
	}
}

// Section 6.11, with "/" as the default directory.
func TestRealpath(t *testing.T) {
	c := start(t, testQuota)
	for in, want := range map[string]string{
		"":              "/",
		".":             "/",
		"..":            "/",
		"../../etc":     "/etc",
		"upload":        "/upload",
		"/a/./b/../c/":  "/a/c",
		"//big///x/..":  "/big",
		"names/it's\\x": "/names/it's\\x",
	} {
		got, err := c.realpath(in)
		if err != nil || got != want {
			t.Errorf("realpath(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestRename(t *testing.T) {
	c := start(t, testQuota)
	rename := func(a, b string) error {
		return c.statusCall(fxpRename, func(w *writer) { w.str(a); w.str(b) })
	}
	c.fsys.WriteFile("/upload/a", []byte("A"), 0o644)
	c.fsys.WriteFile("/upload/b", []byte("B"), 0o644)
	// Section 6.5: an existing target is an error in version 3.
	wantCode(t, "rename onto existing", rename("/upload/a", "/upload/b"), fxFailure)
	wantCode(t, "rename missing", rename("/upload/none", "/upload/c"), fxNoSuchFile)
	if err := rename("/upload/a", "/upload/c"); err != nil {
		t.Fatal(err)
	}
	wantCode(t, "rename into own subtree", rename("/upload", "/upload/sub"), fxFailure)

	// posix-rename@openssh.com replaces the target.
	typ, r := c.extended("posix-rename@openssh.com", func(w *writer) { w.str("/upload/c"); w.str("/upload/b") })
	if err := asStatus(typ, r); err != nil {
		t.Fatal(err)
	}
	if got, _ := c.fsys.ReadFile("/upload/b", 0); string(got) != "A" {
		t.Errorf("after posix-rename: %q", got)
	}
}

func TestLinksUnsupported(t *testing.T) {
	c := start(t, testQuota)
	wantCode(t, "readlink", c.statusCall(fxpReadlink, func(w *writer) { w.str("/README.txt") }), fxOpUnsupported)
	wantCode(t, "symlink", c.statusCall(fxpSymlink, func(w *writer) { w.str("/upload/l"); w.str("/README.txt") }), fxOpUnsupported)
	wantCode(t, "hardlink", asStatus(c.extended("hardlink@openssh.com", func(w *writer) { w.str("/README.txt"); w.str("/upload/h") })), fxOpUnsupported)
}

func TestExtensions(t *testing.T) {
	c := start(t, 1<<20)
	c.fsys.WriteFile("/upload/x", make([]byte, 8192), 0o644)

	u64s := func(typ byte, r *reader, n int) []uint64 {
		t.Helper()
		if typ != fxpExtendedReply {
			t.Fatalf("type %d: %v", typ, asStatus(typ, r))
		}
		var v []uint64
		for range n {
			v = append(v, r.u64())
		}
		if r.bad || len(r.b) != 0 {
			t.Fatal("malformed EXTENDED_REPLY")
		}
		return v
	}
	typ, r := c.extended("limits@openssh.com", nil)
	if v := u64s(typ, r, 4); fmt.Sprint(v) != fmt.Sprint([]uint64{256 << 10, 255 << 10, 255 << 10, 64}) {
		t.Errorf("limits %v", v)
	}
	typ, r = c.extended("statvfs@openssh.com", func(w *writer) { w.str("/upload") })
	v := u64s(typ, r, 11)
	if v[0] != 4096 || v[1] != 4096 || v[2] != 256 || v[3] != 254 || v[4] != 254 || v[10] != 255 || v[6] >= v[5] {
		t.Errorf("statvfs %v", v)
	}
	wantCode(t, "statvfs missing", asStatus(c.extended("statvfs@openssh.com", func(w *writer) { w.str("/none") })), fxNoSuchFile)

	h := mustOpen(t, c, "/upload/x", fxfRead, attrs{})
	typ, r = c.extended("fstatvfs@openssh.com", func(w *writer) { w.str(h) })
	u64s(typ, r, 11)
	wantCode(t, "fstatvfs bogus", asStatus(c.extended("fstatvfs@openssh.com", func(w *writer) { w.str("zz") })), fxFailure)
	if err := asStatus(c.extended("fsync@openssh.com", func(w *writer) { w.str(h) })); err != nil {
		t.Error(err)
	}
	wantCode(t, "fsync bogus", asStatus(c.extended("fsync@openssh.com", func(w *writer) { w.str("zz") })), fxFailure)
	// Section 8: an unknown request MUST get OP_UNSUPPORTED.
	wantCode(t, "unknown extension", asStatus(c.extended("frobnicate@example.com", nil)), fxOpUnsupported)
	wantCode(t, "truncated posix-rename", asStatus(c.extended("posix-rename@openssh.com", func(w *writer) { w.str("/a") })), fxBadMessage)
}

func TestBogusHandles(t *testing.T) {
	c := start(t, testQuota)
	long := strings.Repeat("1", 300)
	for _, h := range []string{"", "999", "x", long, "\x00"} {
		_, err := c.read(h, 0, 1)
		wantCode(t, "read "+h, err, fxFailure)
		wantCode(t, "write "+h, c.writeAt(h, 0, []byte("x")), fxFailure)
		wantCode(t, "close "+h, c.closeH(h), fxFailure)
		wantCode(t, "readdir "+h, c.statusCall(fxpReaddir, func(w *writer) { w.str(h) }), fxFailure)
	}
}

func TestHandleLimit(t *testing.T) {
	c := start(t, testQuota)
	var hs []string
	for i := range MaxHandles {
		h, err := c.open("/README.txt", fxfRead, attrs{})
		if err != nil {
			t.Fatalf("handle %d: %v", i, err)
		}
		if len(h) > 256 {
			t.Fatal("handle longer than 256 bytes")
		}
		hs = append(hs, h)
	}
	_, err := c.open("/README.txt", fxfRead, attrs{})
	wantCode(t, "one handle too many", err, fxFailure)
	_, err = c.handleCall(fxpOpendir, func(w *writer) { w.str("/") })
	wantCode(t, "opendir over the limit", err, fxFailure)
	c.closeH(hs[0])
	if _, err := c.open("/README.txt", fxfRead, attrs{}); err != nil {
		t.Fatal(err)
	}
}

func TestBadMessages(t *testing.T) {
	c := start(t, testQuota)
	// OPEN cut after the name: BAD_MESSAGE with the right id.
	err := c.statusCall(fxpOpen, func(w *writer) { w.str("/x") })
	wantCode(t, "truncated OPEN", err, fxBadMessage)
	// A string longer than the packet.
	err = c.statusCall(fxpStat, func(w *writer) { w.u32(1 << 30); w.str("abc") })
	wantCode(t, "string beyond packet", err, fxBadMessage)
	// Section 5: unknown attribute bits are a protocol error.
	err = c.statusCall(fxpSetstat, func(w *writer) { w.str("/upload"); w.u32(0x100) })
	wantCode(t, "unknown attr flag", err, fxBadMessage)
	// Extended attributes are read and ignored, with a count bounded by
	// the packet whatever it says.
	err = c.statusCall(fxpMkdir, func(w *writer) {
		w.str("/upload/e")
		w.u32(attrExtended)
		w.u32(1)
		w.str("a@b")
		w.str("c")
	})
	if err != nil {
		t.Errorf("mkdir with extended attrs: %v", err)
	}
	err = c.statusCall(fxpMkdir, func(w *writer) { w.str("/upload/f"); w.u32(attrExtended); w.u32(0xffffffff) })
	wantCode(t, "extended count beyond packet", err, fxBadMessage)
	// Unknown packet type.
	wantCode(t, "type 99", c.statusCall(99, nil), fxOpUnsupported)
	// A request too short for its id is answered with id 0.
	c.write(rawPacket(fxpStat, 1, 2))
	typ, body := c.recv()
	if typ != fxpStatus || binary.BigEndian.Uint32(body) != 0 || binary.BigEndian.Uint32(body[4:]) != fxBadMessage {
		t.Errorf("short request: type %d body %x", typ, body)
	}
	// The session is still usable.
	if _, err := c.realpath("/"); err != nil {
		t.Fatal(err)
	}
}

func TestAwkwardNames(t *testing.T) {
	c := start(t, testQuota)
	for _, dir := range []string{"/names", "/unicode"} {
		names, _, err := c.readDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range names[2:] {
			p := dir + "/" + n.name
			want, err := c.fsys.ReadFile(p, 0)
			if err != nil {
				t.Fatal(err)
			}
			h := mustOpen(t, c, p, fxfRead, attrs{})
			got, err := c.read(h, 0, 1<<16)
			if len(want) == 0 {
				wantCode(t, p, err, fxEOF)
			} else if err != nil || !bytes.Equal(got, want) {
				t.Errorf("%s: %v %q", p, err, got)
			}
			c.closeH(h)
		}
	}
	for _, n := range []string{"new\nline", "tab\there", `quote"s'`, "back\\slash", "日本語 ✓", "-dash", " lead", strings.Repeat("z", 255)} {
		p := "/upload/" + n
		h := mustOpen(t, c, p, fxfWrite|fxfCreat, attrs{})
		c.writeAt(h, 0, []byte(n))
		c.closeH(h)
		if got, err := c.fsys.ReadFile(p, 0); err != nil || string(got) != n {
			t.Errorf("%q: %v %q", n, err, got)
		}
	}
	h := mustOpen(t, c, "/deep/1/2/3/4/5/6/7/8/9/10/11/12/13/14/15/16/bottom.txt", fxfRead, attrs{})
	if _, err := c.read(h, 0, 100); err != nil {
		t.Error(err)
	}
}

func TestLongname(t *testing.T) {
	fsys := vfs.New(0)
	fsys.WriteFile("/f", make([]byte, 1234), 0o640)
	fsys.Mkdir("/d", 0o755)
	old := time.Date(1978, 8, 1, 12, 0, 0, 0, time.UTC)
	recent := time.Date(2026, 12, 5, 9, 7, 0, 0, time.UTC)
	now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	fsys.Chtimes("/f", old)
	fsys.Chtimes("/d", recent)
	f, _ := fsys.Stat("/f")
	d, _ := fsys.Stat("/d")
	for _, tc := range []struct{ got, want string }{
		{longname("f", f, now), "-rw-r-----    1 pipelette pipelette     1234 Aug  1  1978 f"},
		{longname("d", d, now), "drwxr-xr-x    2 pipelette pipelette        0 Dec  5 09:07 d"},
	} {
		if tc.got != tc.want {
			t.Errorf("longname\n got %q\nwant %q", tc.got, tc.want)
		}
	}
}

func TestStatusOf(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code uint32
		msg  string
	}{
		{nil, fxOK, "Success"},
		{&fs.PathError{Op: "open", Path: "/x", Err: fs.ErrNotExist}, fxNoSuchFile, "No such file"},
		{&fs.PathError{Op: "open", Path: "/x", Err: fs.ErrPermission}, fxPermissionDenied, "Permission denied"},
		{&fs.PathError{Op: "write", Path: "/x", Err: vfs.ErrQuota}, fxFailure, "quota exceeded"},
		{&fs.PathError{Op: "mkdir", Path: "/x", Err: fs.ErrExist}, fxFailure, "file exists"},
		{&fs.PathError{Op: "remove", Path: "/x", Err: errors.New("directory not empty")}, fxFailure, "directory not empty"},
		{errUnsupported, fxOpUnsupported, "operation unsupported"},
		{errors.New("other"), fxFailure, "other"},
	} {
		code, msg := statusOf(tc.err)
		if code != tc.code || msg != tc.msg {
			t.Errorf("%v: %d %q", tc.err, code, msg)
		}
	}
}

// Changes stay in the session's clone.
func TestSessionIsolation(t *testing.T) {
	seed := vfs.Seed()
	c := startRaw(t, seed.Clone(testQuota))
	c.hello(3)
	h := mustOpen(t, c, "/upload/mine", fxfWrite|fxfCreat, attrs{})
	c.writeAt(h, 0, []byte("x"))
	if _, err := seed.Stat("/upload/mine"); err == nil {
		t.Error("upload reached the seed tree")
	}
}
