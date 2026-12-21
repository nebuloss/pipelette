package termclient_test

import (
	"bytes"
	"context"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/nebuloss/pipelette/internal/admin/termclient"
	"github.com/nebuloss/pipelette/internal/auth"
	"github.com/nebuloss/pipelette/internal/model"
	_ "github.com/nebuloss/pipelette/internal/plugins"
	"github.com/nebuloss/pipelette/internal/plugintest"
)

// browser is the admin terminal's browser side, as xterm.js is: what it
// is shown, what it types (xterm.js sends CR for Enter, DEL for
// Backspace, ESC O R for F3).
type browser struct {
	t      *testing.T
	in     chan []byte
	resize chan termclient.Size
	done   chan error

	mu   sync.Mutex
	out  []byte
	seen int
}

// open connects a web terminal to the server's listener name as the
// admin UI does: server.Connect with the connection's hints (no user:
// the protocol asks; the browser's TERM), then termclient.Run.
func open(t *testing.T, connect func(net.Addr) (net.Conn, error), proto string) *browser {
	t.Helper()
	remote := &auth.SignedInAddr{Addr: &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 50000}, Term: termclient.TermType, Terminal: "matrix"}
	conn, err := connect(remote)
	if err != nil {
		t.Fatal(err)
	}
	b := &browser{t: t, in: make(chan []byte, 64), resize: make(chan termclient.Size, 4), done: make(chan error, 1)}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() {
		b.done <- termclient.Run(ctx, proto, conn, termclient.Term{
			Input: b.in, Resize: b.resize, Output: b.output, Size: termclient.Size{Cols: 80, Rows: 24}, TermType: termclient.TermType,
		})
	}()
	return b
}

func (b *browser) output(p []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.out = append(b.out, p...)
	return nil
}

func (b *browser) send(s string) { b.in <- []byte(s) }

// expect waits until s shows after what the previous expect consumed.
func (b *browser) expect(s string) {
	b.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		b.mu.Lock()
		rest := b.out[b.seen:]
		if i := bytes.Index(rest, []byte(s)); i >= 0 {
			b.seen += i + len(s)
			b.mu.Unlock()
			return
		}
		b.mu.Unlock()
		select {
		case err := <-b.done:
			b.done <- err
			b.mu.Lock()
			defer b.mu.Unlock()
			// Whatever came before the end counts too.
			if i := bytes.Index(b.out[b.seen:], []byte(s)); i >= 0 {
				b.seen += i + len(s)
				return
			}
			b.t.Fatalf("ended (%v) before %q; screen %q", err, s, b.out[b.seen:])
		default:
		}
		if time.Now().After(deadline) {
			b.mu.Lock()
			defer b.mu.Unlock()
			b.t.Fatalf("expected %q; screen %q", s, b.out[b.seen:])
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// ended waits for the session's end, which must be clean.
func (b *browser) ended() {
	b.t.Helper()
	select {
	case err := <-b.done:
		b.done <- err
		if err != nil {
			b.t.Errorf("session ended with %v", err)
		}
	case <-time.After(10 * time.Second):
		b.mu.Lock()
		defer b.mu.Unlock()
		b.t.Fatalf("the session did not end; screen %q", b.out[b.seen:])
	}
}

// leave is the browser going away.
func (b *browser) leave() {
	close(b.in)
	b.ended()
}

// sane checks that everything shown is what a terminal can show: valid
// UTF-8, no telnet command (0xFF is never UTF-8), no NUL, no NS/VT
// header or other binary: no C0 control but those of a text terminal.
func (b *browser) sane() {
	b.t.Helper()
	b.mu.Lock()
	out := append([]byte(nil), b.out...)
	b.mu.Unlock()
	if !utf8.Valid(out) {
		b.t.Errorf("output is not UTF-8: %q", out)
	}
	for i, c := range out {
		switch c {
		case '\a', '\b', '\t', '\n', '\f', '\r', 0x0e, 0x0f, 0x1b:
			continue
		}
		if c < 0x20 {
			b.t.Errorf("control %#02x at %d: %q", c, i, out[max(0, i-20):min(len(out), i+20)])
			return
		}
	}
}

// Protocols the web terminal drives, and the emulations: every pair
// opens, signs in, does one thing and ends cleanly. The generated matrix
// (internal/matrix) opens every protocol, terminal kind and application
// of the registries signed in already and checks what all have in
// common; these scripts go further for the applications they name: the
// protocol's sign-in, keys, the application's own end.
var (
	matrixProtos   = []string{"hpvt", "raw", "ssh", "telnet"} // termclient.Protocols, sorted
	matrixBackends = []string{"shell", "menu", "echo", "mpe", "forms"}
)

func TestMatrix(t *testing.T) {
	if !slicesEqual(matrixProtos, termclient.Protocols()) {
		t.Fatalf("the matrix covers %v, the terminal drives %v", matrixProtos, termclient.Protocols())
	}
	for _, proto := range matrixProtos {
		for _, backend := range matrixBackends {
			t.Run(proto+"/"+backend, func(t *testing.T) {
				t.Parallel()
				b := start(t, proto, backend)
				scripts[backend](t, b, proto)
				b.sane()
			})
		}
	}
}

func slicesEqual(a, b []string) bool { return strings.Join(a, ",") == strings.Join(b, ",") }

// start opens a server of proto landing in backend, and a web terminal
// on it.
func start(t *testing.T, proto, backend string) *browser {
	t.Helper()
	l := model.Listener{Name: proto, Proto: proto, Addr: "127.0.0.1:0", Backend: backend}
	switch proto {
	case "telnet":
		l.Options = []byte(`{"negotiation_timeout_ms":100}`)
	case "hpvt":
		// As NS/VT servers are set up: the browser's TERM still wins,
		// NS/VT negotiating none.
		l.Term = "hp2392"
	}
	return startListener(t, l)
}

func startListener(t *testing.T, l model.Listener) *browser {
	t.Helper()
	proto := l.Proto
	srv := plugintest.NewServer(t, t.TempDir())
	plugintest.SetUsers(t, srv, l.Name, proto, plugintest.Users(t))
	if _, err := srv.Open(l); err != nil {
		t.Fatal(err)
	}
	return open(t, func(remote net.Addr) (net.Conn, error) { return srv.Connect(l.Name, remote) }, proto)
}

// signIn answers the protocol's login (SSH's in the terminal, NS/VT's
// MPE logon, the others' getty prompt).
func signIn(b *browser, proto string) {
	b.t.Helper()
	if proto == "hpvt" {
		// The host's logon, whatever the emulation: the line edited by
		// the terminal, the password read with its echo off.
		b.expect("MPE XL:")
		b.send("HELLO TEST.PIPELINE\r")
		b.expect("ENTER USER (TEST) PASSWORD:")
		b.send(plugintest.Password + "\r")
		return
	}
	if proto == "ssh" {
		b.expect("login as: ")
		b.send("test\r")
		b.expect("assword: ")
		b.send(plugintest.Password + "\r")
		return
	}
	b.expect("login: ")
	b.send("test\r")
	b.expect("Password: ")
	b.send(plugintest.Password + "\r")
}

// user is the test account's name on proto: upper case on NS/VT.
func user(proto string) string { return plugintest.AccountName(proto, plugintest.User) }

// ending is what the terminal shows when the host ends the session.
func ending(b *browser, proto string) {
	b.t.Helper()
	switch proto {
	case "ssh":
		b.expect("exit status 0")
	case "hpvt":
		b.expect("NS/VT session ended: normal exit (VT 48)")
	}
	b.ended()
}

var scripts = map[string]func(t *testing.T, b *browser, proto string){
	"shell": func(t *testing.T, b *browser, proto string) {
		signIn(b, proto)
		b.expect(user(proto) + "@pipelette:/$ ")
		// Backspace is DEL from xterm.js.
		b.send("echo hellx\x7fo\r")
		b.expect("\r\nhello\r\n")
		b.expect("$ ")
		// The browser's TERM, whatever the protocol.
		b.send("info\r")
		b.expect("TERM               xterm-256color")
		b.expect("$ ")
		if proto == "hpvt" {
			// Ctrl-Y is the NS/VT break: the shell's interrupt.
			b.send("sleep 30\r")
			b.expect("sleep 30\r\n")
			time.Sleep(100 * time.Millisecond)
			b.send("\x19")
			b.expect("$ ")
		}
		b.send("exit\r")
		ending(b, proto)
	},
	"menu": func(t *testing.T, b *browser, proto string) {
		signIn(b, proto)
		b.expect("pipelette test menu")
		b.expect("Terminal xterm-256color (profile xterm-256color, exact match)")
		b.expect("Arrows + Enter")
		b.send("1")
		b.expect("Session information")
		b.expect("Press any key to return to the menu.")
		b.send(" ")
		b.expect("Arrows + Enter")
		b.send("q")
		ending(b, proto)
	},
	"echo": func(t *testing.T, b *browser, proto string) {
		signIn(b, proto)
		// The echo backend reads raw: synchronise on one key first.
		b.send("x")
		b.expect("x")
		b.send("hello")
		b.expect("hello")
		b.leave()
	},
	"mpe": func(t *testing.T, b *browser, proto string) {
		// On NS/VT, HELLO; elsewhere the protocol's own sign-in, the
		// identity made from the account's name.
		signIn(b, proto)
		b.expect("HP3000 Release:")
		b.expect("\n:")
		// The line edited (on NS/VT by the terminal), DEL erasing.
		b.send("SHOWMX\x7fE\r")
		b.expect("USER: #S")
		b.expect("TEST.PIPELINE")
		b.expect("\n:")
		b.send("BYE\r")
		b.expect("CPU=")
		ending(b, proto)
	},
	"forms": func(t *testing.T, b *browser, proto string) {
		if proto != "ssh" && proto != "hpvt" {
			// The sign-on panel is the logon: in character mode on an
			// xterm, the fields edited on the server. (NS/VT logs on
			// with HELLO: the forms start signed on.)
			b.expect("SIGN-ON")
			b.expect("User ID")
			b.send("test\t" + plugintest.Password + "\r")
		} else {
			signIn(b, proto)
		}
		b.expect("FORMS MENU")
		b.send("\x1bOR") // F3: sign off
		ending(b, proto)
	},
}

// An NS/VT server that forces an HP terminal type: the forms try block
// mode, which the web terminal refuses as freevt3k does for a terminal
// that is not an HP block-mode terminal; they go on in character mode
// (with the HP profile the server forces).
func TestHPVTBlockModeRefused(t *testing.T) {
	b := startListener(t, model.Listener{Name: "hpvt", Proto: "hpvt", Addr: "127.0.0.1:0", Backend: "forms", Term: "hp2392", TermForce: true})
	signIn(b, "hpvt")
	b.expect("\x1b*s^") // the terminal ID request, unanswered: its read times out
	b.expect("HP2392 FORMS MENU")
	b.expect("\x1bX\x1b&k0B") // block refused: format and block mode off
	b.expect("HP2392 FORMS MENU")
	b.send("x\r")
	b.expect("NS/VT session ended: normal exit (VT 48)")
	b.ended()
}

// The MPE interpreter's record reads over NS/VT, edited by the web
// terminal as freevt3k's driver edits them.
func TestHPVTRecordReads(t *testing.T) {
	b := start(t, "hpvt", "mpe")
	signIn(b, "hpvt")
	b.expect("\n:")
	// Line delete: ^X, echoed as the AM negotiation says.
	b.send("SHOWJOX\x18SHOWME\r")
	b.expect("SHOWJOX!!!\r\nSHOWME\r\n")
	b.expect("USER: #S")
	b.expect("\n:")
	// The alternate terminator, in the data.
	b.send("RUN TESTREAD;PARM=4\r")
	b.expect("END WITH ;>")
	b.send("ab;")
	b.expect("ab;")
	b.expect("READ 3 BYTES, ENDED BY THE TERMINATOR")
	b.expect(`TEXT: "ab;"`)
	b.expect("\n:")
	// The count.
	b.send("RUN TESTREAD;PARM=5\r")
	b.expect("5 BYTES>")
	b.send("abcde")
	b.expect("READ 5 BYTES, ENDED BY THE COUNT")
	b.expect("\n:")
	// Echo off, Backspace edited by the terminal.
	b.send("RUN TESTREAD;PARM=2\r")
	b.expect("PASSWORD>")
	b.send("hid\x7fde\r")
	b.expect("READ 4 BYTES, ENDED BY RETURN")
	b.expect(`TEXT: "hide"`)
	b.expect("\n:")
	// Binary: CR, BS and ^Y are data, not the line's end nor a break.
	b.send("RUN TESTREAD;PARM=3\r")
	b.expect("8 BYTES>")
	b.send("\r\b\x19abcde")
	b.expect("HEX:  0D 08 19 61 62 63 64 65")
	b.expect("\n:")
	// Ctrl-Y in a read: the break, then RESUME reads again.
	b.send("RUN TESTREAD;PARM=6\r")
	b.expect("UNEDITED>")
	time.Sleep(50 * time.Millisecond)
	b.send("\x19")
	b.expect("\n:")
	b.send("RESUME\r")
	b.expect("READ PENDING")
	b.send("q\r")
	b.expect("READ 1 BYTES, ENDED BY RETURN")
	b.expect("END OF TESTREAD")
	b.expect("\n:")
	b.send("BYE\r")
	b.expect("NS/VT session ended: normal exit (VT 48)")
	b.ended()
	b.mu.Lock()
	defer b.mu.Unlock()
	if bytes.Contains(b.out, []byte("PASSWORD>hid")) || bytes.Contains(b.out, []byte(plugintest.Password)) {
		t.Errorf("an echo-off read was echoed: %q", b.out)
	}
}

// The protocols the terminal does not drive carry no terminal session.
func TestSupports(t *testing.T) {
	for _, p := range []string{"socks", "httpconnect", "ftp", "echo", "chargen", ""} {
		if termclient.Supports(p) {
			t.Errorf("%q supported", p)
		}
	}
	for _, p := range matrixProtos {
		if !termclient.Supports(p) {
			t.Errorf("%q not supported", p)
		}
	}
}
