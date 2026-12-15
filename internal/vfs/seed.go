package vfs

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"strconv"
	"time"
)

// The seeded tree is described by seed/tree.json; file contents are in
// seed/files. Both are embedded at build time.
//
//go:embed res/seed/tree.json res/seed/files
var seedFS embed.FS

// Manifest is the format of seed/tree.json.
type Manifest struct {
	// MTime is given to every seeded entry, so listings are stable.
	MTime   time.Time `json:"mtime"`
	Entries []Entry   `json:"entries"`
}

// Entry is one seeded file or directory. Missing parent directories are
// created with mode 0755.
type Entry struct {
	Path string `json:"path"`
	Dir  bool   `json:"dir,omitempty"`
	// Src names a file under seed/files.
	Src string `json:"src,omitempty"`
	// Generate names a generator (see Generators); Size is the file size.
	Generate string `json:"generate,omitempty"`
	Size     int64  `json:"size,omitempty"`
	// Mode is octal ("0444"); default 0644 for files, 0755 for directories.
	Mode string `json:"mode,omitempty"`
}

// Generators are the content generators a manifest can name.
var Generators = map[string]Generator{
	"text":   TextPattern,
	"binary": BinaryPattern,
}

// TextPattern fills p with the content of a generated text file at off:
// lines "pipelette 0000000000\n" numbered by their starting offset, so
// any corruption is visible and the offset readable.
func TextPattern(off int64, p []byte) {
	const width = 21
	var line [width]byte
	copy(line[:], "pipelette ")
	line[width-1] = '\n'
	cur := int64(-1)
	for i := range p {
		pos := off + int64(i)
		if n := pos / width; n != cur {
			cur = n
			v := n * width
			for j := width - 2; j >= 10; j-- {
				line[j] = '0' + byte(v%10)
				v /= 10
			}
		}
		p[i] = line[pos%width]
	}
}

// BinaryPattern fills p with bytes 0..255 repeated, shifted by the
// block index, so every byte value appears and blocks differ.
func BinaryPattern(off int64, p []byte) {
	for i := range p {
		pos := off + int64(i)
		p[i] = byte(pos + pos/256)
	}
}

// Seed returns the standard test tree. It panics if the embedded
// manifest is broken, which the tests catch.
func Seed() *FS {
	f, err := FromManifest(seedFS, "res/seed/tree.json", "res/seed/files")
	if err != nil {
		panic(err)
	}
	return f
}

// FromManifest builds a tree from a manifest and its content directory.
func FromManifest(src fs.FS, manifest, files string) (*FS, error) {
	raw, err := fs.ReadFile(src, manifest)
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", manifest, err)
	}
	f := New(0)
	type chmod struct {
		path string
		mode fs.FileMode
	}
	// Permissions are applied last, so read-only directories can be filled.
	var modes []chmod
	for i, e := range m.Entries {
		where := fmt.Sprintf("%s: entry %d (%s)", manifest, i, e.Path)
		if e.Path == "" || e.Path[0] != '/' || Clean(e.Path) != e.Path {
			return nil, fmt.Errorf("%s: path must be absolute and clean", where)
		}
		if err := f.mkdirAll(path.Dir(e.Path)); err != nil {
			return nil, fmt.Errorf("%s: %w", where, err)
		}
		mode := fs.FileMode(0o644)
		switch {
		case e.Dir:
			mode = 0o755
		case e.Generate != "":
			// Writing would materialise the whole file in memory.
			mode = 0o444
		}
		if e.Mode != "" {
			v, err := strconv.ParseUint(e.Mode, 8, 32)
			if err != nil || v > 0o777 {
				return nil, fmt.Errorf("%s: invalid mode %q", where, e.Mode)
			}
			mode = fs.FileMode(v)
		}
		switch {
		case e.Dir:
			err = f.Mkdir(e.Path, 0o755)
		case e.Generate != "":
			gen, ok := Generators[e.Generate]
			if !ok {
				return nil, fmt.Errorf("%s: unknown generator %q", where, e.Generate)
			}
			if e.Size < 0 {
				return nil, fmt.Errorf("%s: negative size", where)
			}
			err = f.AddGenerated(e.Path, e.Size, gen)
		case e.Src != "":
			var data []byte
			if data, err = fs.ReadFile(src, path.Join(files, e.Src)); err == nil {
				err = f.WriteFile(e.Path, data, 0o644)
			}
		default:
			err = fmt.Errorf("needs dir, src or generate")
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", where, err)
		}
		if e.Mode != "" || e.Generate != "" {
			modes = append(modes, chmod{e.Path, mode})
		}
	}
	for i := len(modes) - 1; i >= 0; i-- {
		if err := f.Chmod(modes[i].path, modes[i].mode); err != nil {
			return nil, err
		}
	}
	if !m.MTime.IsZero() {
		var walk func(n *node)
		walk = func(n *node) {
			n.mod = m.MTime
			for _, c := range n.children {
				walk(c)
			}
		}
		walk(f.root)
	}
	f.used = 0
	return f, nil
}

func (f *FS) mkdirAll(p string) error {
	if p == "/" {
		return nil
	}
	if st, err := f.Stat(p); err == nil {
		if !st.IsDir() {
			return fmt.Errorf("%s is not a directory", p)
		}
		return nil
	}
	if err := f.mkdirAll(path.Dir(p)); err != nil {
		return err
	}
	return f.Mkdir(p, 0o755)
}
