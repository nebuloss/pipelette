package sftp

import (
	"bytes"
	"context"
	"io"
	"testing"

	"github.com/nebuloss/pipelette/internal/vfs"
)

// FuzzServe feeds arbitrary bytes after a valid INIT: the server must
// neither panic nor hang, and must stop at the end of the input.
func FuzzServe(f *testing.F) {
	seedFS := vfs.Seed()
	init := rawPacket(fxpInit, 0, 0, 0, 3)
	add := func(typ byte, fill func(w *writer)) {
		var w writer
		w.start(typ)
		w.u32(1)
		fill(&w)
		f.Add(append([]byte(nil), w.finish()...))
	}
	add(fxpOpen, func(w *writer) {
		w.str("/upload/f")
		w.u32(fxfWrite | fxfCreat)
		w.attrs(attrs{flags: attrPermissions, perm: 0o644})
	})
	add(fxpOpen, func(w *writer) { w.str("/README.txt"); w.u32(fxfRead); w.attrs(attrs{}) })
	add(fxpRead, func(w *writer) { w.str("1"); w.u64(0); w.u32(100) })
	add(fxpWrite, func(w *writer) { w.str("1"); w.u64(1 << 40); w.str("x") })
	add(fxpOpendir, func(w *writer) { w.str("/") })
	add(fxpSetstat, func(w *writer) { w.str("/upload"); w.attrs(attrs{flags: attrSize | attrExtended, size: 1}) })
	add(fxpExtended, func(w *writer) { w.str("statvfs@openssh.com"); w.str("/") })
	add(fxpExtended, func(w *writer) { w.str("limits@openssh.com") })
	add(fxpRename, func(w *writer) { w.str("/upload"); w.str("/upload/x") })
	f.Add([]byte{0, 0, 0, 1, fxpStat})
	f.Add([]byte{0xff, 0xff, 0xff, 0xff})
	f.Fuzz(func(t *testing.T, in []byte) {
		stream := append(append([]byte(nil), init...), in...)
		ch := duplex{bytes.NewReader(stream), io.Discard}
		Serve(context.Background(), ch, seedFS.Clone(1<<20), nil)
	})
}

// FuzzReader checks the field decoder alone: no panic, and never more
// bytes consumed than given.
func FuzzReader(f *testing.F) {
	f.Add([]byte{0, 0, 0, 5, 'h', 'e', 'l', 'l', 'o'})
	f.Add([]byte{0x80, 0, 0, 0, 0xff, 0xff, 0xff, 0xff})
	f.Add([]byte{0, 0, 0, 0x0f, 0, 0, 0, 0, 0, 0, 0, 1})
	f.Fuzz(func(t *testing.T, in []byte) {
		r := &reader{b: in}
		r.attrs()
		r.str()
		r.u64()
		if len(r.b) > len(in) {
			t.Fatal("reader grew")
		}
		var w writer
		r = &reader{b: in}
		a := r.attrs()
		if !r.bad {
			w.attrs(a)
			back := (&reader{b: w.b}).attrs()
			if back != a {
				t.Fatalf("attrs round trip %+v -> %+v", a, back)
			}
		}
	})
}
