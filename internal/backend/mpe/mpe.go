// Package mpe is an HP 3000 MPE/iX-style command interpreter: the
// "MPE XL:" logon with HELLO, the ":" prompt, a few CI commands over the
// session's files, the CI's variables and its error messages, BYE; and
// two test programs, TESTCC and TESTREAD, that exercise a terminal's
// record I/O (carriage control, timed, echo-off, binary, terminated and
// counted reads). CONFORMANCE.md lists what follows the manuals.
//
// It reads and writes records (session.ReadRecord, WriteRecord): over
// NS/VT the terminal edits each line itself, as on a real HP 3000; over
// telnet or SSH the server does (termio.Stream). As a plugin.Greeter it
// runs the logon itself on protocols without authentication of their
// own.
package mpe

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"

	"github.com/nebuloss/pipelette/internal/auth"
	"github.com/nebuloss/pipelette/internal/catalog"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/session"
)

// Options are "backend_options".
type Options struct {
	// Account is the MPE account every pipelette user belongs to
	// (default DefaultAccount).
	Account string `json:"account,omitempty"`
	// Group is the users' home group (default "PUB"): the session's
	// root directory. The other groups are its top-level directories.
	Group string `json:"group,omitempty"`
}

// Defaults.
const (
	DefaultAccount = "PIPELINE"
	DefaultGroup   = "PUB"
)

//go:embed res/options.json
var optionsJSON []byte

//go:embed res/text/*.txt
var textFS embed.FS

// text is every user-visible text (res/text, internal/catalog).
var text = catalog.MustLoad(textFS, "res/text/*.txt")

// msg is a message of the catalog.
func msg(key string, args ...string) string { return text.Msg(key, args...) }

func init() {
	plugin.Backends.Register(plugin.Info{
		Name:      "mpe",
		Summary:   "HP 3000 MPE/iX-style command interpreter: HELLO, the colon prompt, record I/O tests",
		Reference: "HP's MPE/iX Commands Reference (32650-90003), Intrinsics (32650-90028) and Error Messages (32650-90066) manuals; see CONFORMANCE.md",
		Maturity:  plugin.Experimental,
		Options:   plugin.MustFields(optionsJSON),
		Landing: &plugin.Landing{
			Title:    "MPE/iX command interpreter",
			Phrase:   "the MPE interpreter",
			Group:    plugin.GroupShell,
			Emulates: "HP 3000 MPE/iX",
			Device:   plugin.DeviceRecord,
			Logon:    "MPE HELLO",
			Terms:    []string{"hp2392"},
		},
	}, New)
}

// New builds the backend from its options.
func New(raw json.RawMessage) (plugin.Backend, error) {
	o := Options{}
	if err := plugin.DecodeOptions(raw, &o); err != nil {
		return nil, err
	}
	if o.Account == "" {
		o.Account = DefaultAccount
	}
	if o.Group == "" {
		o.Group = DefaultGroup
	}
	o.Account, o.Group = strings.ToUpper(o.Account), strings.ToUpper(o.Group)
	for _, n := range []string{o.Account, o.Group} {
		if err := checkName(n); err != nil {
			return nil, errors.New(n + ": " + err.Error())
		}
	}
	return &Backend{o: o}, nil
}

// Backend is the MPE interpreter.
type Backend struct{ o Options }

// greeted keeps the accounts of the sessions this backend logged on, so
// HELLO typed in a session can log on again (Run gets no accounts).
var greeted sync.Map // *session.Session → *auth.Users

// Run is the session: the banner, then the CI until BYE.
func (b *Backend) Run(ctx context.Context, s *session.Session) error {
	defer greeted.Delete(s)
	id := identityOf(s, b.o)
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
		users, _ := greeted.Load(s)
		u, _ := users.(*auth.Users)
		if id, err = b.logon(ctx, s, u, c.hello); err != nil {
			return err
		}
	}
}
