package termclient

import (
	"context"
	"errors"
	"fmt"
	"net"

	xssh "golang.org/x/crypto/ssh"
)

func init() { RegisterProtocol("ssh", sshProtocol{}) }

// sshProtocol is SSH: a shell channel on a pty, a stream only.
type sshProtocol struct{}

func (sshProtocol) Stream(ctx context.Context, conn net.Conn, t Term) error {
	return runSSH(ctx, conn, t)
}

// runSSH logs in as PuTTY does, asking the name and the password in the
// terminal, then opens a shell on a pty sized like the terminal.
func runSSH(ctx context.Context, conn net.Conn, t Term) error {
	lr := &lineReader{t: t, ctx: ctx}
	prompt := func(s string) { t.Output([]byte(s)) }

	user := t.User
	if user == "" {
		prompt("login as: ")
		var err error
		if user, err = lr.readLine(true); err != nil {
			return quiet(err)
		}
	}
	cfg := &xssh.ClientConfig{
		User: user,
		Auth: []xssh.AuthMethod{
			// Tried after "none", which an open account passes.
			xssh.RetryableAuthMethod(xssh.KeyboardInteractive(func(name, instruction string, questions []string, echos []bool) ([]string, error) {
				if name != "" {
					prompt(name + "\r\n")
				}
				if instruction != "" {
					prompt(instruction + "\r\n")
				}
				answers := make([]string, len(questions))
				for i, q := range questions {
					prompt(q)
					a, err := lr.readLine(echos[i])
					if err != nil {
						return nil, err
					}
					answers[i] = a
				}
				return answers, nil
			}), 3),
			xssh.RetryableAuthMethod(xssh.PasswordCallback(func() (string, error) {
				prompt(user + "@pipelette's password: ")
				return lr.readLine(false)
			}), 3),
		},
		// The connection is pipelette's own, in-process: there is no
		// host to authenticate. The UI shows the key's fingerprint.
		HostKeyCallback: func(_ string, _ net.Addr, key xssh.PublicKey) error {
			prompt(fmt.Sprintf("\x1b[2mhost key %s %s\x1b[0m\r\n", key.Type(), xssh.FingerprintSHA256(key)))
			return nil
		},
		BannerCallback: func(msg string) error {
			prompt(crlf(msg))
			return nil
		},
	}
	sc, chans, reqs, err := xssh.NewClientConn(conn, "pipelette", cfg)
	if err != nil {
		prompt("\r\n" + err.Error() + "\r\n")
		return nil
	}
	client := xssh.NewClient(sc, chans, reqs)
	defer client.Close()
	s, err := client.NewSession()
	if err != nil {
		return err
	}
	defer s.Close()
	modes := xssh.TerminalModes{xssh.ECHO: 1, xssh.TTY_OP_ISPEED: 38400, xssh.TTY_OP_OSPEED: 38400}
	if err := s.RequestPty(t.termType(), t.Size.Rows, t.Size.Cols, modes); err != nil {
		return err
	}
	stdin, err := s.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := s.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := s.StderrPipe()
	if err != nil {
		return err
	}
	if err := s.Shell(); err != nil {
		return err
	}
	go copyOut(stderr, t.Output)
	waited := make(chan error, 1)
	go func() {
		copyOut(stdout, t.Output) // until the channel closes
		waited <- s.Wait()
	}()
	typed := make(chan error, 1)
	go func() {
		typed <- pump(ctx, t, func(b []byte) error { _, err := stdin.Write(b); return err },
			func(sz Size) { s.WindowChange(sz.Rows, sz.Cols) })
	}()
	select {
	case err := <-typed: // the browser went
		return quiet(err)
	case err := <-waited:
		status := 0
		var ee *xssh.ExitError
		switch {
		case errors.As(err, &ee):
			status = ee.ExitStatus()
		case err != nil:
			return quiet(err)
		}
		prompt(fmt.Sprintf("\r\n\x1b[2mexit status %d\x1b[0m\r\n", status))
		return nil
	}
}

// crlf makes bare LFs CR LF for the terminal.
func crlf(s string) string {
	out := make([]byte, 0, len(s)+8)
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' && (i == 0 || s[i-1] != '\r') {
			out = append(out, '\r')
		}
		out = append(out, s[i])
	}
	return string(out)
}
