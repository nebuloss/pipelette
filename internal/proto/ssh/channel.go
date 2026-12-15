package ssh

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"

	xssh "golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"

	"github.com/nebuloss/pipelette/internal/backend/shell"
	"github.com/nebuloss/pipelette/internal/ldisc"
	"github.com/nebuloss/pipelette/internal/proto/ssh/scp"
	"github.com/nebuloss/pipelette/internal/proto/ssh/sftp"
	"github.com/nebuloss/pipelette/internal/session"
)

// Request payloads of RFC 4254 section 6, decoded with ssh.Unmarshal.
type ptyReq struct {
	Term          string
	Cols, Rows    uint32
	Width, Height uint32
	Modes         string
}

type windowChange struct {
	Cols, Rows    uint32
	Width, Height uint32
}

type envReq struct{ Name, Value string }
type execReq struct{ Command string }
type subsystemReq struct{ Name string }
type signalReq struct{ Signal string }
type breakReq struct{ Length uint32 }
type exitStatus struct{ Status uint32 }

// chanState is what a session channel collected before it started.
type chanState struct {
	mu      sync.Mutex
	pty     *ptyReq
	modes   *ptyModes
	env     [][2]string
	size    session.Size
	sess    *session.Session
	started bool
}

// noPtyModes is a session without a terminal: lines are assembled (the
// emulated shell reads lines) but nothing is echoed or converted, as on
// a pipe.
func noPtyModes() ldisc.Modes {
	m := ldisc.MakeRaw(ldisc.Sane())
	m.Set(ldisc.ICANON|ldisc.ICRNL, true)
	return m
}

func (c *conn) session(nch xssh.NewChannel) {
	ch, reqs, err := nch.Accept()
	if err != nil {
		return
	}
	defer ch.Close()
	st := &chanState{}
	defer func() { c.dropSession(st.current()) }()
	done := make(chan struct{})
	var once sync.Once
	finish := func(status uint32) {
		once.Do(func() {
			ch.SendRequest("exit-status", false, xssh.Marshal(exitStatus{status}))
			ch.CloseWrite()
			close(done)
		})
	}
	for {
		var r *xssh.Request
		select {
		case r = <-reqs:
		case <-done:
			// The library hands requests over on a small buffered
			// channel and blocks the connection's reader when it is
			// full: requests the client sends until its close are
			// refused, not left unread.
			go xssh.DiscardRequests(reqs)
			return
		}
		if r == nil {
			if s := st.current(); s != nil {
				s.Close("channel closed")
			}
			return
		}
		ok := c.request(ch, st, r, finish)
		if r.WantReply {
			r.Reply(ok, nil)
		}
	}
}

// dropSession forgets a channel's session once the channel ended, so a
// long connection opening channel after channel does not keep them all.
func (c *conn) dropSession(s *session.Session) {
	if s == nil {
		return
	}
	c.mu.Lock()
	c.sessions = slices.DeleteFunc(c.sessions, func(x *session.Session) bool { return x == s })
	c.mu.Unlock()
}

func (st *chanState) current() *session.Session {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.sess
}

// maxEnvVars bounds the "env" requests one channel takes (telnet's
// NEW-ENVIRON has the same bound).
const maxEnvVars = 64

// request handles one channel request and reports success.
func (c *conn) request(ch xssh.Channel, st *chanState, r *xssh.Request, finish func(uint32)) bool {
	log := c.log.With("request", r.Type)
	switch r.Type {
	case "pty-req":
		var p ptyReq
		if xssh.Unmarshal(r.Payload, &p) != nil {
			return false
		}
		m, err := applyModes(ldisc.Sane(), []byte(p.Modes))
		if err != nil {
			log.Info("Received malformed SSH terminal modes", "err", err)
		}
		st.mu.Lock()
		st.pty, st.modes = &p, &m
		st.size = session.Size{Cols: int(p.Cols), Rows: int(p.Rows), XPixels: int(p.Width), YPixels: int(p.Height)}
		st.mu.Unlock()
		log.Info("The client asked for a terminal", "term", p.Term, "cols", p.Cols, "rows", p.Rows, "modes", strings.Join(m.summary, " "))
		return true
	case "env":
		var e envReq
		if xssh.Unmarshal(r.Payload, &e) != nil {
			return false
		}
		st.mu.Lock()
		if len(st.env) >= maxEnvVars {
			st.mu.Unlock()
			log.Warn("Refused an SSH environment variable past the limit", "name", e.Name)
			return false
		}
		st.env = append(st.env, [2]string{e.Name, e.Value})
		s := st.sess
		st.mu.Unlock()
		if s != nil {
			s.SetEnv(e.Name, e.Value)
		}
		return true
	case "window-change":
		var w windowChange
		if xssh.Unmarshal(r.Payload, &w) != nil {
			return false
		}
		z := session.Size{Cols: int(w.Cols), Rows: int(w.Rows), XPixels: int(w.Width), YPixels: int(w.Height)}
		st.mu.Lock()
		st.size = z
		s := st.sess
		st.mu.Unlock()
		if s != nil {
			s.SetSize(z)
		}
		return true
	case "signal":
		var sg signalReq
		if xssh.Unmarshal(r.Payload, &sg) != nil {
			return false
		}
		if s := st.current(); s != nil {
			s.Signal(sg.Signal)
		}
		return true
	case "break":
		var b breakReq
		_ = xssh.Unmarshal(r.Payload, &b)
		if s := st.current(); s != nil {
			s.Break()
		}
		log.Info("Received an SSH break", "length-ms", b.Length)
		return true
	case "xon-xoff":
		log.Info("The client set SSH flow control (XON/XOFF)")
		return true
	case "x11-req":
		c.setFact("ssh.x11-req", "requested (refused: no X server here)")
		log.Info("Refused SSH X11 forwarding")
		return false
	case "auth-agent-req@openssh.com":
		if !on(c.h.o.Agent) {
			return false
		}
		go c.probeAgent()
		return true
	case "shell", "exec", "subsystem":
		st.mu.Lock()
		if st.started {
			st.mu.Unlock()
			return false
		}
		st.started = true
		st.mu.Unlock()
		return c.start(ch, st, r, finish)
	}
	log.Info("Refused an SSH request")
	return false
}

// newSession builds the pipelette session for a channel.
func (c *conn) newSession(ch xssh.Channel, st *chanState) *session.Session {
	st.mu.Lock()
	defer st.mu.Unlock()
	p := session.Params{
		Protocol: "ssh",
		Local:    c.sc.LocalAddr(),
		Remote:   c.sc.RemoteAddr(),
		Output:   ch,
		Files:    c.files,
		Size:     st.size,
	}
	m := noPtyModes()
	if st.pty != nil {
		p.Term = st.pty.Term
		m = st.modes.modes
	}
	p.Modes = &m
	s := c.h.env.NewSession(p)
	if st.pty == nil {
		// Without a pty, ldisc would otherwise use the listener default.
		s.SetFact("ssh.pty", "none")
	} else {
		s.SetFact("ssh.pty", fmt.Sprintf("%s %dx%d", st.pty.Term, st.pty.Cols, st.pty.Rows))
		s.SetFact("ssh.modes", strings.Join(st.modes.summary, " "))
		if st.modes.ispeed != 0 || st.modes.ospeed != 0 {
			s.SetSpeed(session.Speed{Tx: st.modes.ospeed, Rx: st.modes.ispeed})
		}
	}
	c.mu.Lock()
	for k, v := range c.facts {
		s.SetFact(k, v)
	}
	c.sessions = append(c.sessions, s)
	c.mu.Unlock()
	for _, e := range st.env {
		s.SetEnv(e[0], e[1])
	}
	s.SetUser(c.user.Name)
	st.sess = s
	return s
}

// pump feeds what the client sends into the session.
func pump(ch xssh.Channel, s *session.Session) {
	buf := make([]byte, 32<<10)
	for {
		n, err := ch.Read(buf)
		if n > 0 {
			s.Input(buf[:n])
		}
		if err != nil {
			// EOF ends the input only: the command may still be writing.
			s.CloseInput()
			return
		}
	}
}

func (c *conn) start(ch xssh.Channel, st *chanState, r *xssh.Request, finish func(uint32)) bool {
	ctx := c.ctx
	switch r.Type {
	case "shell":
		s := c.newSession(ch, st)
		go pump(ch, s)
		go func() {
			err := c.h.env.RunBackend(ctx, s, c.user)
			if err != nil && !errors.Is(err, io.EOF) {
				s.Log().Info("The program ended the session", "err", err)
			}
			if s.InputClosed() {
				s.Close("client closed")
			} else {
				s.Close("backend ended")
			}
			finish(0)
		}()
		return true
	case "exec":
		var e execReq
		if xssh.Unmarshal(r.Payload, &e) != nil {
			return false
		}
		args, err := shell.Split(e.Command)
		if err != nil {
			return false
		}
		c.log.Info("The client ran a command over SSH", "command", e.Command)
		if len(args) > 0 && args[0] == "scp" {
			if !on(c.h.o.SCP) {
				return false
			}
			go func() {
				status := scp.Run(ctx, args, ch, c.files, "/", c.log.With("subsystem", "scp"))
				finish(uint32(status))
			}()
			return true
		}
		s := c.newSession(ch, st)
		go pump(ch, s)
		go func() {
			sh := shell.New(s, c.h.o.Hostname)
			status := sh.Exec(ctx, e.Command)
			s.Close("exec done")
			finish(uint32(status))
		}()
		return true
	case "subsystem":
		var sub subsystemReq
		if xssh.Unmarshal(r.Payload, &sub) != nil {
			return false
		}
		if sub.Name != "sftp" || !on(c.h.o.SFTP) {
			c.log.Info("Refused an SSH subsystem", "name", sub.Name)
			return false
		}
		go func() {
			err := sftp.Serve(ctx, ch, c.files, c.log.With("subsystem", "sftp"))
			if err != nil && !errors.Is(err, io.EOF) {
				c.log.Info("SFTP session ended", "err", err)
			}
			finish(0)
		}()
		return true
	}
	return false
}

// probeAgent asks a forwarded agent for its public keys only, to show
// agent forwarding works. It never asks for a signature.
func (c *conn) probeAgent() {
	ch, reqs, err := c.sc.OpenChannel("auth-agent@openssh.com", nil)
	if err != nil {
		c.setFact("ssh.agent", "requested, but the client refused the agent channel")
		return
	}
	go xssh.DiscardRequests(reqs)
	defer ch.Close()
	keys, err := agent.NewClient(ch).List()
	if err != nil {
		c.setFact("ssh.agent", "error: "+err.Error())
		return
	}
	desc := make([]string, len(keys))
	for i, k := range keys {
		desc[i] = fmt.Sprintf("%s %s", k.Format, k.Comment)
	}
	c.setFact("ssh.agent", fmt.Sprintf("%d keys: %s", len(keys), strings.Join(desc, "; ")))
	c.log.Info("The client asked for SSH agent forwarding", "keys", len(keys))
}
