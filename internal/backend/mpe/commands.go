package mpe

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/nebuloss/pipelette/internal/cli"
	"github.com/nebuloss/pipelette/internal/mpe"
	"github.com/nebuloss/pipelette/internal/version"
)

// BYE (and EXIT at the root CI): the charges, then the end.
func (c *ci) bye(args string) error {
	c.out.line(msg("bye", "cpu", strconv.Itoa(c.cpu()), "connect", strconv.Itoa(c.connect()), "date", date(time.Now())))
	c.quit = true
	return nil
}

// HELLO in a session ends it and logs on again.
func (c *ci) helloCmd(args string) error {
	if !mpe.CanLogonAgain(c.s) {
		// The session was signed in by its protocol's own logon (telnet,
		// SSH) or runs without one: no host accounts to log on to.
		return ciErr(1403)
	}
	c.bye("")
	c.quit = false
	c.hello = "HELLO " + args
	return nil
}

// ECHO prints its parameters as typed, variables substituted.
func (c *ci) echo(args string) error { return c.line(args) }

// SHOWTIME: the date and time.
func (c *ci) showTime(args string) error {
	return c.line(msg("showtime", "date", date(time.Now())))
}

// SHOWME: the session's status (Commands Reference, SHOWME).
func (c *ci) showMe(args string) error {
	state := msg("showme.not-in-break")
	if c.inBreak {
		state = msg("showme.in-break")
	}
	ldev := strconv.Itoa(c.ldev)
	for _, l := range []string{
		msg("showme.user", "job", c.jobNum(), "user", c.id.User, "account", c.id.Account, "group", c.id.Group, "state", state),
		msg("showme.release", "release", release, "version", version.Version),
		msg("showme.current", "date", date(time.Now())),
		msg("showme.logon", "date", date(c.logon)),
		msg("showme.cpu", "cpu", strconv.Itoa(c.cpu()), "connect", strconv.Itoa(c.connect())),
		msg("showme.ldev", "ldev", ldev),
	} {
		if err := c.line(l); err != nil {
			return err
		}
	}
	return nil
}

// SHOWJOB [STATUS | @ | @S | #Snnn]: this session's line and the
// counts (other sessions are not this host's to show).
func (c *ci) showJob(args string) error {
	a := strings.ToUpper(strings.TrimSpace(args))
	a = strings.TrimPrefix(a, "JOB=")
	status := a == "STATUS"
	switch a {
	case "", "@", "@S", "STATUS", c.jobNum():
	case "@J":
		return ciWarn(431)
	default:
		return ciErr(1501)
	}
	if !status {
		intro := strings.ToUpper(c.logon.Format("Mon 3:04PM"))
		intro = strings.TrimSuffix(intro, "M")
		ldev := strconv.Itoa(c.ldev)
		for _, l := range []string{
			msg("showjob.header"), "",
			fmt.Sprintf("%-7s %-6s %4s %-4s %-8s %-11s %s", c.jobNum(), msg("showjob.exec-state"), "", ldev, ldev, intro, c.jobName()),
			"",
		} {
			if err := c.line(l); err != nil {
				return err
			}
		}
	}
	for _, l := range []string{
		msg("showjob.jobs", "n", "1"),
		fmt.Sprintf("%5d %s", 0, msg("showjob.intro")),
		fmt.Sprintf("%5d %s", 0, msg("showjob.wait", "deferred", "0")),
		fmt.Sprintf("%5d %s", 1, msg("showjob.exec", "sessions", "1")),
		fmt.Sprintf("%5d %s", 0, msg("showjob.susp")),
		msg("showjob.limits"),
	} {
		if err := c.line(l); err != nil {
			return err
		}
	}
	return nil
}

// RESUME and ABORT are BREAK's (exec handles them there).
func (c *ci) resume(args string) error {
	if c.inBreak {
		return ciWarn(1670)
	}
	return ciErr(1686)
}

func (c *ci) abortCmd(args string) error {
	if c.inBreak {
		return ciErr(991)
	}
	return ciErr(1686)
}

// LISTREDO: the command history, numbered.
func (c *ci) listRedo(args string) error {
	for i := 0; i < c.hist.Len(); i++ {
		if err := c.line(fmt.Sprintf("%4d) %s", i+1, c.hist.At(i))); err != nil {
			return err
		}
	}
	return nil
}

// DO [n | -n | text]: runs a command of the history again (the last
// one; number n; the n-th before; the last that starts with text).
func (c *ci) do(args string) error {
	a := strings.TrimSpace(args)
	n := c.hist.Len()
	idx := n - 1
	if a != "" {
		if k, err := strconv.Atoi(a); err == nil {
			if k < 0 {
				idx = n + k
			} else {
				idx = k - 1
			}
		} else {
			idx = -1
			for i := n - 1; i >= 0; i-- {
				if strings.HasPrefix(strings.ToUpper(c.hist.At(i)), strings.ToUpper(a)) {
					idx = i
					break
				}
			}
		}
	}
	if idx < 0 || idx >= n {
		return ciWarn(8121)
	}
	line := c.hist.At(idx)
	c.out.line(line)
	_, err := c.exec(line)
	return err
}

// HELP [command | program | CIERR n | CIWARN n]
func (c *ci) help(args string) error {
	params, _ := cli.Params(args, ",; ")
	if len(params) == 0 {
		if err := c.line(msg("help.intro")); err != nil {
			return err
		}
		names := commands.Names()
		for i := 0; i < len(names); i += 6 {
			var row []string
			for _, n := range names[i:min(i+6, len(names))] {
				row = append(row, fmt.Sprintf("%-10s", n))
			}
			if err := c.line(strings.TrimRight(strings.Join(row, " "), " ")); err != nil {
				return err
			}
		}
		return c.line(msg("help.programs", "names", strings.Join(programNames(), ", ")))
	}
	topic := strings.ToUpper(params[0].Value)
	if (topic == "CIERR" || topic == "CIWARN") && len(params) > 1 {
		n, err := strconv.Atoi(params[1].Value)
		warn := topic == "CIWARN"
		e := &ciError{n: n, warn: warn}
		switch {
		case err != nil:
		case text.Has(e.key()):
			return c.line(e.Error())
		case mpe.Known(n, warn):
			// The logon's errors are the host's (internal/mpe).
			return c.line((&mpe.Error{N: n, Warn: warn}).Error())
		}
		return c.line(msg("help.none", "topic", strings.ToUpper(args)))
	}
	name, _, err := commands.Lookup(topic)
	if err != nil {
		p := findProgram(topic)
		if p == nil {
			return c.line(msg("help.none", "topic", topic))
		}
		name = p.name
	}
	h := cli.HelpOf(text, "cmd.", name)
	if err := c.line(msg("help.syntax", "usage", h.Usage)); err != nil {
		return err
	}
	return c.line(h.Summary)
}

// RUN progfile [;INFO=...] [;PARM=n]
func (c *ci) run(args string) error {
	params, err := cli.Params(args, ",;")
	if err != nil || len(params) == 0 || params[0].Value == "" {
		return ciErr(1428)
	}
	p := findProgram(params[0].Value)
	if p == nil {
		return ciErr(622, "name", strings.ToUpper(params[0].Value))
	}
	parm := 0
	for _, q := range params[1:] {
		key, val, _ := strings.Cut(q.Value, "=")
		if strings.EqualFold(strings.TrimSpace(key), "PARM") {
			parm, _ = parseInt(strings.TrimSpace(val))
		}
	}
	c.prog = p
	err = p.run(c, parm)
	c.prog = nil
	if err == errAborted {
		c.fail(ciErr(989))
		if a := c.after; a != "" {
			c.after = ""
			_, err := c.exec(a)
			return err
		}
		return nil
	}
	return err
}
