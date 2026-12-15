package mpe

import (
	"strconv"
	"strings"

	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/termio"
)

// ciError is a CI error or warning as MPE prints it: "UNKNOWN COMMAND
// NAME. (CIERR 975)". The texts are the Error Messages manual's
// (32650-90066), in res/text/errors.txt as cierr.N and ciwarn.N.
type ciError struct {
	n    int
	warn bool
	args []string // name, value pairs for the text's {name}
}

func ciErr(n int, args ...string) *ciError  { return &ciError{n: n, args: args} }
func ciWarn(n int, args ...string) *ciError { return &ciError{n: n, warn: true, args: args} }

// key is the error's catalog key.
func (e *ciError) key() string {
	if e.warn {
		return "ciwarn." + strconv.Itoa(e.n)
	}
	return "cierr." + strconv.Itoa(e.n)
}

// Text is the message without its number.
func (e *ciError) Text() string { return msg(e.key(), e.args...) }

func (e *ciError) Error() string {
	f := "err.format"
	if e.warn {
		f = "warn.format"
	}
	return msg(f, "text", e.Text(), "n", strconv.Itoa(e.n))
}

// writer writes records to the terminal.
type writer struct{ s *session.Session }

// line writes text, one record per line, single spaced.
func (w writer) line(text string) error {
	for _, l := range strings.Split(text, "\n") {
		if err := w.s.WriteRecord([]byte(l), termio.Single); err != nil {
			return err
		}
	}
	return nil
}

// prompt writes p and leaves the cursor after it (carriage control
// %320, as the CI writes its prompts).
func (w writer) prompt(p string) error { return w.s.WriteRecord([]byte(p), termio.Prompt) }

// err writes an error or warning.
func (w writer) err(e error) error { return w.line(e.Error()) }
