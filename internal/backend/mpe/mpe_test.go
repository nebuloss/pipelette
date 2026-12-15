package mpe_test

import (
	"strings"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/backend/mpe"
	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/plugin"
	_ "github.com/nebuloss/pipelette/internal/plugins"
	"github.com/nebuloss/pipelette/internal/plugintest"
	"github.com/nebuloss/pipelette/internal/proto/telnet"
)

func TestOptionsDescribed(t *testing.T) {
	_, info, err := plugin.Backends.Lookup("mpe")
	if err != nil {
		t.Fatal(err)
	}
	plugintest.CheckFields(t, info, mpe.Options{})
}

func TestOptionErrors(t *testing.T) {
	for _, o := range []mpe.Options{{Account: "1BAD"}, {Account: "TOOLONGNAME"}, {Group: "A-B"}} {
		cfg := model.Listener{Proto: "telnet", Addr: "127.0.0.1:0", Backend: "mpe", BackendOptions: plugintest.Options(t, o)}
		if err := plugintest.Prepare(t, cfg); err == nil {
			t.Errorf("options %+v accepted", o)
		}
	}
}

// Telnet commands: the server offers ECHO and SGA, the client accepts.
const (
	iac       = "\xff"
	acceptAll = iac + "\xfd\x01" + iac + "\xfd\x03" // DO ECHO, DO SGA
	interrupt = iac + "\xf4"                        // IP
)

func startTelnet(t *testing.T, o mpe.Options) string {
	t.Helper()
	return plugintest.Start(t, model.Listener{Proto: "telnet", Backend: "mpe", BackendOptions: plugintest.Options(t, o),
		Options: plugintest.Options(t, telnet.Config{Offer: []string{"echo", "sga"}})})["telnet"]
}

// dial connects and logs on with HELLO.
func dial(t *testing.T, addr string) *plugintest.Conn {
	t.Helper()
	c := plugintest.Dial(t, addr)
	c.Send(acceptAll)
	c.Expect("MPE XL:")
	c.Send("HELLO TEST.PIPELINE\r\n")
	c.Expect("HELLO TEST.PIPELINE\r\nENTER USER PASSWORD:")
	c.Send(plugintest.Password + "\r\n")
	if got := c.Expect("HP3000 Release:"); strings.Contains(got, plugintest.Password) {
		t.Errorf("password echoed: %q", got)
	}
	c.Expect("\r\n:")
	return c
}

// run types a command and waits for its output and the next prompt.
func run(t *testing.T, c *plugintest.Conn, cmd string, want ...string) string {
	t.Helper()
	c.Send(cmd + "\r\n")
	c.Expect(cmd)
	var out string
	for _, w := range want {
		out += c.Expect(w)
	}
	return out + c.Expect("\n:")
}

func TestCommands(t *testing.T) {
	c := dial(t, startTelnet(t, mpe.Options{}))
	run(t, c, "SHOWME", "USER: #S", ",TEST.PIPELINE,PUB", "(NOT IN BREAK)", "CPU SECONDS:", "$STDIN LDEV:")
	run(t, c, "SHOWJOB", "JOBNUM  STATE", "EXEC", "TEST.PIPELINE", "1 JOBS:", "JOBFENCE= 0")
	run(t, c, "FROB", "UNKNOWN COMMAND NAME. (CIERR 975)")
	run(t, c, "SHOWM", "UNKNOWN COMMAND NAME. (CIERR 975)")
	run(t, c, ":showtime", ", 20")
	run(t, c, "ECHO !HPUSER.!HPACCOUNT,!HPGROUP", "TEST.PIPELINE,PUB")
	run(t, c, "ECHO !NOPE", "VARIABLE NOT FOUND IN VARIABLE TABLE. (CIERR 8106)")
	run(t, c, "SETVAR X 5")
	run(t, c, "SETVAR Msg 'it''s'")
	run(t, c, "SHOWVAR", "MSG = it's\r\nX = 5")
	run(t, c, "SHOWVAR HPCIERR", "HPCIERR = 8106")
	run(t, c, "SHOWVAR H@USER", "HPUSER = TEST")
	run(t, c, "SHOWVAR NONE", "VARIABLE NAME NOT FOUND IN VARIABLE TABLE. (CIWARN 8101)")
	run(t, c, "SETVAR HPUSER 'A'", "ASSIGNMENT TO VARIABLE NOT ALLOWED: READONLY. (CIERR 8115)")
	run(t, c, "SETVAR HPREDOSIZE 'A'", "EXPECTED AN INTEGER FOR THE VALUE. (CIERR 8137)")
	run(t, c, "SETVAR 1X 2", "INVALID VARIABLE NAME. (CIERR 8110)")
	run(t, c, "DELETEVAR HPUSER", "PERMANENT VARIABLE: NO DELETION DONE. (CIERR 8117)")
	run(t, c, "DELETEVAR X")
	run(t, c, "SHOWVAR X", "(CIWARN 8101)")
	run(t, c, "LISTF", "FILENAME", "LINES", "README")
	run(t, c, "LISTF L@,1", "ACCOUNT=  PIPELINE      GROUP=  PUB", "CODE", "SIZE  TYP", "LINES", "1B  BA")
	run(t, c, "LISTF @,2", "R/B  SECTORS")
	run(t, c, "LISTF ,-1", "LISTF ,-1 OR -3 REQUIRES SM CAPABILITY. (CIERR 422)")
	run(t, c, "LISTF NOTHING", "NO FILES FOUND IN FILE-SET (CIWARN 431)")
	run(t, c, "LISTF A,1,2", "ONLY 3 PARAMETERS TO LISTF. (CIERR 427)")
	run(t, c, "PRINT LINES;START=2;END=3", "0002 the quick", "0003 the quick")
	run(t, c, "PRINT LINES.PUB.PIPELINE;END=1", "0001 the quick")
	run(t, c, "PRINT NOFILE", "NON-EXISTENT FILE. (CIERR 907)")
	run(t, c, "RUN FROB", "PROGRAM FILE FROB NOT FOUND. (CIERR 622)")
	run(t, c, "RESUME", "COMMAND ONLY ALLOWED IN BREAK. (CIERR 1686)")
	run(t, c, "HELP", "COMMANDS", "LISTF", "TESTREAD")
	run(t, c, "HELP LISTF", "SYNTAX: LISTF [fileset]")
	run(t, c, "HELP CIERR 975", "UNKNOWN COMMAND NAME. (CIERR 975)")
	run(t, c, "LISTREDO", "1) SHOWME")
	c.Send("SETVAR HPPROMPT 'MPE>'\r\n")
	c.Expect("SETVAR HPPROMPT 'MPE>'\r\nMPE>")
	c.Send("ECHO AGAIN\r\n")
	c.Expect("AGAIN\r\nMPE>")
	c.Send("DO ECHO\r\n")
	c.Expect("DO ECHO\r\nECHO AGAIN\r\nAGAIN\r\nMPE>")
	c.Send("BYE\r\n")
	c.Expect("CPU=")
	c.Expect("CONNECT=1.")
	c.ExpectClosed()
}

func TestRecordReadsOnTelnet(t *testing.T) {
	c := dial(t, startTelnet(t, mpe.Options{}))
	c.Send("RUN TESTREAD;PARM=5\r\n")
	c.Expect("5 BYTES>")
	c.Send("abcde")
	c.Expect("READ 5 BYTES, ENDED BY THE COUNT")
	c.Expect("\r\n:")
	// The implied RUN: the program's name alone.
	c.Send("TESTREAD;PARM=4\r\n")
	c.Expect("END WITH ;>")
	c.Send("ab;")
	c.Expect("ab;")
	c.Expect("READ 3 BYTES, ENDED BY THE TERMINATOR")
	c.Expect("\r\n:")
	c.Send("RUN TESTREAD;PARM=2\r\n")
	c.Expect("PASSWORD>")
	c.Send("hid\x7fde\r\n")
	if got := c.Expect("READ 4 BYTES, ENDED BY RETURN"); strings.Contains(got, "hid") {
		t.Errorf("echo-off read echoed: %q", got)
	}
	c.Expect(`TEXT: "hide"`)
	c.Expect("\r\n:")
	c.Send("RUN TESTREAD;PARM=3\r\n")
	c.Expect("8 BYTES>")
	c.Send("\x08\x19x\r\n1234")
	// Telnet's CR LF is one CR for the program.
	c.Expect("HEX:  08 19 78 0D 31 32 33 34")
	c.Expect("\r\n:")

	// The interrupt key in a program's read: BREAK, RESUME, READ
	// PENDING, the same read again.
	c.Send("RUN TESTREAD;PARM=6\r\n")
	c.Expect("UNEDITED>")
	time.Sleep(50 * time.Millisecond)
	c.Send(interrupt)
	c.Expect("\r\n:")
	run(t, c, "SHOWME", "(IN BREAK)")
	run(t, c, "LISTF", "LINES")
	c.Send("RESUME\r\n")
	c.Expect("READ PENDING\r\n")
	c.Send("q\r\n")
	c.Expect("READ 1 BYTES, ENDED BY RETURN")
	c.Expect("END OF TESTREAD\r\n:")

	// BYE in BREAK asks first.
	c.Send("RUN TESTREAD;PARM=6\r\n")
	c.Expect("UNEDITED>")
	time.Sleep(50 * time.Millisecond)
	c.Send(interrupt)
	c.Expect("\r\n:")
	c.Send("BYE\r\n")
	c.Expect("ABORT? (YES/NO)")
	c.Send("NO\r\n")
	c.Expect("COMMAND NOT ALLOWED IN BREAK. (CIERR 986)\r\n:")
	c.Send("BYE\r\n")
	c.Expect("ABORT? (YES/NO)")
	c.Send("YES\r\n")
	c.Expect("PROGRAM ABORTED PER USER REQUEST. (CIERR 989)")
	c.Expect("CPU=")
	c.ExpectClosed()
}

func TestCarriageControlOnTelnet(t *testing.T) {
	c := dial(t, startTelnet(t, mpe.Options{}))
	c.Send("RUN TESTCC\r\n")
	// A bare CR goes out as CR NUL on telnet.
	c.Expect("\r\x00\fTESTCC")
	c.Expect("ONE BLANK LINE FOLLOWS\r\n\n(AFTER DOUBLE SPACE)")
	c.Expect("WRONG\r\x00%200")
	c.Expect("ON THIS LINE:[A][B][C]\r\n")
	c.Expect("END OF TESTCC\r\n:")
}

func TestLogonErrors(t *testing.T) {
	addr := startTelnet(t, mpe.Options{})
	c := plugintest.Dial(t, addr)
	c.Send(acceptAll)
	c.Expect("MPE XL:")
	c.Send("BYE\r\n")
	c.Expect("MPE XL:")
	c.Send("LOGIN\r\n")
	c.Expect("EXPECTED HELLO, :JOB, :DATA, OR (CMD) AS LOGON. (CIERR 1402)\r\nMPE XL:")
	c.Send("HELLO NOBODY.PIPELINE\r\n")
	c.Expect("ACCT EXISTS, USER NAME DOESN'T. (CIERR 1438)\r\nMPE XL:")
	c.Send("HELLO TEST.OTHER;FROB=1\r\n")
	c.Expect("UNKNOWN KEYWORD.")
	c.Expect("NON-EXISTENT ACCOUNT. (CIERR 1437)\r\nMPE XL:")
	c.Send("HELLO TEST\r\n")
	c.Expect("EXPECTED ACCOUNT NAME. (CIERR 1426)")
	c.Expect("TOO MANY FAILED ATTEMPTS, THIS DEVICE IS NOW DISCONNECTED.")
	c.ExpectClosed()

	c = plugintest.Dial(t, addr)
	c.Send(acceptAll)
	c.Expect("MPE XL:")
	c.Send("HELLO TEST.PIPELINE,NOGROUP\r\n")
	c.Expect("ACCT/USER EXIST, GROUP NAME DOESN'T. (CIERR 1436)\r\nMPE XL:")
	c.Send("HELLO TEST.PIPELINE\r\n")
	for range 3 {
		c.Expect("ENTER USER PASSWORD:")
		c.Send("wrong\r\n")
	}
	c.Expect("INCORRECT PASSWORD. (CIERR 1441)\r\nMPE XL:")
	// The password in the command, a session name, TERM=.
	c.Send("HELLO JOB1,TEST/" + plugintest.Password + ".PIPELINE;TERM=10\r\n")
	c.Expect("HP3000 Release:")
	c.Expect("\r\n:")
	run(t, c, "SHOWJOB", "JOB1,TEST.PIPELINE")
	run(t, c, "ECHO !HPJOBNAME", "JOB1")
	// HELLO in a session: the session ends, a new one starts.
	c.Send("HELLO TEST.PIPELINE\r\n")
	c.Expect("CPU=")
	c.Expect("ENTER USER PASSWORD:")
	c.Send(plugintest.Password + "\r\n")
	c.Expect("HP3000 Release:")
	c.Expect("\r\n:")
	run(t, c, "ECHO [!HPJOBNAME]", "[]")
	c.Send("EXIT\r\n")
	c.ExpectClosed()
}

// A guest account needs no password; its name is turned into an MPE
// user name.
func TestGuestAndOptions(t *testing.T) {
	c := plugintest.Dial(t, startTelnet(t, mpe.Options{Account: "dev", Group: "work"}))
	c.Send(acceptAll)
	c.Expect("MPE XL:")
	// The home group must exist: WORK is not a directory, but the home
	// group is always the root.
	c.Send("HELLO GUEST.DEV\r\n")
	c.Expect("HP3000 Release:")
	c.Expect("\r\n:")
	run(t, c, "ECHO !HPUSER.!HPACCOUNT,!HPGROUP", "GUEST.DEV,WORK")
}
