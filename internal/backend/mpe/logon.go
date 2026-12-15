package mpe

import (
	"github.com/nebuloss/pipelette/internal/mpe"
)

// The logon belongs to the host, not to the interpreter: on NS/VT the
// protocol runs MPE's (internal/mpe), and the session's identity comes
// from it. On a protocol that signs in its own way (telnet's login
// prompt, SSH, raw TCP), the identity is made from the account's name
// (mpe.ForName).

// lineRead is how the CI reads a command line.
var lineRead = mpe.LineRead

func isAlpha(c byte) bool { return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') }
func isDigit(c byte) bool { return c >= '0' && c <= '9' }
