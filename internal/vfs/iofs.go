package vfs

import (
	"io"
	"io/fs"
)

var (
	_ fs.FS        = (*FS)(nil)
	_ fs.ReadDirFS = (*FS)(nil)
)

func toAbs(op, name string) (string, error) {
	if !fs.ValidPath(name) {
		return "", &fs.PathError{Op: op, Path: name, Err: fs.ErrInvalid}
	}
	return "/" + name, nil
}

// Open implements fs.FS.
func (f *FS) Open(name string) (fs.File, error) {
	p, err := toAbs("open", name)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat(p)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: underlying(err)}
	}
	if name == "." {
		st.name = "."
	}
	if st.IsDir() {
		entries, err := f.List(p)
		if err != nil {
			return nil, &fs.PathError{Op: "open", Path: name, Err: underlying(err)}
		}
		return &dirFile{info: st, entries: entries}, nil
	}
	return &file{fs: f, path: p, info: st}, nil
}

// ReadDir implements fs.ReadDirFS.
func (f *FS) ReadDir(name string) ([]fs.DirEntry, error) {
	p, err := toAbs("readdir", name)
	if err != nil {
		return nil, err
	}
	list, err := f.List(p)
	if err != nil {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: underlying(err)}
	}
	out := make([]fs.DirEntry, len(list))
	for i, e := range list {
		out[i] = e
	}
	return out, nil
}

func underlying(err error) error {
	if pe, ok := err.(*fs.PathError); ok {
		return pe.Err
	}
	return err
}

type file struct {
	fs   *FS
	path string
	info Info
	off  int64
}

func (fl *file) Stat() (fs.FileInfo, error) { return fl.info, nil }
func (fl *file) Close() error               { return nil }

func (fl *file) Read(b []byte) (int, error) {
	n, err := fl.fs.ReadAt(fl.path, b, fl.off)
	fl.off += int64(n)
	if n > 0 && err == io.EOF {
		err = nil
	}
	return n, err
}

func (fl *file) ReadAt(b []byte, off int64) (int, error) { return fl.fs.ReadAt(fl.path, b, off) }

func (fl *file) Seek(off int64, whence int) (int64, error) {
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		off += fl.off
	case io.SeekEnd:
		off += fl.info.size
	default:
		return 0, fs.ErrInvalid
	}
	if off < 0 {
		return 0, fs.ErrInvalid
	}
	fl.off = off
	return off, nil
}

type dirFile struct {
	info    Info
	entries []Info
	pos     int
}

func (d *dirFile) Stat() (fs.FileInfo, error) { return d.info, nil }
func (d *dirFile) Close() error               { return nil }
func (d *dirFile) Read([]byte) (int, error) {
	return 0, &fs.PathError{Op: "read", Path: d.info.name, Err: fs.ErrInvalid}
}

func (d *dirFile) ReadDir(n int) ([]fs.DirEntry, error) {
	rest := d.entries[d.pos:]
	if n <= 0 {
		d.pos = len(d.entries)
		out := make([]fs.DirEntry, len(rest))
		for i, e := range rest {
			out[i] = e
		}
		return out, nil
	}
	if len(rest) == 0 {
		return nil, io.EOF
	}
	if n > len(rest) {
		n = len(rest)
	}
	out := make([]fs.DirEntry, n)
	for i := range n {
		out[i] = rest[i]
	}
	d.pos += n
	return out, nil
}
