// Package mpe is what an HP 3000 host knows of its users, as MPE/iX
// has it: the accounting structure (a user of an account, a home group,
// passwords), the logon dialog ("MPE XL:", HELLO and the password
// prompts) and the session's identity once logged on.
//
// It is a helper library (docs/ARCHITECTURE.md): the NS/VT host runs
// the logon, and the MPE command interpreter reads the identity, on any
// protocol. It knows nothing of who uses it.
//
// Sources: HP's MPE/iX Commands Reference Manual (32650-90003, HELLO),
// Error Messages Manual Volume I (32650-90066, CI errors), Using Your
// System (the password prompts), the Manager's Guide to MPE/iX Security
// (32650-90473: account, user and group passwords) and Communicator
// 3000/XL Release 3.0 (the prompts naming the account or user).
package mpe

import (
	"embed"
	"strconv"

	"github.com/nebuloss/pipelette/internal/catalog"
)

//go:embed res/text/*.txt
var textFS embed.FS

// text is every user-visible text (res/text, internal/catalog).
var text = catalog.MustLoad(textFS, "res/text/*.txt")

func msg(key string, args ...string) string { return text.Msg(key, args...) }

// Error is a CI error or warning as MPE prints it: "INCORRECT PASSWORD.
// (CIERR 1441)". The texts are the Error Messages manual's.
type Error struct {
	N    int
	Warn bool
}

// Err is CIERR n; Warning is CIWARN n.
func Err(n int) *Error     { return &Error{N: n} }
func Warning(n int) *Error { return &Error{N: n, Warn: true} }

func (e *Error) key() string {
	if e.Warn {
		return "ciwarn." + strconv.Itoa(e.N)
	}
	return "cierr." + strconv.Itoa(e.N)
}

// Text is the message without its number.
func (e *Error) Text() string { return msg(e.key()) }

func (e *Error) Error() string {
	f := "err.format"
	if e.Warn {
		f = "warn.format"
	}
	return msg(f, "text", e.Text(), "n", strconv.Itoa(e.N))
}

// Known reports whether this package has the text of CIERR (or CIWARN)
// n: HELP CIERR n asks.
func Known(n int, warn bool) bool { return text.Has((&Error{N: n, Warn: warn}).key()) }
