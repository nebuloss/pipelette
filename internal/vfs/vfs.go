// Package vfs is the in-memory file system every session sees through
// SFTP, SCP and the emulated shell. Nothing in it touches the host's disk.
//
// A seeded tree (Seed) holds test files; each session works on a Clone,
// so uploads, renames and deletions are private to the session and vanish
// with it. File contents are shared between clones until written
// (written files get a new slice), and large test files are generated on
// read instead of being stored.
//
// Paths are slash-separated and absolute ("/upload/a.txt"); relative
// paths are taken from "/". FS also implements io/fs.FS (with the
// io/fs naming rules, no leading slash) for read access.
package vfs

import (
	"errors"
	"io"
	"io/fs"
	"path"
	"sort"
	"strings"
	"sync"
	"time"
)

// ErrQuota is returned when a write would exceed the session's quota.
var ErrQuota = errors.New("vfs: quota exceeded")

// Generator produces the content of a generated file at an offset.
type Generator func(off int64, p []byte)

type node struct {
	name     string
	mode     fs.FileMode
	mod      time.Time
	data     []byte
	size     int64
	gen      Generator
	children map[string]*node
	// owned means data belongs to this tree alone and may be changed in
	// place; Clone clears it on both sides.
	owned bool
}

func (n *node) isDir() bool { return n.mode.IsDir() }

func (n *node) clone() *node {
	n.owned = false
	c := *n
	if n.children != nil {
		c.children = make(map[string]*node, len(n.children))
		for k, v := range n.children {
			c.children[k] = v.clone()
		}
	}
	return &c
}

// FS is one file tree.
type FS struct {
	mu      sync.RWMutex
	root    *node
	quota   int64
	used    int64
	created int // names created through this tree (WriteFile, Mkdir)
	now     func() time.Time
}

// MaxCreated bounds the files and directories a tree with a quota
// creates: the quota counts bytes, and empty files or directories cost
// none.
const MaxCreated = 16384

// create counts one more name created (f.mu held).
func (f *FS) create() error {
	if f.quota > 0 && f.created >= MaxCreated {
		return ErrQuota
	}
	f.created++
	return nil
}

// New returns an empty tree with a writable root. quota bounds the bytes
// written through this tree; 0 means unlimited.
func New(quota int64) *FS {
	return &FS{
		root:  &node{name: "/", mode: fs.ModeDir | 0o755, mod: time.Now(), children: map[string]*node{}},
		quota: quota,
		now:   time.Now,
	}
}

// Clone returns an independent copy with its own quota.
func (f *FS) Clone(quota int64) *FS {
	// A write lock: cloning marks the shared contents as not owned.
	f.mu.Lock()
	defer f.mu.Unlock()
	return &FS{root: f.root.clone(), quota: quota, now: f.now}
}

// Used is the number of bytes written so far.
func (f *FS) Used() int64 {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.used
}

// Quota is the byte limit, 0 for none.
func (f *FS) Quota() int64 { return f.quota }

// Clean turns any path into an absolute, cleaned one.
func Clean(p string) string { return path.Clean("/" + p) }

// Join resolves p against the directory cwd.
func Join(cwd, p string) string {
	if strings.HasPrefix(p, "/") {
		return Clean(p)
	}
	return Clean(cwd + "/" + p)
}

func pathErr(op, p string, err error) error { return &fs.PathError{Op: op, Path: p, Err: err} }

func (f *FS) lookup(p string) (*node, error) {
	n := f.root
	for _, part := range strings.Split(strings.TrimPrefix(Clean(p), "/"), "/") {
		if part == "" {
			continue
		}
		if !n.isDir() {
			return nil, fs.ErrNotExist
		}
		if n.mode.Perm()&0o100 == 0 {
			return nil, fs.ErrPermission
		}
		c, ok := n.children[part]
		if !ok {
			return nil, fs.ErrNotExist
		}
		n = c
	}
	return n, nil
}

// parent returns the directory that holds p and p's base name, checking
// the directory is writable.
func (f *FS) parent(op, p string) (*node, string, error) {
	p = Clean(p)
	if p == "/" {
		return nil, "", pathErr(op, p, fs.ErrInvalid)
	}
	dir, name := path.Split(p)
	d, err := f.lookup(dir)
	if err != nil {
		return nil, "", pathErr(op, p, err)
	}
	if !d.isDir() {
		return nil, "", pathErr(op, p, fs.ErrNotExist)
	}
	if d.mode.Perm()&0o200 == 0 {
		return nil, "", pathErr(op, p, fs.ErrPermission)
	}
	return d, name, nil
}

// Info describes a file.
type Info struct {
	name string
	size int64
	mode fs.FileMode
	mod  time.Time
}

func infoOf(n *node) Info {
	size := n.size
	if n.isDir() {
		size = 0
	}
	return Info{name: n.name, size: size, mode: n.mode, mod: n.mod}
}

func (i Info) Name() string               { return i.name }
func (i Info) Size() int64                { return i.size }
func (i Info) Mode() fs.FileMode          { return i.mode }
func (i Info) ModTime() time.Time         { return i.mod }
func (i Info) IsDir() bool                { return i.mode.IsDir() }
func (i Info) Sys() any                   { return nil }
func (i Info) Type() fs.FileMode          { return i.mode.Type() }
func (i Info) Info() (fs.FileInfo, error) { return i, nil }

var (
	_ fs.FileInfo = Info{}
	_ fs.DirEntry = Info{}
)

// Stat describes the file at p.
func (f *FS) Stat(p string) (Info, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	n, err := f.lookup(p)
	if err != nil {
		return Info{}, pathErr("stat", Clean(p), err)
	}
	return infoOf(n), nil
}

// List returns a directory's entries sorted by name.
func (f *FS) List(p string) ([]Info, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	n, err := f.lookup(p)
	if err != nil {
		return nil, pathErr("readdir", Clean(p), err)
	}
	if !n.isDir() {
		return nil, pathErr("readdir", Clean(p), errors.New("not a directory"))
	}
	if n.mode.Perm()&0o400 == 0 {
		return nil, pathErr("readdir", Clean(p), fs.ErrPermission)
	}
	out := make([]Info, 0, len(n.children))
	for _, c := range n.children {
		out = append(out, infoOf(c))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out, nil
}

// ReadAt reads a regular file's content at off.
func (f *FS) ReadAt(p string, b []byte, off int64) (int, error) {
	f.mu.RLock()
	n, err := f.lookup(p)
	if err == nil && n.isDir() {
		err = errors.New("is a directory")
	}
	if err == nil && n.mode.Perm()&0o400 == 0 {
		err = fs.ErrPermission
	}
	if err != nil {
		f.mu.RUnlock()
		return 0, pathErr("read", Clean(p), err)
	}
	data, size, gen := n.data, n.size, n.gen
	f.mu.RUnlock()
	return readAt(data, size, gen, b, off)
}

func readAt(data []byte, size int64, gen Generator, b []byte, off int64) (int, error) {
	if off < 0 {
		return 0, errors.New("negative offset")
	}
	if off >= size {
		return 0, io.EOF
	}
	n := int64(len(b))
	if off+n > size {
		n = size - off
	}
	if gen != nil {
		gen(off, b[:n])
	} else {
		copy(b[:n], data[off:off+n])
	}
	if int(n) < len(b) {
		return int(n), io.EOF
	}
	return int(n), nil
}

// ReadFile returns a whole file. Generated files larger than limit are
// refused, so a test file can't exhaust memory.
func (f *FS) ReadFile(p string, limit int64) ([]byte, error) {
	st, err := f.Stat(p)
	if err != nil {
		return nil, err
	}
	if st.IsDir() {
		return nil, pathErr("read", Clean(p), errors.New("is a directory"))
	}
	if limit > 0 && st.Size() > limit {
		return nil, pathErr("read", Clean(p), errors.New("file too large to read whole"))
	}
	b := make([]byte, st.Size())
	n, err := f.ReadAt(p, b, 0)
	if err != nil && err != io.EOF {
		return nil, err
	}
	return b[:n], nil
}

func (f *FS) charge(delta int64) error {
	if delta > 0 && f.quota > 0 && f.used+delta > f.quota {
		return ErrQuota
	}
	if delta > 0 {
		f.used += delta
	}
	return nil
}

// WriteFile creates or replaces a regular file.
func (f *FS) WriteFile(p string, data []byte, perm fs.FileMode) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, name, err := f.parent("write", p)
	if err != nil {
		return err
	}
	if old, ok := d.children[name]; ok {
		if old.isDir() {
			return pathErr("write", Clean(p), errors.New("is a directory"))
		}
		if old.mode.Perm()&0o200 == 0 {
			return pathErr("write", Clean(p), fs.ErrPermission)
		}
	} else if err := f.create(); err != nil {
		return pathErr("write", Clean(p), err)
	}
	if err := f.charge(int64(len(data))); err != nil {
		return pathErr("write", Clean(p), err)
	}
	d.children[name] = &node{name: name, mode: perm.Perm(), mod: f.now(), data: append([]byte(nil), data...), size: int64(len(data)), owned: true}
	d.mod = f.now()
	return nil
}

// WriteAt writes into an existing regular file, growing it as needed
// (what SFTP and SCP uploads use).
func (f *FS) WriteAt(p string, b []byte, off int64) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n, err := f.lookup(p)
	if err != nil {
		return 0, pathErr("write", Clean(p), err)
	}
	if n.isDir() {
		return 0, pathErr("write", Clean(p), errors.New("is a directory"))
	}
	if n.mode.Perm()&0o200 == 0 {
		return 0, pathErr("write", Clean(p), fs.ErrPermission)
	}
	if off < 0 {
		return 0, pathErr("write", Clean(p), fs.ErrInvalid)
	}
	end := off + int64(len(b))
	// A write far past the end would allocate the gap: bound the size
	// by the quota (or MaxFileSize) before allocating anything.
	if limit := f.maxSize(); end > limit {
		return 0, pathErr("write", Clean(p), ErrQuota)
	}
	// The gap a write past the end fills with zeros is allocated too:
	// it is charged, so sparse writes to many files cannot get round
	// the quota.
	cost := max(int64(len(b)), end-n.size)
	if !n.owned || n.gen != nil {
		// The copy made below is this tree's memory too (a generated
		// file made writable with Chmod is as large as it says).
		if n.size > f.maxSize() {
			return 0, pathErr("write", Clean(p), ErrQuota)
		}
		cost += n.size
	}
	if err := f.charge(cost); err != nil {
		return 0, pathErr("write", Clean(p), err)
	}
	if !n.owned || n.gen != nil {
		// Materialise generated or shared content before changing it.
		data := make([]byte, n.size, max(end, n.size))
		if _, err := readAt(n.data, n.size, n.gen, data, 0); err != nil && err != io.EOF {
			return 0, err
		}
		n.data, n.gen, n.owned = data, nil, true
	}
	if end > int64(len(n.data)) {
		// append grows the slice geometrically, so a sequential upload
		// costs linear time.
		n.data = append(n.data, make([]byte, end-int64(len(n.data)))...)
	}
	copy(n.data[off:], b)
	n.size, n.mod = int64(len(n.data)), f.now()
	return len(b), nil
}

// Truncate sets a regular file's size.
func (f *FS) Truncate(p string, size int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	n, err := f.lookup(p)
	if err != nil {
		return pathErr("truncate", Clean(p), err)
	}
	if n.isDir() || n.mode.Perm()&0o200 == 0 || size < 0 {
		return pathErr("truncate", Clean(p), fs.ErrPermission)
	}
	if size > f.maxSize() {
		return pathErr("truncate", Clean(p), ErrQuota)
	}
	cost := size - n.size
	if !n.owned || n.gen != nil {
		// Not this tree's yet: the new contents are all allocated here.
		cost = size
	}
	if err := f.charge(cost); err != nil {
		return pathErr("truncate", Clean(p), err)
	}
	data := make([]byte, size)
	if _, err := readAt(n.data, n.size, n.gen, data[:min(size, n.size)], 0); err != nil && err != io.EOF {
		return err
	}
	n.data, n.size, n.gen, n.owned, n.mod = data, size, nil, true, f.now()
	return nil
}

// Mkdir creates a directory.
func (f *FS) Mkdir(p string, perm fs.FileMode) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, name, err := f.parent("mkdir", p)
	if err != nil {
		return err
	}
	if _, ok := d.children[name]; ok {
		return pathErr("mkdir", Clean(p), fs.ErrExist)
	}
	if err := f.create(); err != nil {
		return pathErr("mkdir", Clean(p), err)
	}
	d.children[name] = &node{name: name, mode: fs.ModeDir | perm.Perm(), mod: f.now(), children: map[string]*node{}}
	d.mod = f.now()
	return nil
}

// Remove deletes a file or an empty directory.
func (f *FS) Remove(p string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, name, err := f.parent("remove", p)
	if err != nil {
		return err
	}
	n, ok := d.children[name]
	if !ok {
		return pathErr("remove", Clean(p), fs.ErrNotExist)
	}
	if n.isDir() && len(n.children) > 0 {
		return pathErr("remove", Clean(p), errors.New("directory not empty"))
	}
	delete(d.children, name)
	d.mod = f.now()
	return nil
}

// Rename moves oldp to newp. An existing regular file at newp is
// replaced (POSIX rename semantics, what posix-rename@openssh.com asks).
func (f *FS) Rename(oldp, newp string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	od, oname, err := f.parent("rename", oldp)
	if err != nil {
		return err
	}
	n, ok := od.children[oname]
	if !ok {
		return pathErr("rename", Clean(oldp), fs.ErrNotExist)
	}
	nd, nname, err := f.parent("rename", newp)
	if err != nil {
		return err
	}
	if n.isDir() && strings.HasPrefix(Clean(newp)+"/", Clean(oldp)+"/") {
		return pathErr("rename", Clean(newp), fs.ErrInvalid)
	}
	if t, ok := nd.children[nname]; ok && (t.isDir() || n.isDir()) {
		return pathErr("rename", Clean(newp), fs.ErrExist)
	}
	delete(od.children, oname)
	n.name = nname
	nd.children[nname] = n
	od.mod, nd.mod = f.now(), f.now()
	return nil
}

// Chmod changes permission bits.
func (f *FS) Chmod(p string, perm fs.FileMode) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	n, err := f.lookup(p)
	if err != nil {
		return pathErr("chmod", Clean(p), err)
	}
	n.mode = n.mode.Type() | perm.Perm()
	return nil
}

// Chtimes changes the modification time.
func (f *FS) Chtimes(p string, mod time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	n, err := f.lookup(p)
	if err != nil {
		return pathErr("chtimes", Clean(p), err)
	}
	n.mod = mod
	return nil
}

// AddGenerated creates a read-only file whose content is computed on
// read. It does not count against the quota.
func (f *FS) AddGenerated(p string, size int64, gen Generator) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, name, err := f.parent("create", p)
	if err != nil {
		return err
	}
	d.children[name] = &node{name: name, mode: 0o444, mod: f.now(), size: size, gen: gen}
	return nil
}

// MaxFileSize bounds a file when the tree has no quota.
const MaxFileSize = 1 << 30

func (f *FS) maxSize() int64 {
	if f.quota > 0 {
		return f.quota
	}
	return MaxFileSize
}
