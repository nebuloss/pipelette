// Package tn5250 is the wire of IBM 5250 terminals (IBM i, AS/400
// displays and printers) over telnet: RFC 1205 (terminal type
// IBM-5555-C01, IBM-3477-FC..., BINARY and EOR), with the RFC 2877 and
// RFC 4777 environment (DEVNAME, KBDTYPE, CODEPAGE... through
// NEW-ENVIRON). A display gets RFC 4777's automatic sign-on and Startup
// Response Record here, then its session gets a record channel and runs
// its backend through telnet.ServeBlock; its device, the 5250 data
// stream, is form/ibm5250, which form.Open binds to the channel. A 5250
// printer session (RFC 2877, RFC 4777) gets a test job in SCS from here.
package tn5250

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/nebuloss/pipelette/internal/auth"
	"github.com/nebuloss/pipelette/internal/form/ibm5250"
	"github.com/nebuloss/pipelette/internal/ibm/ebcdic"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/proto/telnet"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/term"
	"github.com/nebuloss/pipelette/internal/termio"
)

func init() {
	telnet.RegisterBlockMode(plugin.Info{
		Name:    "tn5250",
		Summary: "IBM 5250 displays (IBM-5555, 3477, 3180... types): sign-on, automatic sign-on, test panels; 5250 printers (IBM-3812-1, 5553-B01): a test job in SCS",
		Specs: []plugin.Spec{
			{ID: "RFC 1205", Title: "5250 Telnet Interface"},
			{ID: "RFC 2877", Title: "5250 Telnet Enhancements"},
			{ID: "RFC 4777", Title: "IBM's iSeries Telnet Enhancements"},
			{ID: "SC30-3533", Title: "IBM 5250 Functions Reference"},
		},
		Maturity: plugin.Experimental,
	}, telnet.BlockMode{Match: match, Serve: serve})
}

// entry is a terminal type's entry in term.Profiles, found by its exact
// name only.
func entry(t string) term.Device {
	p, exact := term.Lookup(t)
	if p == nil || !exact {
		return term.Device{}
	}
	return p.Device()
}

// isDisplay: a 5250 display's terminal type (RFC 1205, RFC 2877, RFC
// 4777).
func isDisplay(t string) bool { return entry(t).Display(plugin.Block5250) }

func match(c *telnet.Conn) bool {
	s := c.Session()
	return isDisplay(s.RequestedTerm()) || isPrinter(s.RequestedTerm(), s.Env())
}

// app is a 5250 display connection's wire part; wire is its record
// channel.
type app struct {
	c     *telnet.Conn
	s     *session.Session
	env   plugin.Env
	log   *slog.Logger
	ttype string
	user  string       // signed on by automatic sign-on
	page  *ebcdic.Page // the host's code page (option code_page)
}

func serve(ctx context.Context, c *telnet.Conn, env plugin.Env, o telnet.BlockOptions) error {
	if s := c.Session(); isPrinter(s.RequestedTerm(), s.Env()) {
		return servePrinter(ctx, c, o) // printer.go
	}
	a := &app{c: c, s: c.Session(), env: env, log: c.Log(), ttype: strings.ToUpper(c.Session().RequestedTerm()), page: o.Page}
	if a.page == nil {
		a.page = ebcdic.MustLookup("")
	}
	c.StartRecords()
	if !c.RequestRecords(ctx, 5*time.Second) {
		a.log.Warn("The 5250 client did not agree to BINARY and END-OF-RECORD; closing", "term", a.ttype)
		return fmt.Errorf("tn5250: BINARY and EOR refused")
	}
	_, admin := auth.SignedIn(a.s.Remote())
	ask := o.Login && !admin
	if ask {
		// RFC 4777 5: the seed for automatic sign-on.
		a.askSeed(ctx)
	}
	if env5250 := ibm5250.IBMEnv(a.s.Env()); len(env5250) > 0 {
		a.log.Info("Received the 5250 environment", "vars", strings.Join(env5250, " "))
	}
	code, message := codeStarted, ""
	if ask {
		_, code, message = a.autoSignOn()
	}
	if err := a.startup(code); err != nil {
		return err
	}
	// RFC 4777: USER from NEW-ENVIRON fills the sign-on display's field.
	return c.ServeBlock(ctx, env, o, wire{a}, telnet.BlockSignOn{User: a.user,
		Hint: strings.ToUpper(a.s.Env()["USER"]), Message: message})
}

// wire is the display's record channel (termio.Channel): the records
// as they are, each with its GDS header (RFC 1205), which is the
// device's.
type wire struct{ a *app }

func (w wire) ReadRecord(ctx context.Context) ([]byte, error) { return w.a.c.ReadRecord(ctx) }
func (w wire) WriteRecord(rec []byte) error                   { return w.a.c.WriteRecord(rec) }

// Wire implements termio.Channel: the terminal type and the listener's
// code page.
func (w wire) Wire() termio.Wire {
	return termio.Wire{Type: w.a.ttype, Settings: map[string]string{"code_page": w.a.page.Name}}
}
