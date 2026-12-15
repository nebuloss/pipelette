// Package mpe is an HP 3000 MPE/iX-style command interpreter: the ":"
// prompt, a few CI commands over the session's files, the CI's
// variables and its error messages, HELLO and BYE; and two test
// programs, TESTCC and TESTREAD, that exercise a terminal's record I/O
// (carriage control, timed, echo-off, binary, terminated and counted
// reads). CONFORMANCE.md lists what follows the manuals.
//
// It reads and writes records (session.ReadRecord, WriteRecord): over
// NS/VT the terminal edits each line itself, as on a real HP 3000; over
// telnet or SSH the server does (termio.Stream). The logon ("MPE XL:"
// and HELLO) and the accounting structure are the host's: the NS/VT
// protocol runs them (internal/mpe), and the interpreter reads the
// session's identity.
package mpe

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io"

	"github.com/nebuloss/pipelette/internal/catalog"
	"github.com/nebuloss/pipelette/internal/mpe"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/session"
)

//go:embed res/text/*.txt
var textFS embed.FS

// text is every user-visible text (res/text, internal/catalog).
var text = catalog.MustLoad(textFS, "res/text/*.txt")

// msg is a message of the catalog.
func msg(key string, args ...string) string { return text.Msg(key, args...) }

func init() {
	plugin.Backends.Register(plugin.Info{
		Name:      "mpe",
		Summary:   "HP 3000 MPE/iX-style command interpreter: the colon prompt, SHOWME, LISTF, record I/O tests",
		Reference: "HP's MPE/iX Commands Reference (32650-90003), Intrinsics (32650-90028) and Error Messages (32650-90066) manuals; see CONFORMANCE.md",
		Maturity:  plugin.Experimental,
		Landing: &plugin.Landing{
			Title:    "MPE/iX command interpreter",
			Phrase:   "the MPE interpreter",
			Group:    plugin.GroupShell,
			Emulates: "HP 3000 MPE/iX",
			Device:   plugin.DeviceRecord,
			Terms:    []string{"hp2392"},
		},
	}, New)
}

// New builds the backend. It has no options: the account, the user and
// the groups are the session's (internal/mpe).
func New(raw json.RawMessage) (plugin.Backend, error) {
	if err := plugin.DecodeOptions(raw, &struct{}{}); err != nil {
		return nil, err
	}
	return &Backend{}, nil
}

// Backend is the MPE interpreter.
type Backend struct{}

// Run is the session: the banner, then the CI until BYE. HELLO in the
// session logs on again when the host ran the logon (mpe.Again).
func (b *Backend) Run(ctx context.Context, s *session.Session) error {
	id, ok := mpe.FromSession(s)
	if !ok {
		id = mpe.ForName(s.User())
		id.Record(s)
	}
	for {
		c := newCI(ctx, b, s, id)
		c.banner()
		err := c.root()
		if c.hello == "" || err != nil {
			if errors.Is(err, io.EOF) || ctx.Err() != nil {
				return nil
			}
			return err
		}
		// HELLO in a session: the session ended (its BYE line is out),
		// a new one starts.
		if id, err = mpe.Again(ctx, s, c.hello); err != nil {
			return err
		}
	}
}
