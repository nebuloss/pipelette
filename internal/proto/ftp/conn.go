package ftp

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nebuloss/pipelette/internal/auth"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/vfs"
)

// maxWrongPasswords ends the connection.
const maxWrongPasswords = 3

// maxLine bounds a command line; RFC 959 sets no limit, real commands
// are far shorter.
const maxLine = 4096

// line is one command line from the client.
type line struct {
	text    string
	tooLong bool
}

// conn is one control connection.
type conn struct {
	h    *handler
	c    net.Conn
	s    *session.Session
	fs   *vfs.FS
	log  *slog.Logger
	wmu  sync.Mutex
	done chan struct{}
	// lines are the commands read; pending, those that arrived during a
	// transfer, served after it.
	lines   chan line
	pending []line

	user     string // from USER, waiting for PASS
	anon     bool   // USER was anonymous or ftp, with the option on
	signedIn bool
	name     string // who signed in
	fails    int
	quit     bool

	cwd     string
	ascii   bool  // TYPE A (the default) or I
	rest    int64 // REST marker for the next transfer
	rnfr    string
	pasv    *passive
	epsvAll bool
	facts   map[string]bool // MLST facts on
}

func (h *handler) Serve(ctx context.Context, nc net.Conn) error {
	s := h.env.NewSession(session.Params{
		Protocol: "ftp",
		Local:    nc.LocalAddr(),
		Remote:   nc.RemoteAddr(),
	})
	defer s.Close("connection ended")
	c := &conn{
		h: h, c: nc, s: s, fs: s.Files(), log: s.Log(),
		done:  make(chan struct{}),
		lines: make(chan line, 16),
		cwd:   "/", ascii: true,
		facts: map[string]bool{},
	}
	for _, f := range mlstFacts {
		c.facts[f] = true
	}
	defer close(c.done)
	defer c.closePassive()
	go c.read()
	c.multi(220, textLines(welcomeText))
	for !c.quit {
		l, ok := c.next(ctx)
		if !ok {
			return nil
		}
		c.dispatch(l)
	}
	return nil
}

// next is the next command: one that waited for a transfer to end, else
// one from the client. false: the client went away, stayed idle too long
// (RFC 1123 4.1.3.2), or the server is stopping.
func (c *conn) next(ctx context.Context) (line, bool) {
	if len(c.pending) > 0 {
		l := c.pending[0]
		c.pending = c.pending[1:]
		return l, true
	}
	var idle <-chan time.Time
	if secs := c.h.o.IdleSeconds; c.signedIn && secs > 0 {
		t := time.NewTimer(time.Duration(secs) * time.Second)
		defer t.Stop()
		idle = t.C
	}
	select {
	case l, ok := <-c.lines:
		return l, ok
	case <-idle:
		c.log.Info("Closed an idle FTP connection", "idle_seconds", c.h.o.IdleSeconds)
		c.reply(421, "Idle timeout: closing the control connection.")
	case <-ctx.Done():
	}
	return line{}, false
}

// textLines splits an embedded text into reply lines.
func textLines(s string) []string {
	return strings.Split(strings.TrimRight(strings.ReplaceAll(s, "\r\n", "\n"), "\n"), "\n")
}

// read collects command lines until the client goes away.
func (c *conn) read() {
	defer close(c.lines)
	r := bufio.NewReader(c.c)
	for {
		l, err := readLine(r, c.refuseOption)
		if err != nil {
			return
		}
		select {
		case c.lines <- l:
		case <-c.done:
			return
		}
	}
}

// Telnet bytes on the control connection (RFC 959 4.1, RFC 1123 4.1.2.12).
const (
	iac  = 255
	dont = 254
	do   = 253
	wont = 252
	will = 251
)

// readLine reads one command line, ending in CR LF (a bare LF is taken
// too). Telnet commands are removed: IAC IAC is a 0xFF byte, option
// negotiation is answered by refuse, IP, DM and the others are dropped.
// An IAC before a byte that is no Telnet command is dropped alone: the
// DM of a Synch travels as urgent data, which the kernel takes out of the
// stream, leaving its IAC before the next command (ABOR).
func readLine(r *bufio.Reader, refuse func(verb, opt byte)) (line, error) {
	var b []byte
	long := false
	for {
		ch, err := r.ReadByte()
		if err != nil {
			return line{}, err
		}
		if ch == iac {
			cmd, err := r.ReadByte()
			if err != nil {
				return line{}, err
			}
			switch {
			case cmd == iac:
			case cmd >= will:
				opt, err := r.ReadByte()
				if err != nil {
					return line{}, err
				}
				if refuse != nil {
					refuse(cmd, opt)
				}
				continue
			case cmd >= 240:
				continue
			default:
				ch = cmd
			}
		}
		if ch == '\n' {
			return line{text: strings.TrimSuffix(string(b), "\r"), tooLong: long}, nil
		}
		if len(b) < maxLine {
			b = append(b, ch)
		} else {
			long = true
		}
	}
}

// refuseOption answers Telnet negotiation: no option is ever on.
func (c *conn) refuseOption(verb, opt byte) {
	switch verb {
	case will:
		c.write(string([]byte{iac, dont, opt}))
	case do:
		c.write(string([]byte{iac, wont, opt}))
	}
}

func (c *conn) write(s string) {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	c.c.Write([]byte(s))
}

// reply sends a one-line reply.
func (c *conn) reply(code int, text string) {
	c.write(fmt.Sprintf("%d %s\r\n", code, oneLine(text)))
}

// multi sends a multi-line reply (RFC 959 4.2): "code-" on every line
// but the last, "code " on the last.
func (c *conn) multi(code int, lines []string) {
	var b strings.Builder
	for i, l := range lines {
		sep := "-"
		if i == len(lines)-1 {
			sep = " "
		}
		fmt.Fprintf(&b, "%d%s%s\r\n", code, sep, oneLine(l))
	}
	c.write(b.String())
}

// listing sends a multi-line reply whose body lines start with a space
// (RFC 2389 FEAT, RFC 3659 MLST, STAT): no body line can pass for the
// last line.
func (c *conn) listing(code int, first string, body []string, last string) {
	var b strings.Builder
	fmt.Fprintf(&b, "%d-%s\r\n", code, oneLine(first))
	for _, l := range body {
		fmt.Fprintf(&b, " %s\r\n", oneLine(l))
	}
	fmt.Fprintf(&b, "%d %s\r\n", code, oneLine(last))
	c.write(b.String())
}

// oneLine keeps a reply line on one line.
func oneLine(s string) string { return strings.NewReplacer("\r", " ", "\n", " ").Replace(s) }

// command is one FTP command's handler.
type command struct {
	fn func(c *conn, arg string)
	// open: allowed before sign-in.
	open bool
	// arg: an argument is required.
	arg bool
}

var commands map[string]command

// notImplemented are the commands recognised and refused with 502.
var notImplemented = map[string]string{
	"ACCT": "ACCT is not needed: no account is asked for.",
	"SITE": "No SITE command is available.",
	"PORT": "PORT is refused: pipelette opens no outgoing connection. Use PASV or EPSV.",
	"EPRT": "EPRT is refused: pipelette opens no outgoing connection. Use EPSV or PASV.",
	"AUTH": "No FTPS: AUTH is not available.",
	"PBSZ": "No FTPS: PBSZ is not available.",
	"PROT": "No FTPS: PROT is not available.",
	"STOU": "STOU is not implemented.",
	"SMNT": "SMNT is not implemented.",
	"REIN": "REIN is not implemented.",
}

func init() {
	commands = map[string]command{
		"USER": {fn: (*conn).cmdUser, open: true, arg: true},
		"PASS": {fn: (*conn).cmdPass, open: true},
		"QUIT": {fn: (*conn).cmdQuit, open: true},
		"NOOP": {fn: func(c *conn, _ string) { c.reply(200, "Command okay.") }, open: true},
		"SYST": {fn: func(c *conn, _ string) { c.reply(215, "UNIX Type: L8") }, open: true},
		"FEAT": {fn: (*conn).cmdFeat, open: true},
		"OPTS": {fn: (*conn).cmdOpts, open: true, arg: true},
		"HELP": {fn: (*conn).cmdHelp, open: true},
		"STAT": {fn: (*conn).cmdStat},
		"ABOR": {fn: func(c *conn, _ string) { c.reply(226, "No transfer to abort.") }},
		"ALLO": {fn: func(c *conn, _ string) { c.reply(202, "No storage allocation necessary.") }},
		"TYPE": {fn: (*conn).cmdType, arg: true},
		"MODE": {fn: (*conn).cmdMode, arg: true},
		"STRU": {fn: (*conn).cmdStru, arg: true},
		"PWD":  {fn: (*conn).cmdPwd},
		"XPWD": {fn: (*conn).cmdPwd},
		"CWD":  {fn: (*conn).cmdCwd, arg: true},
		"XCWD": {fn: (*conn).cmdCwd, arg: true},
		"CDUP": {fn: (*conn).cmdCdup},
		"XCUP": {fn: (*conn).cmdCdup},
		"MKD":  {fn: (*conn).cmdMkd, arg: true},
		"XMKD": {fn: (*conn).cmdMkd, arg: true},
		"RMD":  {fn: (*conn).cmdRmd, arg: true},
		"XRMD": {fn: (*conn).cmdRmd, arg: true},
		"DELE": {fn: (*conn).cmdDele, arg: true},
		"RNFR": {fn: (*conn).cmdRnfr, arg: true},
		"RNTO": {fn: (*conn).cmdRnto, arg: true},
		"SIZE": {fn: (*conn).cmdSize, arg: true},
		"MDTM": {fn: (*conn).cmdMdtm, arg: true},
		"REST": {fn: (*conn).cmdRest, arg: true},
		"PASV": {fn: (*conn).cmdPasv},
		"EPSV": {fn: (*conn).cmdEpsv},
		"LIST": {fn: func(c *conn, a string) { c.cmdList(listLong, a) }},
		"NLST": {fn: func(c *conn, a string) { c.cmdList(listNames, a) }},
		"MLSD": {fn: func(c *conn, a string) { c.cmdList(listMachine, a) }},
		"MLST": {fn: (*conn).cmdMlst},
		"RETR": {fn: (*conn).cmdRetr, arg: true},
		"STOR": {fn: func(c *conn, a string) { c.cmdStore(a, false) }, arg: true},
		"APPE": {fn: func(c *conn, a string) { c.cmdStore(a, true) }, arg: true},
	}
	for v := range notImplemented {
		v := v
		open := v == "ACCT" || v == "AUTH" || v == "PBSZ" || v == "PROT"
		commands[v] = command{fn: func(c *conn, _ string) { c.notImplemented(v) }, open: open}
	}
}

func (c *conn) notImplemented(verb string) {
	if verb == "PORT" || verb == "EPRT" {
		c.log.Info("Refused an FTP active data connection: pipelette opens no outgoing connection", "command", verb)
	}
	c.reply(502, notImplemented[verb])
}

// keepsRest are the commands a REST marker survives, between REST and
// the transfer it is for.
var keepsRest = map[string]bool{"REST": true, "PASV": true, "EPSV": true, "TYPE": true, "MODE": true, "STRU": true, "NOOP": true}

func (c *conn) dispatch(l line) {
	if l.tooLong {
		c.reply(500, "Command line too long.")
		return
	}
	verb, arg, _ := strings.Cut(l.text, " ")
	verb = strings.ToUpper(verb)
	if verb == "PASS" {
		c.log.Debug("Received an FTP command", "command", verb)
	} else {
		c.log.Debug("Received an FTP command", "command", verb, "arg", arg)
	}
	cmd, ok := commands[verb]
	switch {
	case !ok:
		c.reply(500, "Unknown command.")
	case !cmd.open && !c.signedIn:
		c.reply(530, "Please sign in with USER and PASS.")
	case cmd.arg && arg == "":
		c.reply(501, "Syntax error in parameters or arguments.")
	default:
		cmd.fn(c, arg)
	}
	if !keepsRest[verb] {
		c.rest = 0
	}
	if verb != "RNFR" {
		c.rnfr = ""
	}
}

func (c *conn) cmdUser(name string) {
	if c.signedIn {
		c.reply(530, "Already signed in; a connection cannot change user.")
		return
	}
	c.user = name
	c.anon = c.h.o.Anonymous && (strings.EqualFold(name, "anonymous") || strings.EqualFold(name, "ftp"))
	if c.anon {
		c.reply(331, "Anonymous sign-in: send your e-mail address as the password.")
		return
	}
	// An account without a password is signed in at once: RFC 959
	// 4.1.1 lets USER alone suffice (230), and clients send PASS only
	// after 331.
	if c.h.env.Users != nil {
		if u, ok := c.h.env.Users.Lookup(name); ok && u.Open() {
			c.user = ""
			c.signIn(u.Name)
			return
		}
	}
	c.reply(331, "Password required for "+name+".")
}

func (c *conn) cmdPass(pass string) {
	switch {
	case c.signedIn:
		c.reply(202, "Already signed in.")
		return
	case c.user == "":
		c.reply(503, "Send USER first.")
		return
	}
	name, ok := c.user, false
	if c.anon {
		name, ok = "anonymous", true
	} else if c.h.env.Users != nil {
		_, ok = c.h.env.Users.Password(name, pass)
	}
	c.user = ""
	if !ok {
		c.fails++
		c.log.Warn("Refused an FTP sign-in", "user", name, "attempt", c.fails)
		c.reply(530, "Sign-in incorrect.")
		if c.fails >= maxWrongPasswords {
			c.log.Info("Closed an FTP connection after three wrong passwords", "user", name)
			c.quit = true
		}
		return
	}
	c.signIn(name)
}

func (c *conn) signIn(name string) {
	c.signedIn, c.name = true, name
	// The session logs the sign-in ("User signed in").
	c.s.SetUser(name)
	c.reply(230, "Signed in as "+name+".")
}

func (c *conn) cmdQuit(string) {
	c.reply(221, "Goodbye.")
	c.quit = true
}

// mlstFacts are the facts MLST and MLSD can give (RFC 3659 7.5).
var mlstFacts = []string{"type", "size", "modify", "perm"}

func (c *conn) mlstLine() string {
	var b strings.Builder
	for _, f := range mlstFacts {
		b.WriteString(f)
		if c.facts[f] {
			b.WriteByte('*')
		}
		b.WriteByte(';')
	}
	return b.String()
}

func (c *conn) cmdFeat(string) {
	c.listing(211, "Features:", []string{
		"EPSV",
		"MDTM",
		"MLST " + c.mlstLine(),
		"PASV",
		"REST STREAM",
		"SIZE",
		"TVFS",
		"UTF8",
	}, "End")
}

func (c *conn) cmdOpts(arg string) {
	name, val, _ := strings.Cut(arg, " ")
	switch strings.ToUpper(name) {
	case "UTF8":
		if v := strings.ToUpper(strings.TrimSpace(val)); v != "" && v != "ON" {
			c.reply(504, "UTF-8 is always on.")
			return
		}
		c.reply(200, "UTF-8 is always on.")
	case "MLST":
		for f := range c.facts {
			c.facts[f] = false
		}
		var on []string
		for _, f := range strings.Split(strings.TrimSpace(val), ";") {
			f = strings.ToLower(f)
			if _, ok := c.facts[f]; ok {
				c.facts[f] = true
			}
		}
		for _, f := range mlstFacts {
			if c.facts[f] {
				on = append(on, f+";")
			}
		}
		c.reply(200, strings.TrimSpace("MLST OPTS "+strings.Join(on, "")))
	default:
		c.reply(501, "Option not understood.")
	}
}

func (c *conn) cmdHelp(arg string) {
	if arg == "" {
		c.multi(214, textLines(helpText))
		return
	}
	verb := strings.ToUpper(strings.TrimSpace(arg))
	if _, ok := commands[verb]; !ok {
		c.reply(502, "Unknown command "+verb+".")
		return
	}
	if msg, ok := notImplemented[verb]; ok {
		c.reply(214, msg)
		return
	}
	c.reply(214, verb+" is implemented.")
}

func (c *conn) cmdStat(arg string) {
	if arg == "" {
		mode := "ASCII"
		if !c.ascii {
			mode = "BINARY"
		}
		data := "No data connection."
		if c.pasv != nil {
			data = "A passive data port is open."
		}
		c.listing(211, "pipelette FTP server status:", []string{
			"Connected from " + c.c.RemoteAddr().String(),
			"Signed in as " + c.name,
			"TYPE: " + mode + "; STRUcture: File; transfer MODE: Stream",
			data,
		}, "End of status.")
		return
	}
	_, target := splitListArgs(arg)
	p := c.path(target)
	st, err := c.fs.Stat(p)
	if err != nil {
		_, msg := fsReply(err)
		c.reply(450, msg)
		return
	}
	lines, err := c.listLines(listLong, p, target, true)
	if err != nil {
		_, msg := fsReply(err)
		c.reply(450, msg)
		return
	}
	code := 213
	if st.IsDir() {
		code = 212
	}
	c.listing(code, "Status of "+p+":", lines, "End of status.")
}

func (c *conn) cmdType(arg string) {
	f := strings.Fields(strings.ToUpper(arg))
	switch {
	case len(f) == 0:
		c.reply(501, "Unknown type.")
	case f[0] == "A" && (len(f) == 1 || len(f) == 2 && f[1] == "N"):
		c.ascii = true
		c.reply(200, "Type set to A.")
	case f[0] == "I" && len(f) == 1, f[0] == "L" && len(f) == 2 && f[1] == "8":
		c.ascii = false
		c.reply(200, "Type set to I.")
	case f[0] == "A" || f[0] == "E" || f[0] == "L":
		c.reply(504, "Only TYPE A N, I and L 8 are available.")
	default:
		c.reply(501, "Unknown type.")
	}
}

func (c *conn) cmdMode(arg string) {
	switch strings.ToUpper(arg) {
	case "S":
		c.reply(200, "Mode set to S.")
	case "B", "C":
		c.reply(504, "Only stream mode (S) is available.")
	default:
		c.reply(501, "Unknown mode.")
	}
}

func (c *conn) cmdStru(arg string) {
	switch strings.ToUpper(arg) {
	case "F":
		c.reply(200, "Structure set to F.")
	case "R", "P":
		c.reply(504, "Only file structure (F) is available.")
	default:
		c.reply(501, "Unknown structure.")
	}
}

// path resolves a client path against the working directory.
func (c *conn) path(p string) string { return vfs.Join(c.cwd, p) }

// quote is a path in a 257 reply: in double quotes, its own double
// quotes doubled (RFC 959 Appendix II).
func quote(p string) string { return `"` + strings.ReplaceAll(p, `"`, `""`) + `"` }

func (c *conn) cmdPwd(string) {
	c.reply(257, quote(c.cwd)+" is the current directory.")
}

// cd changes the working directory.
func (c *conn) cd(p string) error {
	st, err := c.fs.Stat(p)
	switch {
	case err != nil:
		return err
	case !st.IsDir():
		return &fs.PathError{Op: "cd", Path: p, Err: errNotDir}
	case st.Mode().Perm()&0o100 == 0:
		return &fs.PathError{Op: "cd", Path: p, Err: fs.ErrPermission}
	}
	c.cwd = p
	return nil
}

var (
	errNotDir  = errors.New("not a directory")
	errNotFile = errors.New("not a regular file")
)

func (c *conn) cmdCwd(arg string) {
	if err := c.cd(c.path(arg)); err != nil {
		c.replyErr(err)
		return
	}
	c.reply(250, "Directory changed to "+c.cwd+".")
}

// cmdCdup replies 200, the code RFC 959 (5.4) gives CDUP.
func (c *conn) cmdCdup(string) {
	if err := c.cd(path.Dir(c.cwd)); err != nil {
		c.replyErr(err)
		return
	}
	c.reply(200, "Directory changed to "+c.cwd+".")
}

func (c *conn) cmdMkd(arg string) {
	p := c.path(arg)
	if err := c.fs.Mkdir(p, 0o755); err != nil {
		c.replyErr(err)
		return
	}
	c.log.Info("Made a directory over FTP", "path", p)
	c.reply(257, quote(p)+" created.")
}

func (c *conn) cmdRmd(arg string) {
	p := c.path(arg)
	st, err := c.fs.Stat(p)
	if err == nil && !st.IsDir() {
		err = &fs.PathError{Op: "rmdir", Path: p, Err: errNotDir}
	}
	if err == nil {
		err = c.fs.Remove(p)
	}
	if err != nil {
		c.replyErr(err)
		return
	}
	c.log.Info("Removed a directory over FTP", "path", p)
	c.reply(250, "Directory removed.")
}

func (c *conn) cmdDele(arg string) {
	p := c.path(arg)
	st, err := c.fs.Stat(p)
	if err == nil && st.IsDir() {
		err = &fs.PathError{Op: "delete", Path: p, Err: errNotFile}
	}
	if err == nil {
		err = c.fs.Remove(p)
	}
	if err != nil {
		c.replyErr(err)
		return
	}
	c.log.Info("Deleted a file over FTP", "path", p)
	c.reply(250, "File deleted.")
}

func (c *conn) cmdRnfr(arg string) {
	p := c.path(arg)
	if _, err := c.fs.Stat(p); err != nil {
		c.replyErr(err)
		return
	}
	c.rnfr = p
	c.reply(350, "Ready for the destination name.")
}

func (c *conn) cmdRnto(arg string) {
	from := c.rnfr
	if from == "" {
		c.reply(503, "Send RNFR first.")
		return
	}
	to := c.path(arg)
	if err := c.fs.Rename(from, to); err != nil {
		code, msg := fsReply(err)
		if code == 550 {
			code = 553
		}
		c.reply(code, msg)
		return
	}
	c.log.Info("Renamed a file over FTP", "from", from, "to", to)
	c.reply(250, "Renamed.")
}

// regular stats a regular file.
func (c *conn) regular(p string) (vfs.Info, error) {
	st, err := c.fs.Stat(p)
	if err == nil && st.IsDir() {
		err = &fs.PathError{Op: "stat", Path: p, Err: errNotFile}
	}
	return st, err
}

// cmdSize gives the size the file would have on the wire in the current
// TYPE (RFC 3659 4).
func (c *conn) cmdSize(arg string) {
	p := c.path(arg)
	st, err := c.regular(p)
	if err != nil {
		c.replyErr(err)
		return
	}
	n := st.Size()
	if c.ascii {
		if n, err = asciiSize(c.fs, p, st.Size()); err != nil {
			c.replyErr(err)
			return
		}
	}
	c.reply(213, strconv.FormatInt(n, 10))
}

// cmdMdtm gives the modification time in UTC (RFC 3659 3).
func (c *conn) cmdMdtm(arg string) {
	st, err := c.regular(c.path(arg))
	if err != nil {
		c.replyErr(err)
		return
	}
	c.reply(213, st.ModTime().UTC().Format(mdtmLayout))
}

const mdtmLayout = "20060102150405"

// cmdRest sets the restart marker (RFC 3659 5): a byte count in the data
// stream.
func (c *conn) cmdRest(arg string) {
	n, err := strconv.ParseInt(strings.TrimSpace(arg), 10, 64)
	if err != nil || n < 0 {
		c.reply(501, "REST needs a byte count.")
		return
	}
	c.rest = n
	c.reply(350, fmt.Sprintf("Restarting at %d. Send RETR, STOR or APPE.", n))
}

// replyErr answers a file system error.
func (c *conn) replyErr(err error) { c.reply(fsReply(err)) }

// fsReply maps a vfs error to a reply.
func fsReply(err error) (int, string) {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return 550, "No such file or directory."
	case errors.Is(err, fs.ErrPermission):
		return 550, "Permission denied."
	case errors.Is(err, vfs.ErrQuota):
		return 552, "Quota exceeded."
	case errors.Is(err, fs.ErrExist):
		return 550, "File exists."
	case errors.Is(err, fs.ErrInvalid):
		return 553, "File name not allowed."
	}
	msg := err.Error()
	var pe *fs.PathError
	if errors.As(err, &pe) {
		msg = pe.Err.Error()
	}
	if msg != "" {
		msg = strings.ToUpper(msg[:1]) + msg[1:]
	}
	return 550, msg + "."
}

// ipOf is the IP of a TCP address, nil for anything else.
func ipOf(a net.Addr) net.IP {
	if s, ok := a.(*auth.SignedInAddr); ok {
		a = s.Addr
	}
	if t, ok := a.(*net.TCPAddr); ok {
		return t.IP
	}
	return nil
}
