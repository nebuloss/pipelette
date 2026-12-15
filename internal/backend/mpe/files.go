package mpe

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"

	"github.com/nebuloss/pipelette/internal/cli"
	"github.com/nebuloss/pipelette/internal/vfs"
)

// MPE file names over the session's files: the home group (PUB) is the
// root directory, every other group a top-level directory, and a file
// is FILE.GROUP.ACCOUNT. A name becomes an MPE name by keeping the
// letters and digits before its first ".", in upper case, eight at most
// ("lines.txt" is LINES); names that give no valid MPE name, or one
// already taken in the group, are not shown.

// mpeName is the MPE name of a file or directory name, "" if none.
func mpeName(n string) string {
	stem, _, _ := strings.Cut(n, ".")
	var b strings.Builder
	for i := 0; i < len(stem); i++ {
		c := stem[i]
		if isAlpha(c) || (isDigit(c) && b.Len() > 0) {
			b.WriteByte(c)
		} else if !isDigit(c) && c != '-' && c != '_' {
			return "" // not a plain name (spaces, quotes, non-ASCII)
		}
	}
	s := strings.ToUpper(b.String())
	if len(s) > 8 {
		s = s[:8]
	}
	return s
}

// group is an MPE group and its directory.
type group struct{ name, dir string }

// groups lists the account's groups: the home group, then the
// top-level directories, by name.
func groups(fs *vfs.FS, o Options) []group {
	out := []group{{o.Group, "/"}}
	seen := map[string]bool{o.Group: true}
	list, _ := fs.List("/")
	var more []group
	for _, e := range list {
		if !e.IsDir() {
			continue
		}
		if n := mpeName(e.Name()); n != "" && !seen[n] {
			seen[n] = true
			more = append(more, group{n, "/" + e.Name()})
		}
	}
	sort.Slice(more, func(i, j int) bool { return more[i].name < more[j].name })
	return append(out, more...)
}

// groupDir is the directory of group g.
func groupDir(fs *vfs.FS, o Options, g string) (string, bool) {
	for _, gr := range groups(fs, o) {
		if gr.name == strings.ToUpper(g) {
			return gr.dir, true
		}
	}
	return "", false
}

// file is an MPE file of a group.
type file struct {
	name string
	path string
	info vfs.Info
}

// files lists a group's files by MPE name.
func files(fs *vfs.FS, dir string) []file {
	list, err := fs.List(dir)
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []file
	for _, e := range list {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		n := mpeName(e.Name())
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, file{n, vfs.Join(dir, e.Name()), e})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

// wildcard matches an MPE name against a pattern: @ is zero or more
// characters, # one digit, ? one letter or digit.
func wildcard(pat, name string) bool {
	if pat == "" {
		return name == ""
	}
	switch pat[0] {
	case '@':
		for i := 0; i <= len(name); i++ {
			if wildcard(pat[1:], name[i:]) {
				return true
			}
		}
		return false
	case '#':
		return name != "" && isDigit(name[0]) && wildcard(pat[1:], name[1:])
	case '?':
		return name != "" && isNameChar(name[0]) && wildcard(pat[1:], name[1:])
	}
	return name != "" && pat[0] == name[0] && wildcard(pat[1:], name[1:])
}

// checkPattern checks a name that may hold wildcards.
func checkPattern(p string) bool {
	if p == "" || len(p) > 8 && !strings.ContainsAny(p, "@") {
		return false
	}
	for i := 0; i < len(p); i++ {
		if !isNameChar(p[i]) && !strings.ContainsRune("@#?", rune(p[i])) {
			return false
		}
	}
	return true
}

// fileset is a parsed "file[.group[.account]]".
type fileset struct{ file, group, account string }

func (c *ci) parseFileset(s string, wild bool) (fileset, error) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if s == "" {
		s = "@"
	}
	parts := strings.Split(s, ".")
	if len(parts) > 3 {
		return fileset{}, ciErr(426)
	}
	fs := fileset{file: parts[0], group: c.id.Group, account: c.id.Account}
	if len(parts) > 1 {
		fs.group = parts[1]
	}
	if len(parts) > 2 {
		fs.account = parts[2]
	}
	for _, p := range []string{fs.file, fs.group, fs.account} {
		if !checkPattern(p) || (!wild && strings.ContainsAny(p, "@#?")) {
			return fileset{}, ciErr(426)
		}
	}
	return fs, nil
}

// match lists the files of a fileset, by group.
func (c *ci) match(fs fileset) map[group][]file {
	out := map[group][]file{}
	if !wildcard(fs.account, c.b.o.Account) {
		return out
	}
	for _, g := range groups(c.s.Files(), c.b.o) {
		if !wildcard(fs.group, g.name) {
			continue
		}
		for _, f := range files(c.s.Files(), g.dir) {
			if wildcard(fs.file, f.name) {
				out[g] = append(out[g], f)
			}
		}
	}
	return out
}

// LISTF [fileset][,listlevel][;listfile]
func (c *ci) listf(args string) error {
	params, err := cli.Params(args, ",;")
	if err != nil {
		return ciErr(426)
	}
	var set string
	level := 0
	for i, p := range params {
		switch {
		case p.Sep == ';':
			// The list file: output stays on the terminal.
		case i == 0:
			set = p.Value
		case i == 1:
			n, err := strconv.Atoi(strings.TrimSpace(p.Value))
			if err != nil {
				return ciErr(426)
			}
			level = n
		default:
			return ciErr(427)
		}
	}
	switch {
	case level == -1 || level == -3:
		return ciErr(422)
	case level < 0 || level > 2:
		level = 2
	}
	fs, err := c.parseFileset(set, true)
	if err != nil {
		return err
	}
	found := c.match(fs)
	if len(found) == 0 {
		c.out.err(ciWarn(431))
		return nil
	}
	gs := make([]group, 0, len(found))
	for g := range found {
		gs = append(gs, g)
	}
	sort.Slice(gs, func(i, j int) bool { return gs[i].name < gs[j].name })
	for _, g := range gs {
		if level > 0 || len(gs) > 1 {
			if err := c.line(""); err != nil {
				return err
			}
			if err := c.line(msg("listf.header", "account", c.b.o.Account, "group", g.name)); err != nil {
				return err
			}
		}
		if err := c.listGroup(found[g], level); err != nil {
			return err
		}
	}
	return nil
}

func (c *ci) listGroup(fl []file, level int) error {
	if err := c.line(""); err != nil {
		return err
	}
	if level == 0 {
		if err := c.line(msg("listf.names")); err != nil {
			return err
		}
		var row []string
		for i, f := range fl {
			row = append(row, fmt.Sprintf("%-8s", f.name))
			if len(row) == 8 || i == len(fl)-1 {
				if err := c.line(strings.TrimRight(strings.Join(row, "  "), " ")); err != nil {
					return err
				}
				row = row[:0]
			}
		}
		return c.line("")
	}
	title, columns := msg("listf.title"), fmt.Sprintf("%17s%s", "", msg("listf.columns"))
	if level == 2 {
		title += "  " + msg("listf.title.space")
		columns += "  " + msg("listf.columns.space")
	}
	for _, l := range []string{title, columns, ""} {
		if err := c.line(l); err != nil {
			return err
		}
	}
	for _, f := range fl {
		// MPE/iX lists byte-stream files with a record size of 1 byte
		// and type BA; EOF is their size in bytes.
		size := f.info.Size()
		l := fmt.Sprintf("%-8s           1B  BA  %10d  %10d", f.name, size, size)
		if level == 2 {
			sectors := (size + 255) / 256
			l += fmt.Sprintf("    1  %7d   1   1", sectors)
		}
		if err := c.line(l); err != nil {
			return err
		}
	}
	return c.line("")
}

// PRINT filereference [;OUT=..] [;START=n] [;END=n] [;PAGE=n]
func (c *ci) print(args string) error {
	params, err := cli.Params(args, ",;")
	if err != nil || len(params) == 0 || params[0].Value == "" {
		return ciErr(1428)
	}
	start, end := 1, 0
	for _, p := range params[1:] {
		key, val, _ := strings.Cut(strings.ToUpper(p.Value), "=")
		n, nerr := strconv.Atoi(strings.TrimSpace(val))
		switch strings.TrimSpace(key) {
		case "START":
			if nerr != nil || n < 1 {
				return ciErr(1428)
			}
			start = n
		case "END":
			if nerr != nil || n < 1 {
				return ciErr(1428)
			}
			end = n
		case "OUT", "PAGE", "NUM", "UNN":
			// Output stays on the terminal, unpaged, unnumbered.
		default:
			return ciErr(1428)
		}
	}
	fs, err := c.parseFileset(params[0].Value, false)
	if err != nil {
		return err
	}
	var f *file
	for _, list := range c.match(fs) {
		f = &list[0]
	}
	if f == nil {
		return ciErr(907)
	}
	return c.printFile(f.path, start, end)
}

// printFile writes a file's lines from start to end (0: the last), one
// record each.
func (c *ci) printFile(path string, start, end int) error {
	buf := make([]byte, 32<<10)
	var line []byte
	var off int64
	n := 0
	emit := func(l []byte) error {
		n++
		if n < start || (end > 0 && n > end) {
			return nil
		}
		return c.line(strings.TrimSuffix(string(l), "\r"))
	}
	for {
		k, err := c.s.Files().ReadAt(path, buf, off)
		off += int64(k)
		for _, b := range buf[:k] {
			if b != '\n' {
				line = append(line, b)
				continue
			}
			if err := emit(line); err != nil {
				return err
			}
			line = line[:0]
			if end > 0 && n >= end {
				return nil
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return ciErr(907)
		}
	}
	if len(line) > 0 {
		return emit(line)
	}
	return nil
}
