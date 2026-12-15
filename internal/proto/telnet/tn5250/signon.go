package tn5250

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"

	"github.com/nebuloss/pipelette/internal/auth"
	"github.com/nebuloss/pipelette/internal/proto/telnet"
)

// Automatic sign-on, RFC 4777 section 5. The server asks again through
// NEW-ENVIRON, its random seed inside the name it asks for:
//
//	SEND USERVAR "IBMRSEED"<8 bytes> USERVAR "IBMSUBSPW" USERVAR VAR
//
// and the client answers USER, IBMRSEED (its own seed: empty or zeros
// for a plain-text password) and IBMSUBSPW (the password, or its DES,
// SHA-1 or PBKDF2 substitute, pwsub.go).
//
// pipelette keeps only PBKDF2-SHA-256 hashes of passwords
// (internal/secret), and every substitute is computed from the clear
// password, so a substitute cannot be checked against an account: the
// plain-text form is checked like a typed password; a substitute signs
// on only to an account without a password (any password accepted), and to another
// account answers I906 (automatic sign-on not allowed, sign-on display
// follows). Both seeds and the substitute are session facts, for a
// tester to check what the client computed.

// NEW-ENVIRON type codes (RFC 1572).
const (
	envVar     byte = 0
	envUserVar byte = 3
)

// envWait bounds the wait for the client's answer to the seed.
const envWait = 3 * time.Second

// Startup Response Record codes (RFC 4777 10.4).
const (
	codeStarted    = "I902" // session started
	codeNotAllowed = "I906" // automatic sign-on not allowed, sign-on display follows
	// codeRefused: "userid not found, password not correct" (the bis
	// draft's wording; RFC 4777's 0002, user unknown, is deprecated
	// there, so an unknown user also gets 0004).
	codeRefused = "0004"
)

// systemName is the system name of the Startup Response Record.
const systemName = "PIPELETT"

// NewSeed is a server seed: 8 bytes from crypto/rand, none of them a
// NEW-ENVIRON type code (VAR, VALUE, ESC, USERVAR: 0 to 3), since the
// seed travels unquoted inside a variable name (RFC 4777's traces).
func NewSeed() []byte {
	seed := make([]byte, 8)
	rand.Read(seed)
	for i := range seed {
		for seed[i] <= 3 {
			rand.Read(seed[i : i+1])
		}
	}
	return seed
}

// SeedRequest is the list after SEND asking for the sign-on variables.
func SeedRequest(seed []byte) []byte {
	b := append([]byte{envUserVar}, "IBMRSEED"...)
	b = append(b, seed...)
	b = append(append(b, envUserVar), "IBMSUBSPW"...)
	// USERVAR VAR: every variable, as in RFC 4777's section 5 traces.
	return append(b, envUserVar, envVar)
}

// StartupResponse is RFC 4777 section 10's Startup Response Record:
// the pass-through header, the response code, the system and device
// names in EBCDIC, the rest zero (73 bytes). A code starting with I is
// a success.
func StartupResponse(code, system, device string) []byte {
	b := []byte{0x00, 0x49, 0x12, 0xA0, 0x90, 0x00, 0x05, 0x60, 0x06, 0x00, 0x20, 0xC0, 0x00, 0x3D, 0x00, 0x00}
	if !strings.HasPrefix(code, "I") {
		b[10], b[11] = 0x82, 0x00
	}
	for _, f := range []struct {
		s string
		n int
	}{{code, 4}, {system, 8}, {device, 10}} {
		s := f.s
		if len(s) > f.n {
			s = s[:f.n]
		}
		b = append(b, ebcdicPadded(s, f.n)...)
	}
	return append(b, make([]byte, 0x49-len(b))...)
}

// askSeed sends the server seed (when the client agreed to NEW-ENVIRON)
// and waits for the answer.
func (a *app) askSeed(ctx context.Context) {
	a.c.Lock()
	on := a.c.Enabled(telnet.Him, telnet.OptNewEnviron)
	a.c.Unlock()
	if !on {
		return
	}
	seed := NewSeed()
	a.s.SetFact("tn5250.auto-signon.server-seed", strings.ToUpper(hex.EncodeToString(seed)))
	if !a.c.AskEnv(ctx, SeedRequest(seed), envWait) {
		a.log.Info("The 5250 client did not answer the sign-on seed request")
	}
}

// autoSignOn tries the sign-on the client sent. requested is false when
// it sent no IBMSUBSPW; code is the Startup Response Record's; message,
// when it failed, goes on the sign-on display.
func (a *app) autoSignOn() (requested bool, code, message string) {
	a.c.Lock()
	pw, ok := a.c.EnvRaw("IBMSUBSPW")
	cseed, _ := a.c.EnvRaw("IBMRSEED")
	a.c.Unlock()
	if !ok || pw == "" {
		return false, codeStarted, ""
	}
	name := strings.TrimSpace(a.s.Env()["USER"])
	form := PasswordForm([]byte(cseed), []byte(pw))
	a.s.SetFact("tn5250.auto-signon.user", name)
	a.s.SetFact("tn5250.auto-signon.form", orUnknown(form))
	if form != FormPlain {
		a.s.SetFact("tn5250.auto-signon.client-seed", strings.ToUpper(hex.EncodeToString([]byte(cseed))))
		a.s.SetFact("tn5250.auto-signon.substitute", strings.ToUpper(hex.EncodeToString([]byte(pw))))
	}
	done := func(code, check string) (bool, string, string) {
		a.s.SetFact("tn5250.auto-signon", code)
		a.s.SetFact("tn5250.auto-signon.check", check)
		a.log.Info("Automatic 5250 sign-on", "user", name, "form", orUnknown(form), "code", code, "check", check)
		switch code {
		case codeStarted:
			return true, code, ""
		case codeNotAllowed:
			return true, code, msg("auto-not-allowed", "form", form)
		}
		return true, code, msg("auto-refused", "code", code)
	}
	if name == "" || form == "" || a.env.Users == nil {
		return done(codeRefused, "refused")
	}
	// IBM i names are upper case; the accounts here need not be.
	names := []string{name, strings.ToLower(name)}
	if form == FormPlain {
		for _, n := range names {
			if u, ok := a.env.Users.Password(n, pw); ok {
				a.signedOn(u)
				if u.Open() {
					return done(codeStarted, "no password")
				}
				return done(codeStarted, "password")
			}
		}
		return done(codeRefused, "refused")
	}
	for _, n := range names {
		u, ok := a.env.Users.Lookup(n)
		switch {
		case !ok:
		case u.Open():
			a.signedOn(u)
			return done(codeStarted, "no password")
		case u.HasPassword():
			return done(codeNotAllowed, "not checkable")
		}
	}
	return done(codeRefused, "refused")
}

func orUnknown(form string) string {
	if form == "" {
		return "unknown"
	}
	return form
}

func (a *app) signedOn(u auth.User) {
	a.user = u.Name
	a.s.SetUser(u.Name)
}

// startup sends the Startup Response Record when the client asked for
// it (IBMSENDCONFREC=YES).
func (a *app) startup(code string) error {
	env := a.s.Env()
	if !strings.EqualFold(strings.TrimSpace(env["IBMSENDCONFREC"]), "YES") {
		return nil
	}
	dev := strings.ToUpper(strings.TrimSpace(env["DEVNAME"]))
	if dev == "" {
		dev = "QPADEV0001"
	}
	a.s.SetFact("tn5250.startup-response", code)
	return a.c.WriteRecord(StartupResponse(code, systemName, dev))
}
