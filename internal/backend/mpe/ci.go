package mpe

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/nebuloss/pipelette/internal/cli"
	"github.com/nebuloss/pipelette/internal/mpe"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/termio"
	"github.com/nebuloss/pipelette/internal/version"
)

// ci is one session's command interpreter.
type ci struct {
	ctx   context.Context
	b     *Backend
	s     *session.Session
	out   writer
	id    mpe.Identity
	vars  *vars
	hist  cli.History
	logon time.Time
	ldev  int
	count int // commands run, for CPU=

	inBreak bool     // the CI runs in BREAK, a program suspended
	prog    *program // the program running, if any
	after   string   // a command to run once the program is aborted
	quit    bool     // BYE
	hello   string   // HELLO typed: a new session follows
}

// errAborted ends a program: ABORT in break, or the session ending.
var errAborted = errors.New("mpe: program aborted")

// errBroken ends a command the user broke.
var errBroken = errors.New("mpe: break")

func newCI(ctx context.Context, b *Backend, s *session.Session, id mpe.Identity) *ci {
	c := &ci{ctx: ctx, b: b, s: s, out: writer{s}, id: id, logon: time.Now(), ldev: 20 + int(s.ID()%1000)}
	c.vars = newVars(c)
	return c
}

// date is MPE's date and time: "THU, DEC 8, 1994, 1:15 PM".
func date(t time.Time) string { return strings.ToUpper(t.Format("Mon, Jan 2, 2006, 3:04 PM")) }

// release is what the banner and SHOWME give as MPE's release.
const release = "C.75.00"

func (c *ci) banner() {
	c.out.line(msg("banner", "release", release, "version", version.Version, "date", date(c.logon)))
}

// cpu and connect are the session's charges, as BYE and SHOWME show
// them: a second of CPU per ten commands, connect minutes rounded up.
func (c *ci) cpu() int     { return 1 + c.count/10 }
func (c *ci) connect() int { return int(time.Since(c.logon)/time.Minute) + 1 }

// root runs the CI until BYE (nil), HELLO (c.hello set) or the end of
// the session.
func (c *ci) root() error {
	for !c.quit && c.hello == "" {
		if _, err := c.interact(); err != nil {
			return err
		}
	}
	return nil
}

// action ends a break.
type action int

const (
	actNone action = iota
	actResume
	actAbort
)

// interact reads and runs one command line. In BREAK it reports RESUME
// and ABORT.
func (c *ci) interact() (action, error) {
	c.out.prompt(c.vars.str("HPPROMPT"))
	rec, err := c.s.ReadRecord(c.ctx, lineRead)
	if err != nil {
		return actNone, err
	}
	switch rec.Reason {
	case termio.ReasonCR, termio.ReasonCount:
	case termio.ReasonBreak:
		// Break at the prompt: a new prompt, on a new line.
		c.out.line("")
		return actNone, nil
	default:
		return actNone, nil
	}
	return c.exec(string(rec.Data))
}

// command is a CI command.
type command struct {
	run func(c *ci, args string) error
	// notInBreak: refused in BREAK (ABORT? YES/NO first).
	notInBreak bool
}

// commands is the CI's command table (filled by init: the commands
// refer to it).
var commands = &cli.Table[command]{Fold: true}

func init() {
	for name, cmd := range map[string]command{
		"ABORT":     {run: (*ci).abortCmd},
		"BYE":       {run: (*ci).bye, notInBreak: true},
		"DELETEVAR": {run: (*ci).deleteVar},
		"DO":        {run: (*ci).do},
		"ECHO":      {run: (*ci).echo},
		"EXIT":      {run: (*ci).bye, notInBreak: true},
		"HELLO":     {run: (*ci).helloCmd, notInBreak: true},
		"HELP":      {run: (*ci).help},
		"LISTF":     {run: (*ci).listf},
		"LISTREDO":  {run: (*ci).listRedo},
		"PRINT":     {run: (*ci).print},
		"RESUME":    {run: (*ci).resume},
		"RUN":       {run: (*ci).run, notInBreak: true},
		"SETVAR":    {run: (*ci).setVar},
		"SHOWJOB":   {run: (*ci).showJob},
		"SHOWME":    {run: (*ci).showMe},
		"SHOWTIME":  {run: (*ci).showTime},
		"SHOWVAR":   {run: (*ci).showVar},
	} {
		commands.Add(name, 0, cmd)
	}
}

// exec runs one command line.
func (c *ci) exec(line string) (action, error) {
	line = strings.TrimSpace(line)
	line = strings.TrimSpace(strings.TrimPrefix(line, ":"))
	if line == "" {
		return actNone, nil
	}
	name, _ := cli.Command(line, ",;")
	if !strings.EqualFold(name, "DO") && !strings.EqualFold(name, "LISTREDO") {
		c.hist.Add(line)
	}
	expanded, err := c.vars.expand(line)
	if err != nil {
		c.fail(err)
		return actNone, nil
	}
	name, args := cli.Command(expanded, ",;")
	c.count++
	c.drainBreaks()
	cname, cmd, err := commands.Lookup(name)
	if err != nil {
		// An implied RUN: a program's name alone.
		if p := findProgram(name); p != nil && !strings.ContainsAny(name, "/") {
			cname, cmd, args = "RUN", command{run: (*ci).run, notInBreak: true}, name+" "+args
		} else {
			c.fail(ciErr(975))
			return actNone, nil
		}
	}
	if c.inBreak {
		switch {
		case cname == "RESUME" && strings.TrimSpace(args) == "":
			return actResume, nil
		case cname == "ABORT" && strings.TrimSpace(args) == "":
			return actAbort, nil
		case cmd.notInBreak:
			// "If, instead of RESUME, you enter another program command
			// [...] or one of the nonprogram commands (HELLO or BYE),
			// the command interpreter prints ABORT? (YES/NO)."
			if c.confirmAbort() {
				c.after = expanded
				return actAbort, nil
			}
			c.fail(ciErr(986))
			return actNone, nil
		}
	}
	err = cmd.run(c, args)
	switch {
	case err == nil:
		c.vars.setError(0, "")
	case errors.Is(err, errBroken):
		// Break aborted the command: the prompt again.
	default:
		var ce *ciError
		if errors.As(err, &ce) {
			c.fail(ce)
			return actNone, nil
		}
		return actNone, err
	}
	return actNone, nil
}

// fail shows a CI error and records it in CIERROR, HPCIERR and
// HPCIERRMSG (warnings only show).
func (c *ci) fail(err error) {
	c.out.err(err)
	if ce, ok := err.(*ciError); ok && !ce.warn {
		c.vars.setError(ce.n, ce.Text())
	}
}

// confirmAbort asks ABORT? (YES/NO).
func (c *ci) confirmAbort() bool {
	c.out.prompt(msg("break.abort-prompt"))
	rec, err := c.s.ReadRecord(c.ctx, lineRead)
	if err != nil {
		return false
	}
	a := strings.ToUpper(strings.TrimSpace(string(rec.Data)))
	return a == "YES" || a == "Y"
}

// drainBreaks forgets breaks already handled (those that ended a read).
func (c *ci) drainBreaks() {
	for {
		select {
		case <-c.s.Events():
		default:
			return
		}
	}
}

// broke reports, without waiting, whether the user pressed Break (or
// the interrupt key) since the command started.
func (c *ci) broke() bool {
	for {
		select {
		case e := <-c.s.Events():
			if e.Kind == session.EventBreak || (e.Kind == session.EventSignal && (e.Name == "INT" || e.Name == "QUIT")) {
				return true
			}
		case <-c.s.Done():
			return true
		default:
			return false
		}
	}
}

// line writes a line of a command's output; a break aborts the command
// (errBroken), or suspends the program running (BREAK, then RESUME or
// ABORT).
func (c *ci) line(text string) error {
	if c.broke() {
		if c.prog == nil {
			return errBroken
		}
		if err := c.breakMode(); err != nil {
			return err
		}
	}
	return c.out.line(text)
}

// breakMode suspends the program: the CI in BREAK until RESUME (nil) or
// ABORT (errAborted).
func (c *ci) breakMode() error {
	c.inBreak = true
	defer func() { c.inBreak = false }()
	for {
		act, err := c.interact()
		switch {
		case err != nil:
			return err
		case act == actResume:
			return nil
		case act == actAbort:
			return errAborted
		}
	}
}

// read is a program's read: a break suspends the program; RESUME says
// READ PENDING and reads again.
func (c *ci) read(o termio.ReadOpts) (termio.Record, error) {
	for {
		rec, err := c.s.ReadRecord(c.ctx, o)
		if err != nil || rec.Reason != termio.ReasonBreak {
			return rec, err
		}
		// The break prompt on a line of its own.
		c.out.line("")
		if err := c.breakMode(); err != nil {
			return rec, err
		}
		c.out.line(msg("break.read-pending"))
	}
}

func (c *ci) jobNum() string { return "#S" + strconv.FormatUint(c.s.ID(), 10) }

// jobName is the session as SHOWJOB names it: [SESSION,]USER.ACCOUNT.
func (c *ci) jobName() string {
	n := c.id.User + "." + c.id.Account
	if c.id.Session != "" {
		n = c.id.Session + "," + n
	}
	return n
}
