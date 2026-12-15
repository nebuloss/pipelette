package ftp

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"
	"time"

	"github.com/nebuloss/pipelette/internal/vfs"
)

// listKind is what a listing command sends.
type listKind int

const (
	listLong    listKind = iota // LIST: ls -l lines
	listNames                   // NLST: names only (RFC 1123 4.1.2.4)
	listMachine                 // MLSD: RFC 3659 facts
)

// splitListArgs separates ls-style options ("-la") from the path, as
// most servers do for LIST and NLST: a path starting with "-" is taken
// for options.
func splitListArgs(arg string) (opts, target string) {
	var o []string
	rest := arg
	for strings.HasPrefix(rest, "-") {
		tok, after, _ := strings.Cut(rest, " ")
		o = append(o, tok[1:])
		rest = strings.TrimLeft(after, " ")
	}
	return strings.Join(o, ""), rest
}

func (c *conn) cmdList(kind listKind, arg string) {
	opts, target := splitListArgs(arg)
	if kind == listMachine {
		// MLSD takes a path, never options.
		opts, target = "", arg
	}
	all := strings.ContainsAny(opts, "aA") || kind == listMachine
	p := c.path(target)
	lines, err := c.listLines(kind, p, target, all)
	switch {
	case err == nil:
	case kind == listMachine && errors.Is(err, errNotDir):
		c.reply(501, "Not a directory: use MLST for a file.")
		return
	case kind == listMachine:
		c.replyErr(err)
		return
	default:
		_, msg := fsReply(err)
		c.reply(450, msg)
		return
	}
	var body strings.Builder
	for _, l := range lines {
		body.WriteString(l)
		body.WriteString("\r\n")
	}
	n, err := c.transfer("Opening ASCII mode data connection for the file list.",
		func(dc io.ReadWriter, t *transfer) error {
			w, err := io.WriteString(dc, body.String())
			t.n.Add(int64(w))
			if err != nil {
				return errData{err}
			}
			return nil
		})
	c.log.Debug("Listed a directory over FTP", "path", p, "entries", len(lines), "bytes", n, "err", err)
}

// listLines lists p (target as the client gave it): a directory's
// entries, one file, or the names in p's directory matching p's last
// element when it is a wildcard pattern (NLST *.txt, for mget).
func (c *conn) listLines(kind listKind, p, target string, all bool) ([]string, error) {
	st, err := c.fs.Stat(p)
	if err != nil {
		if base := path.Base(p); strings.ContainsAny(base, "*?[") && kind != listMachine {
			return c.globLines(kind, path.Dir(p), base, target, all)
		}
		return nil, err
	}
	if !st.IsDir() {
		name := target
		if name == "" {
			name = st.Name()
		}
		switch kind {
		case listLong:
			return []string{lsLine(st, name, time.Now())}, nil
		case listNames:
			return []string{name}, nil
		}
		return nil, &fs.PathError{Op: "mlsd", Path: p, Err: errNotDir}
	}
	entries, err := c.fs.List(p)
	if err != nil {
		return nil, err
	}
	parentW := st.Mode().Perm()&0o200 != 0
	now := time.Now()
	var out []string
	for _, e := range entries {
		if !all && strings.HasPrefix(e.Name(), ".") {
			continue
		}
		switch kind {
		case listLong:
			out = append(out, lsLine(e, e.Name(), now))
		case listNames:
			out = append(out, e.Name())
		case listMachine:
			out = append(out, c.factsOf(e, parentW)+" "+e.Name())
		}
	}
	return out, nil
}

func (c *conn) globLines(kind listKind, dir, pattern, target string, all bool) ([]string, error) {
	if _, err := path.Match(pattern, ""); err != nil {
		return nil, &fs.PathError{Op: "list", Path: target, Err: fs.ErrInvalid}
	}
	entries, err := c.fs.List(dir)
	if err != nil {
		return nil, err
	}
	prefix := ""
	if i := strings.LastIndex(target, "/"); i >= 0 {
		prefix = target[:i+1]
	}
	now := time.Now()
	var out []string
	for _, e := range entries {
		if ok, _ := path.Match(pattern, e.Name()); !ok || !all && strings.HasPrefix(e.Name(), ".") && !strings.HasPrefix(pattern, ".") {
			continue
		}
		if kind == listLong {
			out = append(out, lsLine(e, prefix+e.Name(), now))
		} else {
			out = append(out, prefix+e.Name())
		}
	}
	if len(out) == 0 {
		return nil, &fs.PathError{Op: "list", Path: target, Err: fs.ErrNotExist}
	}
	return out, nil
}

// lsLine is one line of `ls -l`: mode, links, owner, group, size, date
// (time of day within six months, else the year), name.
func lsLine(i vfs.Info, name string, now time.Time) string {
	t := i.ModTime().UTC()
	when := t.Format("Jan _2  2006")
	if d := now.Sub(t); d < 182*24*time.Hour && d > -time.Hour {
		when = t.Format("Jan _2 15:04")
	}
	links := 1
	if i.IsDir() {
		links = 2
	}
	return fmt.Sprintf("%s %3d %-8s %-8s %8d %s %s", i.Mode().String(), links, "ftp", "ftp", i.Size(), when, name)
}

// factsOf gives the MLST facts that are on (RFC 3659 7); parentW says
// the directory holding the entry is writable (delete, rename).
func (c *conn) factsOf(i vfs.Info, parentW bool) string {
	var b strings.Builder
	perm := i.Mode().Perm()
	r, w, x := perm&0o400 != 0, perm&0o200 != 0, perm&0o100 != 0
	for _, f := range mlstFacts {
		if !c.facts[f] {
			continue
		}
		switch f {
		case "type":
			if i.IsDir() {
				b.WriteString("type=dir;")
			} else {
				b.WriteString("type=file;")
			}
		case "size":
			if !i.IsDir() {
				fmt.Fprintf(&b, "size=%d;", i.Size())
			}
		case "modify":
			fmt.Fprintf(&b, "modify=%s;", i.ModTime().UTC().Format(mdtmLayout))
		case "perm":
			var p []byte
			add := func(ok bool, c byte) {
				if ok {
					p = append(p, c)
				}
			}
			if i.IsDir() {
				add(w, 'c')
				add(parentW, 'd')
				add(x, 'e')
				add(parentW, 'f')
				add(r, 'l')
				add(w, 'm')
				add(w, 'p')
			} else {
				add(w, 'a')
				add(parentW, 'd')
				add(parentW, 'f')
				add(r, 'r')
				add(w, 'w')
			}
			fmt.Fprintf(&b, "perm=%s;", p)
		}
	}
	return b.String()
}

// cmdMlst describes one file or directory on the control connection
// (RFC 3659 7.2): the path, with the working directory by default.
func (c *conn) cmdMlst(arg string) {
	p := c.path(arg)
	st, err := c.fs.Stat(p)
	if err != nil {
		c.replyErr(err)
		return
	}
	parentW := false
	if ps, err := c.fs.Stat(path.Dir(p)); err == nil {
		parentW = ps.Mode().Perm()&0o200 != 0
	}
	c.listing(250, "Listing "+p, []string{c.factsOf(st, parentW) + " " + p}, "End")
}
