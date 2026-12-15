package hpvt_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/plugintest"
	"github.com/nebuloss/pipelette/internal/secret"
)

// The host's logon (internal/mpe), over NS/VT: "MPE XL:", HELLO in its
// forms, the password prompts read with the terminal's echo off, HP's
// CI errors, three failed HELLOs ending the session.

// startAccounts runs an NS/VT server landing in backend with the test
// accounts and these: MANAGER.SYS (password "sysmgr", account password
// "sysacct", home group BIG) and MANAGER.PIPELINE (password "pipemgr").
func startAccounts(t *testing.T, backend string) string {
	t.Helper()
	hash := func(p string) string {
		h, err := secret.HashIterations(p, 10)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	attrs, _ := json.Marshal(map[string]string{"home_group": "BIG", "account_password": hash("sysacct")})
	return plugintest.StartWith(t, func(as []model.Account) []model.Account {
		return append(as,
			model.Account{Name: "MANAGER.SYS", Password: hash("sysmgr"), Attrs: attrs},
			model.Account{Name: "MANAGER.PIPELINE", Password: hash("pipemgr")})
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
// passwords in the command, a logon group, ;TERM=; and HELLO in the
// session logging on again.
func TestHelloForms(t *testing.T) {
	c := dial(t, startAccounts(t, "mpe"))
	c.Expect("MPE XL:")
	c.Type(":hello test.pipeline\r")
	c.Expect("ENTER USER (TEST) PASSWORD:")
	c.Type(plugintest.Password + "\r")
	c.Expect("HP3000 Release:")
	c.Expect("\r\n:")
	c.command("SHOWME", "USER: #S", ",TEST.PIPELINE,PUB", "(NOT IN BREAK)")
	c.command("ECHO !HPUSER.!HPACCOUNT,!HPGROUP,!HPHGROUP", "TEST.PIPELINE,PUB,PUB")

	// The other users: two MANAGERs, of two accounts.
	c.Type("HELLO MANAGER.PIPELINE\r")
	c.Expect("CPU=")
	c.Expect("ENTER USER (MANAGER) PASSWORD:")
	c.Type("pipemgr\r")
	c.Expect("\r\n:")
	c.command("SHOWJOB", "MANAGER.PIPELINE")

	// Every password in the command; a session name, the logon group
	// and the terminal type.
	c.Type("HELLO JOB1,MANAGER/sysmgr.SYS/sysacct,READONLY;TERM=10\r")
	c.Expect("CPU=")
	c.Expect("HP3000 Release:")
	c.Expect("\r\n:")
	c.command("SHOWME", ",MANAGER.SYS,READONLY")
	c.command("ECHO !HPJOBNAME !HPGROUP !HPHGROUP", "JOB1 READONLY BIG")
	c.command("SHOWJOB", "JOB1,MANAGER.SYS")
	c.command("LISTF ,1", "ACCOUNT=  SYS      GROUP=  READONLY", "LOCKED")
	c.Type("BYE\r")
	c.Expect("CPU=")
	if r := c.ExpectTerminated(); r != 0 {
		t.Errorf("terminate reason %d", r)
	}
	c.checkClean()
}

// The account password first, then the user's, each three tries, echo
// off: as the manuals word them.
func TestHelloPasswordPrompts(t *testing.T) {
	c := dial(t, startAccounts(t, "mpe"))
	c.Expect("MPE XL:")
	c.Type("HELLO MANAGER.SYS\r")
	c.Expect("HELLO MANAGER.SYS\r\nENTER ACCOUNT (SYS) PASSWORD:")
	if r := parseRead(c.waitRead(1)); r.flags != 0xa000 || r.count != 80 {
		t.Errorf("account password read %+v", r)
	}
	if echo, _, _, _ := c.driver(); echo != 1 {
		t.Errorf("account password read with echo %d", echo)
	}
	c.Type("sysacct\r")
	got := c.Expect("ENTER USER (MANAGER) PASSWORD:")
	if strings.Contains(got, "sysacct") {
		t.Errorf("account password echoed: %q", got)
	}
	c.Type("wrong\r")
	c.Expect("ENTER USER (MANAGER) PASSWORD:")
	c.Type("sysmgr\r")
	c.Expect("HP3000 Release:")
	c.Expect("\r\n:")
	c.command("ECHO !HPGROUP", "BIG")

	// A wrong account password, three times: CIERR 1441, MPE XL: again.
	c.Type("HELLO MANAGER.SYS\r")
	for range 3 {
		c.Expect("ENTER ACCOUNT (SYS) PASSWORD:")
		c.Type("sysmgr\r")
	}
	c.Expect("INCORRECT PASSWORD. (CIERR 1441)\r\nMPE XL:")
	// The user password given in the command, the account's asked.
	c.Type("HELLO MANAGER/sysmgr.SYS\r")
	c.Expect("ENTER ACCOUNT (SYS) PASSWORD:")
	c.Type("sysacct\r")
	c.Expect("HP3000 Release:")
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
	c.Type("HELLO TEST.OTHER;FROB=1\r")
	c.Expect("UNKNOWN KEYWORD.")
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
	c.Type("HELLO MANAGER/pipemgr.SYS/sysacct\r")
	c.Expect("INCORRECT PASSWORD. (CIERR 1441)\r\nMPE XL:")
	c.Type("HELLO MANAGER/.SYS\r")
	c.Expect("EXPECTED USER PASSWORD. (CIERR 1425)\r\nMPE XL:")
	c.checkClean()
}

// An open (guest) account is asked no user password; the logon's
// identity reaches any emulation as session facts, ;TERM= included.
func TestHelloGuestAndFacts(t *testing.T) {
	c := dial(t, startAccounts(t, ""))
	c.Expect("MPE XL:")
	c.Type("HELLO GUEST.PIPELINE;TERM=10\r")
	c.Expect("GUEST.PIPELINE@pipelette:/$ ")
	c.Type("info\r")
	c.Expect("mpe.account")
	c.Expect("PIPELINE")
	c.Expect("mpe.term")
	c.Expect("10")
	c.Expect("mpe.user")
	c.Expect("GUEST")
	c.checkClean()
}
