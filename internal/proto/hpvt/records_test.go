package hpvt_test

import (
	"encoding/binary"
	"strings"
	"testing"

	"github.com/nebuloss/pipelette/internal/plugintest"
	"github.com/nebuloss/pipelette/internal/proto/hpvt"
)

// Record mode: the MPE interpreter reads records through the client's
// own driver (CONFORMANCE.md, "Character mode and record mode").

type readReq struct {
	id, flags, count, timeout uint16
}

func parseRead(m []byte) readReq {
	return readReq{binary.BigEndian.Uint16(m[6:]), binary.BigEndian.Uint16(m[8:]), binary.BigEndian.Uint16(m[10:]), binary.BigEndian.Uint16(m[12:])}
}

// driver returns the client's driver state.
func (c *client) driver() (echo, edit, term byte, bin bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.echo, c.edit, c.term, c.binary
}

// expire ends the pending read as the client's timer would.
func (c *client) expire() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.complete(compTimeout, c.line)
}

// mpeLogon logs on with HELLO and the user password prompt (the host's
// logon), then waits for the MPE interpreter's prompt.
func mpeLogon(t *testing.T, c *client) {
	t.Helper()
	c.Expect("MPE XL:")
	if r := parseRead(c.waitRead(0)); r.flags != 0x8000 || r.count != 255 || r.timeout != 0 {
		t.Errorf("logon read %+v", r)
	}
	if echo, edit, _, bin := c.driver(); echo != 3 || edit != 1 || bin {
		t.Errorf("logon read: driver echo %d edit %d binary %v", echo, edit, bin)
	}
	_, n := c.lastRead()
	c.Type("HELLO TEST.PIPELINE\r")
	// The client echoed the line and its CR LF.
	c.Expect("HELLO TEST.PIPELINE\r\nENTER USER (TEST) PASSWORD:")
	if r := parseRead(c.waitRead(n)); r.flags != 0xa000 || r.count != 80 {
		t.Errorf("password read %+v", r)
	}
	if echo, _, _, _ := c.driver(); echo != 1 {
		t.Errorf("password read with echo %d", echo)
	}
	c.Type(plugintest.Password + "\r")
	// Echo off: the host moves to the next line itself.
	got := c.Expect("HP3000 Release:")
	if strings.Contains(got, plugintest.Password) || !strings.HasPrefix(got, "\r\n") {
		t.Errorf("after the password: %q", got)
	}
	c.Expect("\r\n:")
}

// waitPending waits until the client holds a read.
func (c *client) waitPending() {
	c.t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.wait("a pending read", func() bool { return c.readID != nil })
}

// readTest runs TESTREAD;PARM=n up to its read and returns the read.
func readTest(t *testing.T, c *client, n int, prompt string) readReq {
	t.Helper()
	c.waitPending()
	_, k := c.lastRead()
	c.Type("RUN TESTREAD;PARM=" + string(rune('0'+n)) + "\r")
	c.Expect(prompt)
	r := c.waitRead(k)
	return parseRead(r)
}

func TestMPERecordReads(t *testing.T) {
	c := dial(t, start(t, hpvt.Options{}, "mpe"))
	mpeLogon(t, c)
	c.Type("SHOWME\r")
	c.Expect("USER: #S")
	c.Expect("TEST.PIPELINE,PUB")
	c.Expect("\r\n:")

	// Terminator: edited, ';' as the alternate terminator, in the data.
	r := readTest(t, c, 4, "END WITH ;>")
	if _, edit, term, _ := c.driver(); edit != 1 || term != ';' || r.flags != 0x8000 {
		t.Errorf("terminator read: edit %d term %q %+v", edit, term, r)
	}
	c.Type("ab;")
	c.Expect("ab;\r")
	c.Expect("READ 3 BYTES, ENDED BY THE TERMINATOR")
	c.Expect(`TEXT: "ab;"`)
	c.Expect("\r\n:")

	// Count: the read ends at the fifth key.
	r = readTest(t, c, 5, "5 BYTES>")
	if r.count != 5 {
		t.Errorf("count read %+v", r)
	}
	c.Type("abcde")
	c.Expect("READ 5 BYTES, ENDED BY THE COUNT")
	c.Expect("\r\n:")

	// Binary: CR, BS and ^Y are data.
	r = readTest(t, c, 3, "8 BYTES>")
	if _, _, _, bin := c.driver(); !bin || r.count != 8 || r.flags != 0xa000 || r.timeout != 60 {
		t.Errorf("binary read: %v %+v", bin, r)
	}
	c.Type("\r\b\x19abcde")
	c.Expect("READ 8 BYTES, ENDED BY THE COUNT")
	c.Expect("HEX:  0D 08 19 61 62 63 64 65")
	c.Expect("\r\n:")
	// The next read leaves binary mode.
	c.waitPending()
	if _, _, _, bin := c.driver(); bin {
		t.Error("still binary after the binary read")
	}

	// Timed: the client times the read; its partial data comes back.
	r = readTest(t, c, 1, "WITHIN 10 SECONDS>")
	if r.timeout != 10 || r.flags != 0x8000 {
		t.Errorf("timed read %+v", r)
	}
	c.Type("par")
	c.Expect("par")
	c.expire()
	c.Expect("READ 3 BYTES, ENDED BY THE TIMEOUT")
	c.Expect("\r\n:")

	// Echo off: nothing shows, the host ends the line.
	readTest(t, c, 2, "PASSWORD>")
	c.Type("hid\x08de\r")
	if got := c.Expect("READ 4 BYTES, ENDED BY RETURN"); strings.Contains(got, "hid") {
		t.Errorf("echo-off read echoed: %q", got)
	}
	c.Expect(`TEXT: "hide"`)
	c.Expect("\r\n:")

	// Unknown commands: CIERR 975.
	c.Type("FROB\r")
	c.Expect("UNKNOWN COMMAND NAME. (CIERR 975)\r\n:")

	c.Type("BYE\r")
	c.Expect("CPU=")
	if r := c.ExpectTerminated(); r != 0 {
		t.Errorf("terminate reason %d", r)
	}
	c.checkClean()
}

func TestMPECarriageControl(t *testing.T) {
	c := dial(t, start(t, hpvt.Options{}, "mpe"))
	mpeLogon(t, c)
	c.Type("RUN TESTCC\r")
	for _, want := range []string{
		"\r\fTESTCC: THIS PAGE BEGAN",
		"(PAGE EJECT: A FORM FEED)\r\n%40",
		"ONE BLANK LINE FOLLOWS\r\n\n(AFTER DOUBLE SPACE)\r\n",
		"TWO BLANK LINES FOLLOW\r\n\n\n(AFTER TRIPLE SPACE)",
		"OVERWRITTEN ... WRONG\r%200",
		"OVERPRINTS ... WRONG\r%53",
		"SKIP 2 LINES: ONE BLANK LINE FOLLOWS\r\n\n(AFTER SKIP 2)",
		"ON THIS LINE:[A][B][C]\r\n",
		"\r\n\n%60 PRESPACE",
		"\r\n\n\n%203 PRESPACE: TWO BLANK LINES BEFORE THIS ONE\r\nCONTROL CODE 0",
		"END OF TESTCC\r\n:",
	} {
		c.Expect(want)
	}
	c.checkClean()
}

// Break during a program's read: BREAK, then RESUME says READ PENDING
// and reads again; a completion for the read the break ended, arriving
// late (as TTerm may send it), is typed ahead into the BREAK prompt's
// read: neither lost nor read twice.
func TestMPEBreakAndStaleRead(t *testing.T) {
	c := dial(t, start(t, hpvt.Options{}, "mpe"))
	mpeLogon(t, c)
	first := readTest(t, c, 6, "UNEDITED>")
	if _, edit, term, _ := c.driver(); edit != 2 || term != '\r' {
		t.Errorf("unedited read: edit %d term %q", edit, term)
	}
	_, n := c.lastRead()
	c.Break()
	c.Expect(":")
	c.waitRead(n)
	c.Type("SHOWME\r")
	c.Expect("(IN BREAK)")
	c.Expect("\r\n:")

	// RESUME, as a late completion of the program's read.
	c.waitPending()
	_, n = c.lastRead()
	c.mu.Lock()
	c.completeID([]byte{byte(first.id >> 8), byte(first.id)}, compSuccess, []byte("RESUME"))
	c.mu.Unlock()
	c.Expect("RESUME\r\nREAD PENDING\r\n")
	c.waitRead(n)
	c.Type("x\r")
	c.Expect("READ 1 BYTES, ENDED BY RETURN")
	c.Expect("END OF TESTREAD\r\n:")
	c.Type("SHOWME\r")
	c.Expect("(NOT IN BREAK)")
	c.Expect("\r\n:")

	// Break at the prompt: a new prompt.
	c.waitPending()
	_, n = c.lastRead()
	c.Break()
	c.waitRead(n)
	c.Type("ECHO STILL HERE\r")
	c.Expect("STILL HERE\r\n:")

	// ABORT in BREAK.
	readTest(t, c, 6, "UNEDITED>")
	_, n = c.lastRead()
	c.Break()
	c.waitRead(n)
	c.Type("ABORT\r")
	c.Expect("PROGRAM ABORTED PER USER REQUEST. (CIERR 989)\r\n:")
	c.checkClean()
}

// Without the logon (login: false), the interpreter starts at once as
// the server's account; HELLO cannot log on again.
func TestMPEWithoutLogon(t *testing.T) {
	f := false
	c := dial(t, start(t, hpvt.Options{Login: &f, Account: "TEST"}, "mpe"))
	c.Expect("HP3000 Release:")
	c.Expect("\r\n:")
	c.Type("ECHO !HPUSER.!HPACCOUNT,!HPGROUP\r")
	c.Expect("TEST.PIPELINE,PUB\r\n:")
	c.Type("HELLO TEST.PIPELINE\r")
	// No logon ran: the CI has no accounts to log on again.
	c.Expect("LOGON DEVICE WON'T ALLOW THIS COMMAND. (CIERR 1403)")
	c.checkClean()
}
