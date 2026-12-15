package vfs

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

func small(t *testing.T) *FS {
	t.Helper()
	f := New(0)
	for _, err := range []error{
		f.WriteFile("/a.txt", []byte("alpha"), 0o644),
		f.Mkdir("/dir", 0o755),
		f.WriteFile("/dir/b.txt", []byte("beta"), 0o644),
		f.AddGenerated("/gen.txt", 100, TextPattern),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func TestIOFS(t *testing.T) {
	if err := fstest.TestFS(small(t), "a.txt", "dir/b.txt", "gen.txt"); err != nil {
		t.Fatal(err)
	}
}

func TestCloneIsolation(t *testing.T) {
	base := small(t)
	c := base.Clone(0)
	if err := c.WriteFile("/a.txt", []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := c.WriteAt("/dir/b.txt", []byte("B"), 0); err != nil {
		t.Fatal(err)
	}
	if err := c.Remove("/gen.txt"); err != nil {
		t.Fatal(err)
	}
	a, _ := base.ReadFile("/a.txt", 0)
	b, _ := base.ReadFile("/dir/b.txt", 0)
	if string(a) != "alpha" || string(b) != "beta" {
		t.Errorf("base changed: %q %q", a, b)
	}
	if _, err := base.Stat("/gen.txt"); err != nil {
		t.Error("remove in clone removed from base")
	}
}

func TestQuota(t *testing.T) {
	f := small(t).Clone(10)
	if err := f.WriteFile("/x", []byte("12345678"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := f.WriteFile("/y", []byte("123"), 0o644)
	if !errors.Is(err, ErrQuota) {
		t.Errorf("want ErrQuota, got %v", err)
	}
	if f.Used() != 8 {
		t.Errorf("used %d", f.Used())
	}
}

// A write past the end is charged for the gap it fills: one byte at the
// end of the quota in each of several files does not get round it.
func TestQuotaSparseWrite(t *testing.T) {
	f := New(1 << 20)
	for i, name := range []string{"/a", "/b"} {
		if err := f.WriteFile(name, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := f.WriteAt(name, []byte("x"), 1<<20-1)
		if i == 0 && err != nil {
			t.Fatal(err)
		}
		if i == 1 && !errors.Is(err, ErrQuota) {
			t.Errorf("second sparse write: want ErrQuota, got %v (used %d)", err, f.Used())
		}
	}
	if f.Used() != 1<<20 {
		t.Errorf("used %d", f.Used())
	}
}

// A generated file made writable is charged for the copy a write makes
// of it; truncating it, for what it allocates.
func TestQuotaGeneratedCopy(t *testing.T) {
	base := New(0)
	base.AddGenerated("/gen", 1<<20, func(int64, []byte) {})
	f := base.Clone(1 << 19)
	if err := f.Chmod("/gen", 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt("/gen", []byte("x"), 0); !errors.Is(err, ErrQuota) {
		t.Errorf("write into a 1 MiB generated file with a 512 KiB quota: %v", err)
	}
	if err := f.Truncate("/gen", 1<<19+1); !errors.Is(err, ErrQuota) {
		t.Errorf("truncate past the quota: %v", err)
	}
	if err := f.Truncate("/gen", 1000); err != nil || f.Used() != 1000 {
		t.Errorf("truncate to 1000: %v, used %d", err, f.Used())
	}
}

// Empty files and directories are bounded too.
func TestMaxCreated(t *testing.T) {
	f := New(1 << 20)
	for i := range MaxCreated {
		if err := f.Mkdir(fmt.Sprintf("/d%d", i), 0o755); err != nil {
			t.Fatal(i, err)
		}
	}
	if err := f.Mkdir("/more", 0o755); !errors.Is(err, ErrQuota) {
		t.Errorf("mkdir past the limit: %v", err)
	}
	if err := f.WriteFile("/more", nil, 0o644); !errors.Is(err, ErrQuota) {
		t.Errorf("new file past the limit: %v", err)
	}
	if err := New(0).Mkdir("/x", 0o755); err != nil {
		t.Error(err)
	}
}

func TestWriteAtGrowAndTruncate(t *testing.T) {
	f := New(0)
	f.WriteFile("/f", nil, 0o644)
	if _, err := f.WriteAt("/f", []byte("xyz"), 5); err != nil {
		t.Fatal(err)
	}
	b, _ := f.ReadFile("/f", 0)
	if !bytes.Equal(b, []byte("\x00\x00\x00\x00\x00xyz")) {
		t.Errorf("got %q", b)
	}
	if err := f.Truncate("/f", 2); err != nil {
		t.Fatal(err)
	}
	if st, _ := f.Stat("/f"); st.Size() != 2 {
		t.Errorf("size %d", st.Size())
	}
}

func TestErrors(t *testing.T) {
	f := Seed()
	cases := []struct {
		name string
		err  error
		want error
	}{
		{"missing", func() error { _, e := f.Stat("/nope"); return e }(), fs.ErrNotExist},
		{"readonly dir", f.WriteFile("/readonly/new", []byte("x"), 0o644), fs.ErrPermission},
		{"readonly file", func() error { _, e := f.WriteAt("/readonly/locked.txt", []byte("x"), 0); return e }(), fs.ErrPermission},
		{"generated file", func() error { _, e := f.WriteAt("/big/10MiB.bin", []byte("x"), 0); return e }(), fs.ErrPermission},
		{"mkdir exists", f.Mkdir("/upload", 0o755), fs.ErrExist},
		{"remove root", f.Remove("/"), fs.ErrInvalid},
		{"rename into itself", f.Rename("/deep", "/deep/1/x"), fs.ErrInvalid},
	}
	for _, c := range cases {
		if !errors.Is(c.err, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, c.err, c.want)
		}
	}
	if err := f.Remove("/deep"); err == nil {
		t.Error("removed a non-empty directory")
	}
}

func TestRename(t *testing.T) {
	f := Seed().Clone(0)
	if err := f.Rename("/one-byte", "/upload/moved"); err != nil {
		t.Fatal(err)
	}
	if b, _ := f.ReadFile("/upload/moved", 0); string(b) != "x" {
		t.Errorf("content %q", b)
	}
	if st, err := f.Stat("/upload/moved"); err != nil || st.Name() != "moved" {
		t.Errorf("stat %v %v", st, err)
	}
}

func TestSeed(t *testing.T) {
	f := Seed()
	st, err := f.Stat("/big/100MiB.txt")
	if err != nil || st.Size() != 100<<20 {
		t.Fatalf("big text %v %v", st, err)
	}
	b := make([]byte, 42)
	if _, err := f.ReadAt("/big/100MiB.txt", b, 21*1000); err != nil {
		t.Fatal(err)
	}
	if string(b) != "pipelette 0000021000\npipelette 0000021021\n" {
		t.Errorf("pattern %q", b)
	}
	end := make([]byte, 10)
	n, err := f.ReadAt("/big/10MiB.bin", end, 10<<20-4)
	if n != 4 || err != io.EOF {
		t.Errorf("read past end: %d %v", n, err)
	}
	if _, err := f.ReadFile("/big/100MiB.txt", 1<<20); err == nil {
		t.Error("ReadFile limit ignored")
	}
	list, err := f.List("/")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range list {
		names = append(names, e.Name())
	}
	if got := strings.Join(names, " "); !strings.Contains(got, "README.txt") || !strings.Contains(got, "upload") {
		t.Errorf("root: %s", got)
	}
	if _, err := f.Stat("/deep/1/2/3/4/5/6/7/8/9/10/11/12/13/14/15/16/bottom.txt"); err != nil {
		t.Error(err)
	}
	if f.Used() != 0 {
		t.Errorf("seed counts against quota: %d", f.Used())
	}
	if err := fstest.TestFS(Seed().subForTest(t), "README.txt"); err != nil {
		t.Fatal(err)
	}
}

// subForTest drops /big so fstest does not read 110 MiB several times, and
// the backslash name, valid here (SFTP clients must cope with it) but not
// in io/fs.
func (f *FS) subForTest(t *testing.T) *FS {
	c := f.Clone(0)
	c.root.children["big"].children = map[string]*node{}
	delete(c.root.children["names"].children, `back\slash.txt`)
	return c
}

func TestJoinClean(t *testing.T) {
	cases := [][3]string{
		{"/", "a", "/a"}, {"/a", "../..", "/"}, {"/a", "/b", "/b"}, {"/a/b", "./c//d", "/a/b/c/d"},
	}
	for _, c := range cases {
		if got := Join(c[0], c[1]); got != c[2] {
			t.Errorf("Join(%q,%q)=%q want %q", c[0], c[1], got, c[2])
		}
	}
}

// Every content file is used by the manifest, and the manifest loads.
func TestSeedManifestComplete(t *testing.T) {
	raw, err := seedFS.ReadFile("res/seed/tree.json")
	if err != nil {
		t.Fatal(err)
	}
	files, err := fs.ReadDir(seedFS, "res/seed/files")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if !bytes.Contains(raw, []byte(`"src": "`+f.Name()+`"`)) {
			t.Errorf("seed/files/%s is not referenced by tree.json", f.Name())
		}
	}
	if b, _ := Seed().ReadFile("/crlf.txt", 0); !bytes.Contains(b, []byte("\r\n")) {
		t.Error("crlf.txt lost its CR LF")
	}
}

func TestManifestErrors(t *testing.T) {
	cases := map[string]string{
		"relative path":     `{"entries":[{"path":"a","src":"x"}]}`,
		"unknown generator": `{"entries":[{"path":"/a","generate":"nope","size":1}]}`,
		"missing src":       `{"entries":[{"path":"/a","src":"missing"}]}`,
		"no kind":           `{"entries":[{"path":"/a"}]}`,
		"bad mode":          `{"entries":[{"path":"/a","dir":true,"mode":"999"}]}`,
	}
	for name, m := range cases {
		src := fstest.MapFS{"m.json": {Data: []byte(m)}, "files/x": {Data: []byte("x")}}
		if _, err := FromManifest(src, "m.json", "files"); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// In-place writes must not leak into a clone, in either direction.
func TestInPlaceWritesStayPrivate(t *testing.T) {
	base := New(0)
	base.WriteFile("/f", []byte("aaaa"), 0o644)
	base.WriteAt("/f", []byte("b"), 4) // base owns and grows the file
	c := base.Clone(0)
	base.WriteAt("/f", []byte("X"), 0)
	c.WriteAt("/f", []byte("Y"), 1)
	b1, _ := base.ReadFile("/f", 0)
	b2, _ := c.ReadFile("/f", 0)
	if string(b1) != "Xaaab" || string(b2) != "aYaab" {
		t.Errorf("base %q clone %q", b1, b2)
	}
	if _, err := base.WriteAt("/f", []byte("z"), 1<<40); !errors.Is(err, ErrQuota) {
		t.Errorf("write at 1 TiB: %v", err)
	}
}

func BenchmarkSequentialUpload(b *testing.B) {
	chunk := make([]byte, 32<<10)
	for range b.N {
		f := New(0)
		f.WriteFile("/f", nil, 0o644)
		for off := int64(0); off < 32<<20; off += int64(len(chunk)) {
			f.WriteAt("/f", chunk, off)
		}
	}
}
