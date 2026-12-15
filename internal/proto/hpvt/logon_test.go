package hpvt_test

import (
	"strings"
	"testing"

	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/plugintest"
	"github.com/nebuloss/pipelette/internal/secret"
)

// The host's logon (internal/mpe), over NS/VT: "MPE XL:", HELLO in its
// forms, the password prompt read with the terminal's echo off, HP's
// CI errors, three failed HELLOs ending the session.

// startAccounts runs an NS/VT server landing in backend with the test
// accounts and MANAGER (password "pipemgr").
func startAccounts(t *testing.T, backend string) string {
	t.Helper()
	h, err := secret.HashIterations("pipemgr", 10)
	if err != nil {
		t.Fatal(err)
	}
	return plugintest.StartWith(t, func(as []model.Account) []model.Account {
		return append(as, model.Account{Name: "MANAGER", Password: h})
	}, model.Listener{Proto: "hpvt", Backend: backend, Term: "hp2392"})["hpvt"]
}

// command types a command at the CI's prompt and waits for want and the
// next prompt.
func (c *client) command(cmd string, want ...string) {
	c.t.Helper()
	c.Type(cmd + "\r")
	for _, w := range want {
		c.Expect(w)
	}
	c.Expect("\r\n:")
}

// The HELLO forms: a leading colon and lower case, a session name, the
// password in the command, a logon group, ;TERM=; and HELLO in the
// session logging on again. Every user is of the account PIPELINE.
func TestHelloForms(t *testing.T) {
	c := dial(t, startAccounts(t, "mpe"))
	c.Expect("MPE XL:")
	c.Type(":hello test.pipeline\r")
	c.Expect("ENTER USER (TEST) PASSWORD:")
	if r := parseRead(c.waitRead(1)); r.flags != 0xa000 || r.count != 80 {
		t.Errorf("password read %+v", r)
	}
	if echo, _, _, _ := c.driver(); echo != 1 {
		t.Errorf("password read with echo %d", echo)
	}
	c.Type(plugintest.Password + "\r")
	c.Expect("HP3000 Release:")
	c.Expect("\r\n:")
	c.command("SHOWME", "USER: #S", ",TEST.PIPELINE,PUB", "(NOT IN BREAK)")
	c.command("ECHO !HPUSER.!HPACCOUNT,!HPGROUP,!HPHGROUP", "TEST.PIPELINE,PUB,PUB")

	// Another user; a wrong password asked again.
	c.Type("HELLO MANAGER.PIPELINE\r")
	c.Expect("CPU=")
	c.Expect("ENTER USER (MANAGER) PASSWORD:")
	c.Type("wrong\r")
	got := c.Expect("ENTER USER (MANAGER) PASSWORD:")
	if strings.Contains(got, "wrong") {
		t.Errorf("password echoed: %q", got)
	}
	c.Type("pipemgr\r")
	c.Expect("\r\n:")
	c.command("SHOWJOB", "MANAGER.PIPELINE")

	// The password in the command; a session name, the logon group and
	// the terminal type. An account password given is not asked for.
	c.Type("HELLO JOB1,MANAGER/pipemgr.PIPELINE/any,READONLY;TERM=10\r")
	c.Expect("CPU=")
	c.Expect("HP3000 Release:")
	c.Expect("\r\n:")
	c.command("SHOWME", ",MANAGER.PIPELINE,READONLY")
	c.command("ECHO !HPJOBNAME !HPGROUP !HPHGROUP", "JOB1 READONLY PUB")
	c.command("SHOWJOB", "JOB1,MANAGER.PIPELINE")
	c.command("LISTF ,1", "ACCOUNT=  PIPELINE", "GROUP=  READONLY", "LOCKED")
	c.Type("BYE\r")
	c.Expect("CPU=")
	if r := c.ExpectTerminated(); r != 0 {
		t.Errorf("terminate reason %d", r)
	}
	c.checkClean()
}

// Wrong logons get HP's CI errors; after three, the session ends with
// Terminate reason 6 (logon failed, VT 32).
func TestHelloErrors(t *testing.T) {
	addr := startAccounts(t, "")
	c := dial(t, addr)
	c.Expect("MPE XL:")
	c.Type("BYE\r")
	c.Expect("MPE XL:")
	c.Type("LOGIN\r")
	c.Expect("EXPECTED HELLO, :JOB, :DATA, OR (CMD) AS LOGON. (CIERR 1402)\r\nMPE XL:")
	c.Type("HELLO NOBODY.PIPELINE\r")
	c.Expect("ACCT EXISTS, USER NAME DOESN'T. (CIERR 1438)\r\nMPE XL:")
	c.Type("HELLO TEST.SYS;FROB=1\r")
	c.Expect("UNKNOWN KEYWORD.")
	// The host has one account, PIPELINE.
	c.Expect("NON-EXISTENT ACCOUNT. (CIERR 1437)\r\nMPE XL:")
	c.Type("HELLO TEST\r")
	c.Expect("EXPECTED ACCOUNT NAME. (CIERR 1426)")
	c.Expect("TOO MANY FAILED ATTEMPTS, THIS DEVICE IS NOW DISCONNECTED.")
	if r := c.ExpectTerminated(); r != 6 {
		t.Errorf("terminate reason %d", r)
	}

	c = dial(t, addr)
	c.Expect("MPE XL:")
	c.Type("HELLO TEST.PIPELINE,NOGROUP\r")
	c.Expect("ACCT/USER EXIST, GROUP NAME DOESN'T. (CIERR 1436)\r\nMPE XL:")
	c.Type("HELLO 1TEST.PIPELINE\r")
	c.Expect("FIRST CHARACTER IN NAME NOT ALPHABETIC. (CIERR 1434)\r\nMPE XL:")
	c.Type("HELLO TEST.PIPELINE\r")
	for range 3 {
		c.Expect("ENTER USER (TEST) PASSWORD:")
		c.Type("wrong\r")
	}
	c.Expect("INCORRECT PASSWORD. (CIERR 1441)")
	c.Expect("TOO MANY FAILED ATTEMPTS, THIS DEVICE IS NOW DISCONNECTED.")
	if r := c.ExpectTerminated(); r != 6 {
		t.Errorf("terminate reason %d", r)
	}

	// Another user's password does not open an account.
	c = dial(t, addr)
	c.Expect("MPE XL:")
	c.Type("HELLO TEST/pipemgr.PIPELINE\r")
	c.Expect("INCORRECT PASSWORD. (CIERR 1441)\r\nMPE XL:")
	c.Type("HELLO MANAGER/.PIPELINE\r")
	c.Expect("EXPECTED USER PASSWORD. (CIERR 1425)\r\nMPE XL:")
	c.checkClean()
}

// An account without a password is asked no user password (MPE asks
// only for the passwords that are set), and one given in the command is
// not checked; the logon's identity reaches any emulation as session
// facts, ;TERM= included.
func TestHelloNoPasswordAndFacts(t *testing.T) {
	c := dial(t, startAccounts(t, ""))
	c.Expect("MPE XL:")
	c.Type("HELLO GUEST.PIPELINE;TERM=10\r")
	c.Expect("GUEST@pipelette:/$ ")
	c.Type("info\r")
	c.Expect("mpe.account")
	c.Expect("PIPELINE")
	c.Expect("mpe.term")
	c.Expect("10")
	c.Expect("mpe.user")
	c.Expect("GUEST")
	c.checkClean()
}

// A password given in HELLO to an account without one is not checked;
// an account with one is still asked for it.
func TestHelloNoPasswordGiven(t *testing.T) {
	addr := startAccounts(t, "")
	c := dial(t, addr)
	c.Expect("MPE XL:")
	c.Type("HELLO GUEST/ANYTHING.PIPELINE\r")
	c.Expect("GUEST@pipelette:/$ ")
	c.checkClean()
	d := dial(t, addr)
	d.Expect("MPE XL:")
	d.Type("HELLO MANAGER.PIPELINE\r")
	d.Expect("ENTER USER (MANAGER) PASSWORD:")
	d.checkClean()
}
