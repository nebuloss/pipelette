package shell

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/nebuloss/pipelette/internal/kermit"
	"github.com/nebuloss/pipelette/internal/ldisc"
	"github.com/nebuloss/pipelette/internal/vfs"
)

// kermit transfers files with the terminal emulator's Kermit, in band,
// as C-Kermit's "kermit -s" and "kermit -r" do on a Unix host.

//go:embed res/text/kermit.json
var kermitJSON []byte

var kermitText = func() map[string]string {
	var m map[string]string
	if err := json.Unmarshal(kermitJSON, &m); err != nil {
		panic("shell: text/kermit.json: " + err.Error())
	}
	return m
}()

// kermitConfig is the protocol's configuration; tests shorten it. The
// first packet waits a second, as C-Kermit's does: a scripted client
// reading the "READY TO SEND" text would miss an earlier one.
var kermitConfig = kermit.Config{Delay: time.Second}

// maxKermitFile bounds a received file when the tree has no quota.
const maxKermitFile = 1 << 30

func init() { Register("kermit", kermitCmd) }

func kermitCmd(c *Context) int {
	var (
		send, recv, help bool
		files            []string
		as               string
	)
	args := c.Args[1:]
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") || len(a) < 2 {
			if !send {
				return c.Errorf("%q: give -s before the files (try 'kermit -h')", a)
			}
			files = append(files, a)
			continue
		}
		for _, f := range a[1:] {
			switch f {
			case 's':
				send = true
			case 'r':
				recv = true
			case 'h':
				help = true
			case 'i':
				// Binary mode: the only one.
			case 'a':
				if i+1 >= len(args) {
					return c.Errorf("-a needs a name")
				}
				i++
				as = args[i]
			default:
				return c.Errorf("invalid option -- '%c' (try 'kermit -h')", f)
			}
		}
	}
	switch {
	case help:
		c.Printf("%s", kermitText["usage"])
		return 0
	case send && recv:
		return c.Errorf("-s and -r together")
	case send && len(files) == 0:
		return c.Errorf("-s needs files")
	case as != "" && len(files) != 1:
		return c.Errorf("-a names one file")
	case !send && !recv:
		c.Printf("%s", kermitText["usage"])
		return 2
	}
	var sources []kermit.Source
	fsys := c.S.Files()
	for _, f := range files {
		abs := c.path(f)
		st, err := fsys.Stat(abs)
		if err != nil {
			return c.Errorf("%v", err)
		}
		if st.IsDir() {
			return c.Errorf("%s: is a directory", f)
		}
		name := path.Base(abs)
		if as != "" {
			name = as
		}
		sources = append(sources, kermit.Source{
			Name: name, Size: st.Size(), ModTime: st.ModTime(),
			ReadAt: func(p []byte, off int64) (int, error) { return fsys.ReadAt(abs, p, off) },
		})
	}

	// Raw: no echo, no CR/LF translation, no signals, no flow control;
	// what was typed after the command line is the transfer's. Raw
	// before the text: the other side may answer as soon as it reads it.
	ld := c.S.LD()
	saved := ld.Modes()
	ld.SetModes(ldisc.MakeRaw(saved))
	ready := kermitText["receive_ready"]
	if send {
		ready = kermitText["send_ready"]
	}
	c.Printf("%s", strings.ReplaceAll(ready, "\n", "\r\n"))
	port := &sessionPort{c: c, ahead: c.TypeAhead()}
	cfg := kermitConfig
	cfg.Log = c.S.Log()
	cfg.Interrupted = c.Interrupted
	var res kermit.Result
	// Packets are bytes, not text: the wire's own, whatever the
	// session's character set.
	c.S.SetWireInput(true)
	c.S.SetWireOutput(true)
	if send {
		res = kermit.Send(port, cfg, sources)
	} else {
		res = kermit.Receive(port, cfg, &vfsSink{c: c, fs: fsys})
	}
	c.S.SetWireInput(false)
	c.S.SetWireOutput(false)
	ld.SetReadDeadline(time.Time{})
	ld.SetModes(saved)

	for _, f := range res.Files {
		if f.Err != nil && f.Err != res.Err {
			c.Printf("%s", fill(kermitText["skipped"], "name", f.Name, "err", f.Err.Error()))
		}
	}
	count := res.OK()
	files1 := strconv.Itoa(count) + " " + kermitText["files"]
	if count == 1 {
		files1 = "1 " + kermitText["file"]
	}
	bytes := strconv.FormatInt(res.Bytes(), 10)
	switch {
	case res.Err != nil:
		c.Printf("%s", fill(kermitText["failed"], "err", res.Err.Error(), "files", files1, "bytes", bytes))
		return 1
	case send:
		c.Printf("%s", fill(kermitText["sent"], "files", files1, "bytes", bytes))
	default:
		c.Printf("%s", fill(kermitText["received"], "files", files1, "bytes", bytes))
	}
	if count != len(res.Files) {
		return 1
	}
	return 0
}

// fill replaces {key} by value in a text.
func fill(text string, kv ...string) string {
	for i := 0; i+1 < len(kv); i += 2 {
		text = strings.ReplaceAll(text, "{"+kv[i]+"}", kv[i+1])
	}
	return text
}

// sessionPort is the session in raw mode as the protocol's port: what
// was typed ahead first, then the line discipline, with its deadline.
type sessionPort struct {
	c     *Context
	ahead []byte
}

func (p *sessionPort) Read(b []byte) (int, error) {
	if len(p.ahead) > 0 {
		n := copy(b, p.ahead)
		p.ahead = p.ahead[n:]
		return n, nil
	}
	n, err := p.c.S.Read(b)
	if errors.Is(err, ldisc.ErrInterrupted) {
		return n, kermit.ErrInterrupted
	}
	return n, err
}

func (p *sessionPort) Write(b []byte) (int, error) { return p.c.S.Write(b) }

func (p *sessionPort) SetReadDeadline(t time.Time) error {
	p.c.S.LD().SetReadDeadline(t)
	return nil
}

// vfsSink stores received files in the current directory of the
// session's file tree.
type vfsSink struct {
	c  *Context
	fs *vfs.FS
}

// Create keeps the last part of the name the other Kermit sent (no
// directory of its choosing) and checks the file can be written.
func (s *vfsSink) Create(name string) (string, error) {
	base := name[strings.LastIndex(name, "/")+1:]
	if base == "" || base == "." || base == ".." {
		return "", fmt.Errorf("%q: invalid file name", name)
	}
	abs := s.c.path(base)
	dir, err := s.fs.Stat(s.c.Shell.Cwd)
	if err != nil {
		return "", fmt.Errorf("%s: %w", s.c.Shell.Cwd, unwrapPath(err))
	}
	if dir.Mode().Perm()&0o200 == 0 {
		return "", fmt.Errorf("%s: %w", s.c.Shell.Cwd, fs.ErrPermission)
	}
	if st, err := s.fs.Stat(abs); err == nil {
		switch {
		case st.IsDir():
			return "", fmt.Errorf("%s: is a directory", abs)
		case st.Mode().Perm()&0o200 == 0:
			return "", fmt.Errorf("%s: %w", abs, fs.ErrPermission)
		}
	}
	return abs, nil
}

// Room is what the quota leaves.
func (s *vfsSink) Room() int64 {
	q := s.fs.Quota()
	if q <= 0 {
		return maxKermitFile
	}
	return max(q-s.fs.Used(), 0)
}

func (s *vfsSink) Store(abs string, data []byte, mod time.Time) error {
	if err := s.fs.WriteFile(abs, data, 0o644); err != nil {
		return fmt.Errorf("%s: %w", abs, unwrapPath(err))
	}
	if !mod.IsZero() {
		s.fs.Chtimes(abs, mod)
	}
	return nil
}

// unwrapPath drops the operation of a path error: "permission denied"
// reads better after the name than "write /x: permission denied".
func unwrapPath(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}
