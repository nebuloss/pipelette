package telnet_test

import (
	"strings"
	"testing"

	"github.com/nebuloss/pipelette/internal/model"
	_ "github.com/nebuloss/pipelette/internal/plugins"
	"github.com/nebuloss/pipelette/internal/plugintest"
	"github.com/nebuloss/pipelette/internal/proto/telnet"
	_ "github.com/nebuloss/pipelette/internal/proto/telnet/opts"
)

// Byte-level helpers: every test speaks raw telnet.
const (
	IAC  = telnet.IAC
	WILL = telnet.WILL
	WONT = telnet.WONT
	DO   = telnet.DO
	DONT = telnet.DONT
)

func neg(verb, opt byte) string { return string([]byte{IAC, verb, opt}) }

func cmd(c byte) string { return string([]byte{IAC, c}) }

// sb builds IAC SB opt data IAC SE, doubling IAC in data.
func sb(opt byte, data ...byte) string {
	b := []byte{IAC, telnet.SB, opt}
	for _, x := range data {
		if x == IAC {
			b = append(b, IAC)
		}
		b = append(b, x)
	}
	return string(append(b, IAC, telnet.SE))
}

func is(opt byte, text string) string { return sb(opt, append([]byte{telnet.SubIS}, text...)...) }

const aytReply = "[pipelette: yes]"

// defaultOffer is what the server sends first with the default options.
var defaultOffer = neg(WILL, telnet.OptEcho) + neg(WILL, telnet.OptSGA) + neg(DO, telnet.OptSGA) +
	neg(DO, telnet.OptSendLoc) + neg(DO, telnet.OptTType) + neg(DO, telnet.OptNAWS) + neg(DO, telnet.OptTSpeed) +
	neg(DO, telnet.OptXDispLoc) + neg(DO, telnet.OptNewEnviron) + neg(DO, telnet.OptTN3270E)

// refuseRest accepts ECHO and SGA and refuses the other default offers,
// so the negotiation settles at once.
var acceptBasic = neg(DO, telnet.OptEcho) + neg(DO, telnet.OptSGA) + neg(WILL, telnet.OptSGA) +
	neg(WONT, telnet.OptSendLoc) + neg(WONT, telnet.OptTType) + neg(WONT, telnet.OptNAWS) + neg(WONT, telnet.OptTSpeed) +
	neg(WONT, telnet.OptXDispLoc) + neg(WONT, telnet.OptNewEnviron) + neg(WONT, telnet.OptTN3270E)

func start(t *testing.T, cfg any) string {
	t.Helper()
	var opts []byte
	if cfg != nil {
		opts = plugintest.Options(t, cfg)
	}
	return plugintest.Start(t, model.Listener{Proto: "telnet", Options: opts})["telnet"]
}

// dial connects with the default offers answered by acceptBasic, and
// waits for the login prompt.
func dial(t *testing.T, addr string) *plugintest.Conn {
	t.Helper()
	c := plugintest.Dial(t, addr)
	c.Expect(defaultOffer)
	c.Send(acceptBasic)
	c.Expect("login: ")
	return c
}

// login logs in as the test user with the server echoing.
func login(c *plugintest.Conn) {
	c.Send("test\r\n")
	c.Expect("Password: ")
	c.Send(plugintest.Password + "\r\n")
	c.Expect("test@pipelette:/$ ")
}

// mark sends AYT and returns everything the server sent up to its
// answer: the server processes commands in order, so whatever the
// previous commands caused is in it.
func mark(c *plugintest.Conn) string {
	c.Send(cmd(telnet.AYT))
	return c.Expect(aytReply)
}

func hasNegotiation(s string) bool {
	for _, v := range []byte{WILL, WONT, DO, DONT} {
		if strings.Contains(s, string([]byte{IAC, v})) {
			return true
		}
	}
	return false
}

func TestInitialNegotiation(t *testing.T) {
	c := plugintest.Dial(t, start(t, nil))
	c.Expect(defaultOffer)
	c.Send(neg(DO, telnet.OptEcho) + neg(DO, telnet.OptSGA) + neg(WILL, telnet.OptSGA) +
		neg(WILL, telnet.OptTType) + neg(WILL, telnet.OptNAWS) + neg(WILL, telnet.OptTSpeed) +
		neg(WILL, telnet.OptXDispLoc) + neg(WILL, telnet.OptNewEnviron) + neg(WONT, telnet.OptTN3270E) + neg(WONT, telnet.OptSendLoc))
	// RFC 1073: width 255 has its 255 byte doubled.
	c.Send(sb(telnet.OptNAWS, 0, 255, 0, 50))
	send := func(opt byte) string { return sb(opt, telnet.SubSEND) }
	got := c.Expect(send(telnet.OptTType))
	if hasNegotiation(got) {
		t.Errorf("answers to our own offers were acknowledged: %q", got)
	}
	c.Expect(send(telnet.OptTSpeed))
	c.Expect(send(telnet.OptXDispLoc))
	c.Expect(sb(telnet.OptNewEnviron, telnet.SubSEND, 0, 'U', 'S', 'E', 'R', 0, 3))

	// RFC 1091 cycling: the list ends when a name repeats; then one more
	// SEND brings the client back to the top of its list.
	c.Send(is(telnet.OptTType, "XTERM-256COLOR"))
	c.Expect(send(telnet.OptTType))
	c.Send(is(telnet.OptTType, "VT220"))
	c.Expect(send(telnet.OptTType))
	c.Send(is(telnet.OptTType, "VT220"))
	c.Expect(send(telnet.OptTType))
	c.Send(is(telnet.OptTType, "XTERM-256COLOR"))

	c.Send(is(telnet.OptTSpeed, "38400,19200"))
	c.Send(is(telnet.OptXDispLoc, "client.example:0.0"))
	// NEW-ENVIRON: USER fills in the login name.
	c.Send(sb(telnet.OptNewEnviron, append([]byte{telnet.SubIS, 0}, "USER\x01test\x03LANG\x01C.UTF-8"...)...))
	got = c.Expect("Password: ")
	if strings.Contains(got, "login:") {
		t.Errorf("USER from NEW-ENVIRON did not skip the name prompt: %q", got)
	}
	c.Send(plugintest.Password + "\r\n")
	c.Expect("test@pipelette:/$ ")
	c.Send("info\r\n")
	info := c.Expect("test@pipelette:/$ ")
	for _, want := range []string{
		"xterm-256color", "255 columns x 50 rows", "38400 / 19200 bps",
		"XTERM-256COLOR,VT220", "server=yes client=no", "telnet.naws",
	} {
		if !strings.Contains(info, want) {
			t.Errorf("info lacks %q:\n%s", want, info)
		}
	}
	// RFC 1073: zero means unknown, the size stays.
	c.Send(sb(telnet.OptNAWS, 0, 0, 0, 0) + "info\r\n")
	if info := c.Expect("test@pipelette:/$ "); !strings.Contains(info, "255 columns x 50 rows") {
		t.Errorf("NAWS 0x0 changed the size:\n%s", info)
	}
	c.Send("env\r\n")
	env := c.Expect("test@pipelette:/$ ")
	for _, want := range []string{"DISPLAY=client.example:0.0", "LANG=C.UTF-8", "USER=test"} {
		if !strings.Contains(env, want) {
			t.Errorf("env lacks %q:\n%s", want, env)
		}
	}
}

func TestQMethodLoopPrevention(t *testing.T) {
	c := plugintest.Dial(t, start(t, nil))
	c.Expect(defaultOffer)
	// Inconsistent answers: ECHO refused then requested, SGA accepted
	// twice, TTYPE refused then offered.
	c.Send(neg(DONT, telnet.OptEcho) + neg(DO, telnet.OptEcho) + neg(DO, telnet.OptEcho) +
		neg(DO, telnet.OptSGA) + neg(DO, telnet.OptSGA) + neg(WILL, telnet.OptSGA) + neg(WILL, telnet.OptSGA) +
		neg(WONT, telnet.OptTType) + neg(WONT, telnet.OptTType) +
		neg(WONT, telnet.OptNAWS) + neg(WONT, telnet.OptTSpeed) + neg(WONT, telnet.OptXDispLoc) +
		neg(WONT, telnet.OptNewEnviron) + neg(WONT, telnet.OptTN3270E) + neg(WONT, telnet.OptSendLoc))
	got := mark(c)
	// Only the second request (DO ECHO after a refusal) needs an
	// answer; repeated requests for the current state get none.
	if want := neg(WILL, telnet.OptEcho); strings.Count(got, want) != 1 || hasNegotiation(strings.Replace(got, want, "", 1)) {
		t.Errorf("negotiation replies %q, want exactly one WILL ECHO", got)
	}
	// Disabling: one answer, then silence.
	c.Send(neg(DONT, telnet.OptEcho) + neg(DONT, telnet.OptEcho) + neg(WONT, telnet.OptTType))
	got = mark(c)
	if want := neg(WONT, telnet.OptEcho); strings.Count(got, want) != 1 || hasNegotiation(strings.Replace(got, want, "", 1)) {
		t.Errorf("replies %q, want exactly one WONT ECHO", got)
	}
	// A client offering what it refused before is accepted once.
	c.Send(neg(WILL, telnet.OptTType) + neg(WILL, telnet.OptTType))
	got = mark(c)
	if want := neg(DO, telnet.OptTType); strings.Count(got, want) != 1 {
		t.Errorf("replies %q, want one DO TTYPE", got)
	}
	if !strings.Contains(got, sb(telnet.OptTType, telnet.SubSEND)) {
		t.Errorf("no TTYPE SEND after the client's WILL: %q", got)
	}
}

func TestTerminalTypeEnds(t *testing.T) {
	cases := []struct {
		name    string
		answers []string
		term    string
		extra   bool
	}{
		{"single name repeated (PuTTY)", []string{"xterm", "xterm"}, "xterm", false},
		{"list wrapping to the first name", []string{"VT220", "VT100", "VT220"}, "vt220", false},
		{"list ending with a repeat", []string{"ANSI", "DUMB", "DUMB"}, "ansi", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := plugintest.Dial(t, start(t, map[string]any{"offer": []string{"echo", "sga", "ttype"}}))
			c.Expect(neg(DO, telnet.OptTType))
			c.Send(neg(DO, telnet.OptEcho) + neg(DO, telnet.OptSGA) + neg(WILL, telnet.OptSGA) + neg(WILL, telnet.OptTType))
			for _, a := range tc.answers {
				c.Expect(sb(telnet.OptTType, telnet.SubSEND))
				c.Send(is(telnet.OptTType, a))
			}
			if tc.extra {
				c.Expect(sb(telnet.OptTType, telnet.SubSEND))
				c.Send(is(telnet.OptTType, tc.answers[0]))
			}
			got := c.Expect("login: ")
			if strings.Contains(got, sb(telnet.OptTType, telnet.SubSEND)) {
				t.Errorf("asked again after the end of the list: %q", got)
			}
			c.Send("test\r\n")
			c.Expect("Password: ")
			c.Send(plugintest.Password + "\r\n")
			c.Expect("$ ")
			c.Send("info\r\n")
			if info := c.Expect("$ "); !strings.Contains(info, "TERM               "+tc.term+"\r\n") {
				t.Errorf("TERM is not %q:\n%s", tc.term, info)
			}
		})
	}
}

func TestEchoOnOff(t *testing.T) {
	addr := start(t, nil)
	c := dial(t, addr)
	c.Send("test\r\n")
	c.Expect("test\r\nPassword: ")
	// The client refuses ECHO: it echoes itself, the server must not.
	c = plugintest.Dial(t, addr)
	c.Expect(defaultOffer)
	c.Send(strings.Replace(acceptBasic, neg(DO, telnet.OptEcho), neg(DONT, telnet.OptEcho), 1))
	c.Expect("login: ")
	c.Send("test\r\n")
	if got := c.Expect("Password: "); strings.Contains(got, "test") {
		t.Errorf("server echoed without ECHO: %q", got)
	}
	// The client echoing for the server makes no sense for a terminal.
	c.Send(neg(WILL, telnet.OptEcho))
	c.Expect(neg(DONT, telnet.OptEcho))
}

func TestNewlinesAndBinary(t *testing.T) {
	f := false
	// No ECHO: only the echo backend sends anything back.
	addr := plugintest.Start(t, model.Listener{Proto: "telnet", Backend: "echo",
		Options: plugintest.Options(t, telnet.Config{Login: &f, Account: plugintest.Guest, Offer: []string{"sga"}})})["telnet"]
	c := plugintest.Dial(t, addr)
	c.Expect(neg(DO, telnet.OptSGA))
	c.Send(neg(DO, telnet.OptSGA) + neg(WILL, telnet.OptSGA))
	// Synchronise with the echo backend's raw mode.
	c.Send("x")
	c.Expect("x")
	// NVT: client CR LF and CR NUL are both a CR for the program; the
	// program's bare CR goes out as CR NUL; IAC is doubled both ways.
	c.Send("a\r\nb\r\x00c\xff\xffd")
	c.Expect("a\r\x00b\r\x00c\xff\xffd")
	// Binary both ways: bytes as they are, except IAC doubling.
	c.Send(neg(WILL, telnet.OptBinary) + neg(DO, telnet.OptBinary))
	c.Expect(neg(DO, telnet.OptBinary) + neg(WILL, telnet.OptBinary))
	c.Send("e\r\nf\r\x00g\xff\xff")
	c.Expect("e\r\nf\r\x00g\xff\xff")
	// Binary in one direction only (client to server).
	c.Send(neg(DONT, telnet.OptBinary))
	c.Expect(neg(WONT, telnet.OptBinary))
	c.Send("h\r\n")
	c.Expect("h\r\n")
	// The NUL after a bare CR goes out with the next byte.
	c.Send("i\rj")
	c.Expect("i\r\x00j")
}

func TestCommands(t *testing.T) {
	c := dial(t, start(t, nil))
	login(c)
	// EC and EL edit the line like the erase and kill characters.
	c.Send("echo abX" + cmd(telnet.EC) + "c\r\n")
	c.Expect("abc\r\n")
	// The echo of the command line, then its output.
	c.Send("rm -rf junk" + cmd(telnet.EL) + "echo kept\r\n")
	c.Expect("echo kept\r\nkept\r\n")
	// IP interrupts like ^C: the partial line is dropped.
	c.Send("echo lost" + cmd(telnet.IP))
	c.Expect("^C")
	c.Expect("$ ")
	c.Send("echo after\r\n")
	if got := c.Expect("echo after\r\nafter\r\n"); strings.Contains(got, "lost\r\n") {
		t.Errorf("interrupted line ran: %q", got)
	}
	// IP stops a running command.
	c.Send("sleep 30\r\n")
	c.Expect("sleep 30\r\n")
	c.Send(cmd(telnet.IP))
	c.Expect("$ ")
	// AYT, NOP, GA, DM, BRK are harmless; the session goes on.
	c.Send(cmd(telnet.NOP) + cmd(telnet.GA) + cmd(telnet.DM) + cmd(telnet.BRK))
	if got := mark(c); !strings.Contains(got, "\r\n"+aytReply) {
		t.Errorf("AYT reply: %q", got)
	}
	// AO answers with a Synch (its DM, in band).
	c.Send(cmd(telnet.AO))
	c.Expect(cmd(telnet.DM))
	c.Send("echo alive\r\n")
	c.Expect("echo alive\r\nalive\r\n")
}

func TestStatus(t *testing.T) {
	c := dial(t, start(t, nil))
	c.Send(neg(DO, telnet.OptStatus))
	c.Expect(neg(WILL, telnet.OptStatus))
	c.Send(sb(telnet.OptStatus, telnet.SubSEND))
	c.Expect(sb(telnet.OptStatus, telnet.SubIS,
		WILL, telnet.OptEcho, WILL, telnet.OptSGA, DO, telnet.OptSGA, WILL, telnet.OptStatus))
}

func TestTimingMark(t *testing.T) {
	c := dial(t, start(t, nil))
	// Every DO TIMING-MARK is answered.
	for range 2 {
		c.Send(neg(DO, telnet.OptTimingMark))
		c.Expect(neg(WILL, telnet.OptTimingMark))
	}
	// The server never asked: a WILL is ignored (RFC 860 DONT).
	c.Send(neg(WILL, telnet.OptTimingMark))
	c.Expect(neg(DONT, telnet.OptTimingMark))
}

func TestLogout(t *testing.T) {
	c := dial(t, start(t, nil))
	login(c)
	c.Send(neg(DO, telnet.OptLogout))
	c.Expect(neg(WILL, telnet.OptLogout))
	c.ExpectClosed()
}

func TestRefusedOptions(t *testing.T) {
	c := dial(t, start(t, nil))
	c.Send(neg(WILL, telnet.OptAuth) + neg(DO, telnet.OptEncrypt) + neg(WILL, telnet.OptEncrypt) +
		neg(DO, 200) + neg(WILL, 200) + sb(200, 1, 2, IAC) + sb(telnet.OptAuth, 1, 0))
	got := mark(c)
	want := neg(DONT, telnet.OptAuth) + neg(WONT, telnet.OptEncrypt) + neg(DONT, telnet.OptEncrypt) +
		neg(WONT, 200) + neg(DONT, 200)
	if !strings.HasPrefix(got, want) || hasNegotiation(strings.TrimPrefix(got, want)) {
		t.Errorf("got %q, want %q then the AYT reply", got, want)
	}
	// Refusing to disable is never allowed, and disabling what is off
	// needs no answer.
	c.Send(neg(WONT, telnet.OptAuth) + neg(DONT, 200))
	if got := mark(c); hasNegotiation(got) {
		t.Errorf("answered a request for the current state: %q", got)
	}
}

func TestGoAheadAndEndOfRecord(t *testing.T) {
	c := plugintest.Dial(t, start(t, map[string]any{"offer": []string{"echo", "sga", "eor"}}))
	c.Expect(neg(WILL, telnet.OptEcho) + neg(WILL, telnet.OptSGA) + neg(DO, telnet.OptSGA) +
		neg(WILL, telnet.OptEOR) + neg(DO, telnet.OptEOR))
	// SGA refused: the server says GA whenever it waits for input
	// (RFC 858); EOR accepted: each prompt is a record (RFC 885).
	c.Send(neg(DO, telnet.OptEcho) + neg(DONT, telnet.OptSGA) + neg(WONT, telnet.OptSGA) +
		neg(DO, telnet.OptEOR) + neg(WILL, telnet.OptEOR))
	c.Expect("login: " + cmd(telnet.EOR) + cmd(telnet.GA))
	c.Send("test\r\n")
	c.Expect("Password: " + cmd(telnet.EOR) + cmd(telnet.GA))
}

func TestFlowControl(t *testing.T) {
	c := dial(t, start(t, nil))
	login(c)
	// The client asks the server's line discipline to stop flow control.
	c.Send(neg(DO, telnet.OptLFlow))
	c.Expect(neg(WILL, telnet.OptLFlow))
	c.Send(sb(telnet.OptLFlow, 0) + sb(telnet.OptLFlow, 2))
	c.Send("stty\r\n")
	got := c.Expect("$ ")
	if !strings.Contains(got, "-ixon") || strings.Contains(got, "-ixany") {
		t.Errorf("stty after OFF, RESTART-ANY: %q", got)
	}
}

func TestLinemodeOffByDefault(t *testing.T) {
	c := dial(t, start(t, nil))
	c.Send(neg(WILL, telnet.OptLinemode))
	c.Expect(neg(DONT, telnet.OptLinemode))
	// RFC 1184 section 5.7: the server is never the WILL LINEMODE side.
	c.Send(neg(DO, telnet.OptLinemode))
	c.Expect(neg(WONT, telnet.OptLinemode))
}

func TestLinemode(t *testing.T) {
	c := plugintest.Dial(t, start(t, map[string]any{"offer": []string{"echo", "sga"}, "linemode": true}))
	c.Expect(neg(DO, telnet.OptLinemode) + neg(DO, telnet.OptLFlow))
	c.Send(neg(DO, telnet.OptEcho) + neg(DO, telnet.OptSGA) + neg(WILL, telnet.OptSGA) +
		neg(WILL, telnet.OptLinemode) + neg(WILL, telnet.OptLFlow))
	// RFC 1184: the server sets the mode (canonical line discipline:
	// EDIT|TRAPSIG); the client then edits and echoes, so WONT ECHO.
	c.Expect(sb(telnet.OptLinemode, 1, 3))
	c.Expect(neg(WONT, telnet.OptEcho))
	// RFC 1372: flow control on, restart on XON only.
	c.Expect(sb(telnet.OptLFlow, 1) + sb(telnet.OptLFlow, 3))
	c.Send(neg(DONT, telnet.OptEcho) + sb(telnet.OptLinemode, 1, 3|4))
	// The client exports its characters (the login waits for them): IP
	// unchanged (no answer), EC changed to ^H (acknowledged), CR as XON
	// refused at a lower level.
	c.Send(sb(telnet.OptLinemode, 3, 3, 2|64|32, 3, 10, 2, 8, 15, 2, '\r'))
	c.Expect(sb(telnet.OptLinemode, 3, 10, 2|128, 8, 15, 1, 0x11))
	c.Expect("login: ")
	// FORWARDMASK is the server's to ask for; refused.
	c.Send(sb(telnet.OptLinemode, DO, 2, 0xff, 0xff))
	c.Expect(sb(telnet.OptLinemode, WONT, 2))
	// 0 SLC_VALUE 0: the whole table, with the new erase character.
	c.Send(sb(telnet.OptLinemode, 3, 0, 2, 0))
	dump := c.Expect(string([]byte{IAC, telnet.SE}))
	for _, want := range []string{"\x03\x62\x03", "\x0a\x02\x08", "\x01\x03\x00"} {
		if !strings.Contains(dump, want) {
			t.Errorf("SLC dump %q lacks % x", dump, want)
		}
	}

	// Login: the client edits the name; for the password the line
	// discipline stops echoing, so the server takes ECHO (nobody echoes).
	c.Send("echo\r\n")
	c.Expect("Password: ")
	c.Expect(neg(WILL, telnet.OptEcho))
	c.Send(neg(DO, telnet.OptEcho))
	c.Send(plugintest.Password + "\r\n")
	// The echo backend switches to raw mode: MODE 0, server echo.
	c.Expect(sb(telnet.OptLinemode, 1, 0))
	c.Send(sb(telnet.OptLinemode, 1, 4))
	c.Send("z")
	c.Expect("z")
}

func TestOptionErrors(t *testing.T) {
	f := false
	cases := []any{
		map[string]any{"bogus": 1},
		map[string]any{"offer": "echo"},
		telnet.Config{Account: plugintest.User}, // an account without login: false
		telnet.Config{Login: &f},                // login off without an account
		telnet.Config{Offer: []string{"no-such-option"}},
		telnet.Config{Offer: []string{"encrypt"}},
		telnet.Config{Offer: []string{"authentication"}},
		telnet.Config{Offer: []string{"timing-mark"}},
		telnet.Config{Offer: []string{"echo", "ECHO"}},
		map[string]any{"negotiation_timeout_ms": -1},
		map[string]any{"negotiation_timeout_ms": 600000},
	}
	for _, o := range cases {
		cfg := model.Listener{Proto: "telnet", Addr: "127.0.0.1:0", Options: plugintest.Options(t, o)}
		if err := plugintest.Prepare(t, cfg); err == nil {
			t.Errorf("options %+v accepted", o)
		}
	}
	ok := []any{
		telnet.Config{Login: &f, Account: plugintest.Guest}, // runs as guest
		telnet.Config{Offer: []string{"BINARY", "NAWS", "TTYPE", "new-environ"}},
		map[string]any{"offer": []string{}, "negotiation_timeout_ms": 0},
		map[string]any{"linemode": true, "offer": []string{"linemode"}},
	}
	for _, o := range ok {
		cfg := model.Listener{Proto: "telnet", Addr: "127.0.0.1:0", Options: plugintest.Options(t, o)}
		if err := plugintest.Prepare(t, cfg); err != nil {
			t.Errorf("options %+v refused: %v", o, err)
		}
	}
}

func TestNegotiationTimeout(t *testing.T) {
	// A client that answers nothing still gets the login prompt.
	c := plugintest.Dial(t, start(t, map[string]any{"negotiation_timeout_ms": 100}))
	c.Expect(defaultOffer)
	c.Expect("login: ")
}

func TestRegistry(t *testing.T) {
	plugintest.CheckRegistries(t)
	names := telnet.Options.Names()
	for _, want := range []string{"echo", "naws", "terminal-type", "linemode", "new-environ", "authentication", "encrypt"} {
		found := false
		for _, n := range names {
			found = found || n == want
		}
		if !found {
			t.Errorf("option %q not registered (have %v)", want, names)
		}
	}
	o, info, err := telnet.LookupName("TTYPE")
	if err != nil || o.Code != telnet.OptTType || !strings.HasPrefix(info.Summary, "option 24:") {
		t.Errorf("lookup TTYPE: %+v %+v %v", o, info, err)
	}
}

// An account without a password: login: and no Password:, typed or
// carried by NEW-ENVIRON USER; an account with one is still asked.
func TestLoginNoPassword(t *testing.T) {
	addr := start(t, nil)
	c := dial(t, addr)
	c.Send(plugintest.Guest + "\r\n")
	if got := c.Expect("guest@pipelette:/$ "); strings.Contains(got, "Password") {
		t.Errorf("a password asked: %q", got)
	}
	c.Send("whoami\r\n")
	c.Expect("guest\r\n")

	d := plugintest.Dial(t, start(t, map[string]any{"offer": []string{"echo", "sga", "new-environ"}}))
	d.Expect(neg(DO, telnet.OptNewEnviron))
	d.Send(neg(DO, telnet.OptEcho) + neg(DO, telnet.OptSGA) + neg(WILL, telnet.OptSGA) + neg(WILL, telnet.OptNewEnviron))
	d.Expect(sb(telnet.OptNewEnviron, telnet.SubSEND, 0, 'U', 'S', 'E', 'R', 0, 3))
	d.Send(sb(telnet.OptNewEnviron, append([]byte{telnet.SubIS}, "\x00USER\x01guest"...)...))
	if got := d.Expect("guest@pipelette:/$ "); strings.Contains(got, "Password") || strings.Contains(got, "login:") {
		t.Errorf("asked although USER names an account without a password: %q", got)
	}

	e := dial(t, addr)
	login(e)
}

func TestNewEnvironUserSkipsLoginName(t *testing.T) {
	c := plugintest.Dial(t, start(t, map[string]any{"offer": []string{"echo", "sga", "new-environ"}}))
	c.Expect(neg(DO, telnet.OptNewEnviron))
	c.Send(neg(DO, telnet.OptEcho) + neg(DO, telnet.OptSGA) + neg(WILL, telnet.OptSGA) + neg(WILL, telnet.OptNewEnviron))
	c.Expect(sb(telnet.OptNewEnviron, telnet.SubSEND, 0, 'U', 'S', 'E', 'R', 0, 3))
	// RFC 1572 example layout: an undefined variable, an empty one, an
	// ESC-quoted VALUE byte in a user variable's value.
	c.Send(sb(telnet.OptNewEnviron, append([]byte{telnet.SubIS},
		"\x00USER\x01test\x00ACCT\x03EMPTY\x01\x03ODD\x01a\x02\x01b"...)...))
	if got := c.Expect("Password: "); strings.Contains(got, "login:") {
		t.Errorf("name asked although USER was sent: %q", got)
	}
	c.Send(plugintest.Password + "\r\n")
	c.Expect("$ ")
	c.Send("env\r\n")
	env := c.Expect("$ ")
	for _, want := range []string{"USER=test\r\n", "EMPTY=\r\n", "ODD=a\x01b\r\n"} {
		if !strings.Contains(env, want) {
			t.Errorf("env lacks %q:\n%q", want, env)
		}
	}
	if strings.Contains(env, "ACCT") {
		t.Errorf("undefined variable set:\n%s", env)
	}
}

func TestOldEnvironReversedCodes(t *testing.T) {
	c := plugintest.Dial(t, start(t, map[string]any{"offer": []string{"echo", "sga", "environ"}}))
	c.Expect(neg(DO, telnet.OptEnviron))
	c.Send(neg(DO, telnet.OptEcho) + neg(DO, telnet.OptSGA) + neg(WILL, telnet.OptSGA) + neg(WILL, telnet.OptEnviron))
	c.Expect(sb(telnet.OptEnviron, telnet.SubSEND))
	// A BSD client: VAR = 1, VALUE = 0 (RFC 1571: IS followed by 1).
	c.Send(sb(telnet.OptEnviron, append([]byte{telnet.SubIS}, "\x01USER\x00test"...)...))
	if got := c.Expect("Password: "); strings.Contains(got, "login:") {
		t.Errorf("USER from ENVIRON ignored: %q", got)
	}
}

func TestNewEnvironPreferred(t *testing.T) {
	addr := start(t, map[string]any{"offer": []string{"echo", "sga", "environ", "new-environ"}})
	answer := neg(DO, telnet.OptEcho) + neg(DO, telnet.OptSGA) + neg(WILL, telnet.OptSGA) + neg(WILL, telnet.OptEnviron)
	// Both accepted: only NEW-ENVIRON is asked.
	c := plugintest.Dial(t, addr)
	c.Expect(neg(DO, telnet.OptNewEnviron))
	c.Send(answer + neg(WILL, telnet.OptNewEnviron))
	c.Expect(sb(telnet.OptNewEnviron, telnet.SubSEND, 0, 'U', 'S', 'E', 'R', 0, 3))
	if got := mark(c); strings.Contains(got, sb(telnet.OptEnviron, telnet.SubSEND)) {
		t.Errorf("asked through ENVIRON too: %q", got)
	}
	// NEW-ENVIRON refused: ENVIRON is asked.
	c = plugintest.Dial(t, addr)
	c.Expect(neg(DO, telnet.OptNewEnviron))
	c.Send(answer + neg(WONT, telnet.OptNewEnviron))
	c.Expect(sb(telnet.OptEnviron, telnet.SubSEND))
}

// CHARSET (RFC 2066) on a server whose set is ISO-8859-1: that set is
// accepted under the name the client gives it, UTF-8 is not, and the
// session's set stays the server's either way.
func TestCharsetServerSetWins(t *testing.T) {
	addr := plugintest.Start(t, model.Listener{Proto: "telnet", Charset: "iso-8859-1"})["telnet"]
	c := dial(t, addr)
	c.Send(neg(WILL, telnet.OptCharset))
	c.Expect(neg(DO, telnet.OptCharset))
	c.Send(sb(telnet.OptCharset, append([]byte{1}, ";UTF-8;latin1;ISO-8859-1"...)...))
	c.Expect(sb(telnet.OptCharset, append([]byte{2}, "latin1"...)...))
	c.Send(sb(telnet.OptCharset, append([]byte{1}, ";UTF-8;KOI8-R"...)...))
	c.Expect(sb(telnet.OptCharset, 3))
	login(c)
	c.Send("echo caf\xe9\r\n")
	c.Expect("caf\xe9\r\n")
}

// SEND-LOCATION (RFC 779): the location the client sends is recorded,
// and an IP address in hex is decoded. CHARSET (RFC 2066): the client's
// REQUEST gets ACCEPTED with UTF-8, a list without a known set REJECTED.
func TestSendLocationAndCharset(t *testing.T) {
	c := dial(t, start(t, nil))
	c.Send(neg(WILL, telnet.OptSendLoc))
	c.Expect(neg(DO, telnet.OptSendLoc))
	c.Send(sb(telnet.OptSendLoc, []byte("0A000001")...))
	c.Send(neg(WILL, telnet.OptCharset))
	c.Expect(neg(DO, telnet.OptCharset))
	c.Send(sb(telnet.OptCharset, append([]byte{1}, ";ISO-8859-1;UTF-8"...)...))
	c.Expect(sb(telnet.OptCharset, append([]byte{2}, "UTF-8"...)...))
	c.Send(sb(telnet.OptCharset, append([]byte{1}, " EBCDIC-US KOI8-R"...)...))
	c.Expect(sb(telnet.OptCharset, 3))
	login(c)
	c.Send("info\r\n")
	info := c.Expect("test@pipelette:/$ ")
	for _, want := range []string{"0A000001", "10.0.0.1", "UTF-8"} {
		if !strings.Contains(info, want) {
			t.Errorf("info lacks %q:\n%s", want, info)
		}
	}
}
