package shell

import (
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nebuloss/pipelette/internal/backend/echo"
	"github.com/nebuloss/pipelette/internal/ldisc"
	"github.com/nebuloss/pipelette/internal/pattern"
	"github.com/nebuloss/pipelette/internal/vfs"
)

func init() {
	Register("help", "list commands, or describe one", "[command]", help)
	Register("exit", "end the session", "[status]", exit)
	Register("logout", "end the session", "", exit)
	Register("info", "what the session negotiated: protocol, terminal, size, ...", "", info)
	Register("whoami", "the account you logged in with", "", func(c *Context) int { c.Printf("%s\n", c.S.User()); return 0 })
	Register("env", "variables the client sent", "", env)
	Register("stty", "show or change the line discipline (POSIX termios)", "[-a] [sane|raw|cooked] [[-]flag...] [char value...]", stty)
	Register("echo", "print the arguments", "[word...]", func(c *Context) int { c.Printf("%s\n", strings.Join(c.Args[1:], " ")); return 0 })
	Register("date", "the server's date and time", "", func(c *Context) int { c.Printf("%s\n", time.Now().Format(time.UnixDate)); return 0 })
	Register("sleep", "wait (interruptible), e.g. to test keepalives", "seconds", sleep)
	Register("pwd", "current directory", "", func(c *Context) int { c.Printf("%s\n", c.Shell.Cwd); return 0 })
	Register("cd", "change directory", "[dir]", cd)
	Register("ls", "list files", "[-l] [-a] [path...]", ls)
	Register("cat", "print files (interruptible)", "file...", cat)
	Register("mkdir", "create directories", "dir...", mkdir)
	Register("rm", "remove files or empty directories", "path...", rm)
	Register("mv", "rename or move", "from to", mv)
	Register("chargen", "RFC 864 character pattern; endless until ^C without a count", "[lines]", chargen)
	Register("keys", "show the bytes each key sends; 'q' alone quits", "", keys)
}

func help(c *Context) int {
	if len(c.Args) > 1 {
		cmd, info, err := Commands.Lookup(c.Args[1])
		if err != nil {
			return c.Errorf("%v", err)
		}
		c.Printf("%s %s\n  %s\n", info.Name, cmd.Usage, info.Summary)
		return 0
	}
	c.Printf("Built-in commands:\n")
	for _, info := range Commands.Infos() {
		c.Printf("  %-8s %s\n", info.Name, info.Summary)
	}
	return 0
}

func exit(c *Context) int {
	status := 0
	if len(c.Args) > 1 {
		n, err := strconv.Atoi(c.Args[1])
		if err != nil {
			return c.Errorf("%q: numeric argument required", c.Args[1])
		}
		status = n
	}
	c.Shell.Exit(status)
	return status
}

func info(c *Context) int {
	s := c.S
	size := s.Size()
	sp := s.Speed()
	row := func(k, v string) { c.Printf("  %-18s %s\n", k, v) }
	c.Printf("Session %d\n", s.ID())
	row("protocol", s.Protocol())
	row("listener", s.Listener())
	if s.Local() != nil {
		row("server", s.Local().String())
	}
	if s.Remote() != nil {
		row("client", s.Remote().String())
	}
	row("user", s.User())
	row("TERM", s.Term())
	row("size", fmt.Sprintf("%d columns x %d rows (%d x %d pixels)", size.Cols, size.Rows, size.XPixels, size.YPixels))
	if sp.Tx != 0 || sp.Rx != 0 {
		row("speed", fmt.Sprintf("%d / %d bps", sp.Tx, sp.Rx))
	}
	row("since", s.Started().Format(time.RFC3339))
	row("server echo", strconv.FormatBool(s.LD().ServerEcho()))
	if n := s.LD().Overruns(); n > 0 {
		row("overruns", fmt.Sprintf("%d bytes dropped", n))
	}
	f := s.Files()
	row("files", fmt.Sprintf("%d of %d bytes used", f.Used(), f.Quota()))
	if facts := s.Facts(); len(facts) > 0 {
		c.Printf("Negotiated:\n")
		for _, fa := range facts {
			row(fa.Key, fa.Value)
		}
	}
	return 0
}

func env(c *Context) int {
	e := c.S.Env()
	keys := make([]string, 0, len(e))
	for k := range e {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		c.Printf("%s=%s\n", k, e[k])
	}
	return 0
}

// parseChar reads a special character value: ^X, ^?, undef, 0xNN or a
// single character.
func parseChar(s string) (byte, error) {
	switch {
	case s == "undef" || s == "^-":
		return ldisc.Disabled, nil
	case s == "^?":
		return 0x7f, nil
	case len(s) == 2 && s[0] == '^':
		ch := s[1]
		if ch >= 'a' && ch <= 'z' {
			ch -= 'a' - 'A'
		}
		if ch < '@' || ch > '_' {
			return 0, fmt.Errorf("invalid control character %q", s)
		}
		return ch - '@', nil
	case strings.HasPrefix(s, "0x"):
		v, err := strconv.ParseUint(s[2:], 16, 8)
		return byte(v), err
	case len(s) == 1:
		return s[0], nil
	}
	return 0, fmt.Errorf("invalid character %q", s)
}

func stty(c *Context) int {
	ld := c.S.LD()
	args := c.Args[1:]
	if len(args) == 0 || (len(args) == 1 && args[0] == "-a") {
		c.Printf("%s\n", ld.Modes().String())
		return 0
	}
	m := ld.Modes()
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch a {
		case "sane":
			cc := m.CC
			m = ldisc.Sane()
			m.CC = cc
			continue
		case "raw":
			m = ldisc.MakeRaw(m)
			continue
		case "cooked", "-raw":
			m.Set(ldisc.ICANON|ldisc.ECHO|ldisc.ISIG|ldisc.IEXTEN|ldisc.ICRNL|ldisc.IXON|ldisc.OPOST, true)
			continue
		}
		if cc, ok := ldisc.CCByName(a); ok {
			if i+1 >= len(args) {
				return c.Errorf("missing value for %q", a)
			}
			v, err := parseChar(args[i+1])
			if err != nil {
				return c.Errorf("%v", err)
			}
			m.CC[cc] = v
			i++
			continue
		}
		on := !strings.HasPrefix(a, "-")
		f, ok := ldisc.FlagByName(strings.TrimPrefix(a, "-"))
		if !ok {
			return c.Errorf("invalid argument %q", a)
		}
		m.Set(f, on)
	}
	ld.SetModes(m)
	return 0
}

func sleep(c *Context) int {
	if len(c.Args) != 2 {
		return c.Errorf("usage: sleep seconds")
	}
	d, err := strconv.ParseFloat(c.Args[1], 64)
	if err != nil || d < 0 {
		return c.Errorf("invalid time %q", c.Args[1])
	}
	deadline := time.Now().Add(time.Duration(d * float64(time.Second)))
	for time.Now().Before(deadline) {
		if c.Interrupted() {
			return 130
		}
		time.Sleep(min(50*time.Millisecond, time.Until(deadline)))
	}
	return 0
}

func (c *Context) path(p string) string { return vfs.Join(c.Shell.Cwd, p) }

func cd(c *Context) int {
	dir := "/"
	if len(c.Args) > 1 {
		dir = c.path(c.Args[1])
	}
	st, err := c.S.Files().Stat(dir)
	if err != nil {
		return c.Errorf("%v", err)
	}
	if !st.IsDir() {
		return c.Errorf("%s: not a directory", dir)
	}
	if _, err := c.S.Files().List(dir); err != nil {
		return c.Errorf("%v", err)
	}
	c.Shell.Cwd = dir
	return 0
}

func ls(c *Context) int {
	long, all := false, false
	var paths []string
	for _, a := range c.Args[1:] {
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			for _, f := range a[1:] {
				switch f {
				case 'l':
					long = true
				case 'a':
					all = true
				default:
					return c.Errorf("invalid option -- '%c'", f)
				}
			}
			continue
		}
		paths = append(paths, a)
	}
	if len(paths) == 0 {
		paths = []string{"."}
	}
	status := 0
	for i, p := range paths {
		abs := c.path(p)
		st, err := c.S.Files().Stat(abs)
		if err != nil {
			c.Errorf("%v", err)
			status = 2
			continue
		}
		entries := []vfs.Info{st}
		if st.IsDir() {
			if entries, err = c.S.Files().List(abs); err != nil {
				c.Errorf("%v", err)
				status = 2
				continue
			}
			if len(paths) > 1 {
				if i > 0 {
					c.Printf("\n")
				}
				c.Printf("%s:\n", p)
			}
		}
		for _, e := range entries {
			if !all && strings.HasPrefix(e.Name(), ".") {
				continue
			}
			name := e.Name()
			if e.IsDir() {
				name += "/"
			}
			if long {
				c.Printf("%s %12d %s %s\n", e.Mode(), e.Size(), e.ModTime().Format("2006-01-02 15:04"), name)
			} else {
				c.Printf("%s\n", name)
			}
		}
	}
	return status
}

func cat(c *Context) int {
	if len(c.Args) < 2 {
		return c.Errorf("usage: cat file...")
	}
	buf := make([]byte, 32<<10)
	for _, p := range c.Args[1:] {
		abs := c.path(p)
		var off int64
		for {
			if c.Interrupted() {
				c.Printf("\n")
				return 130
			}
			n, err := c.S.Files().ReadAt(abs, buf, off)
			if n > 0 {
				if _, werr := c.Out.Write(buf[:n]); werr != nil {
					return 1
				}
				off += int64(n)
			}
			if err == io.EOF {
				break
			}
			if err != nil {
				return c.Errorf("%v", err)
			}
		}
	}
	return 0
}

func each(c *Context, need int, f func(p string) error) int {
	if len(c.Args) < need+1 {
		return c.Errorf("missing operand")
	}
	status := 0
	for _, p := range c.Args[1:] {
		if err := f(c.path(p)); err != nil {
			c.Errorf("%v", err)
			status = 1
		}
	}
	return status
}

func mkdir(c *Context) int {
	return each(c, 1, func(p string) error { return c.S.Files().Mkdir(p, 0o755) })
}

func rm(c *Context) int { return each(c, 1, c.S.Files().Remove) }

func mv(c *Context) int {
	if len(c.Args) != 3 {
		return c.Errorf("usage: mv from to")
	}
	to := c.path(c.Args[2])
	if st, err := c.S.Files().Stat(to); err == nil && st.IsDir() {
		to = vfs.Join(to, path.Base(vfs.Clean(c.Args[1])))
	}
	if err := c.S.Files().Rename(c.path(c.Args[1]), to); err != nil {
		return c.Errorf("%v", err)
	}
	return 0
}

func chargen(c *Context) int {
	count := -1
	if len(c.Args) > 1 {
		n, err := strconv.Atoi(c.Args[1])
		if err != nil || n < 0 {
			return c.Errorf("invalid line count %q", c.Args[1])
		}
		count = n
	}
	var line []byte
	for i := 0; count < 0 || i < count; i++ {
		if i%16 == 0 && c.Interrupted() {
			c.Printf("\n")
			return 130
		}
		line = pattern.ChargenLine(line[:0], i)
		// The pattern ends in CR LF; the line discipline adds the CR.
		line = append(line[:len(line)-2], '\n')
		if _, err := c.Out.Write(line); err != nil {
			return 1
		}
	}
	return 0
}

func keys(c *Context) int {
	ld := c.S.LD()
	saved := ld.Modes()
	defer ld.SetModes(saved)
	m := ldisc.MakeRaw(saved)
	m.Set(ldisc.OPOST|ldisc.ONLCR, true)
	ld.SetModes(m)
	c.Printf("Press keys to see the bytes they send. 'q' alone quits.\n")
	buf := make([]byte, 256)
	for {
		n, err := c.S.Read(buf)
		if errors.Is(err, ldisc.ErrInterrupted) {
			continue
		}
		if err != nil {
			return 0
		}
		if n == 1 && buf[0] == 'q' {
			return 0
		}
		c.Printf("%s", echo.Dump(buf[:n]))
	}
}
