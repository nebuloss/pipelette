// Package tn5250 serves IBM 5250 terminals (IBM i, AS/400 displays) over
// telnet: RFC 1205 (terminal type IBM-5555-C01, IBM-3477-FC..., BINARY
// and EOR, records with a GDS header), with the RFC 2877 and RFC 4777
// environment (DEVNAME, KBDTYPE, CODEPAGE... through NEW-ENVIRON) shown.
// A display gets RFC 4777's automatic sign-on, then is a form terminal
// (form.Terminal) running the forms application (backend/forms: the
// sign-on display when automatic sign-on did not sign the user on, test
// displays).
//
// The 5250 data stream is IBM SA21-9247; text is EBCDIC code page 037.
package tn5250

import (
	"context"
	"fmt"
	"github.com/nebuloss/pipelette/internal/ibm/ebcdic"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nebuloss/pipelette/internal/auth"
	"github.com/nebuloss/pipelette/internal/form"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/proto/telnet"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/term"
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

// formsApp is the application a 5250 display runs (backend/forms,
// registered with form.RegisterApp).
const formsApp = "forms"

type app struct {
	c          *telnet.Conn
	s          *session.Session
	env        plugin.Env
	log        *slog.Logger
	ttype      string
	rows, cols int
	device     string       // from the query reply
	user       string       // signed on before the application (automatic sign-on)
	fields     []field      // the input fields of the screen shown
	page       *ebcdic.Page // the host's code page (option code_page)
}

func serve(ctx context.Context, c *telnet.Conn, env plugin.Env, o telnet.BlockOptions) error {
	if s := c.Session(); isPrinter(s.RequestedTerm(), s.Env()) {
		return servePrinter(ctx, c, o) // printer.go
	}
	login, user := o.Login, o.Account
	a := &app{c: c, s: c.Session(), env: env, log: c.Log(), ttype: strings.ToUpper(c.Session().RequestedTerm()), rows: 24, cols: 80, page: o.Page}
	if a.page == nil {
		a.page = ebcdic.MustLookup("")
	}
	a.s.SetFact("tn5250.code-page", a.page.Name)
	if b := entry(a.ttype).Block; b != nil {
		a.rows, a.cols = b.Alternate()
	}
	c.StartRecords()
	if !c.RequestRecords(ctx, 5*time.Second) {
		a.log.Warn("The 5250 client did not agree to BINARY and END-OF-RECORD; closing", "term", a.ttype)
		return fmt.Errorf("tn5250: BINARY and EOR refused")
	}
	a.s.SetSize(session.Size{Cols: a.cols, Rows: a.rows})
	a.s.SetFact("tn5250.screen", fmt.Sprintf("%dx%d", a.rows, a.cols))
	signedIn, admin := auth.SignedIn(a.s.Remote())
	ask := login && !admin
	if ask {
		// RFC 4777 5: the seed for automatic sign-on.
		a.askSeed(ctx)
	}
	env5250 := a.ibmEnv()
	if len(env5250) > 0 {
		a.log.Info("Received the 5250 environment", "vars", strings.Join(env5250, " "))
	}
	code, message := codeStarted, ""
	switch {
	case !login:
		a.user = user
		a.s.SetUser(user)
	case admin:
		a.user = signedIn
		a.s.SetUser(signedIn)
	default:
		_, code, message = a.autoSignOn()
	}
	if err := a.startup(code); err != nil {
		return err
	}
	a.query(ctx)
	// RFC 4777: USER from NEW-ENVIRON fills the sign-on display's field.
	return form.Run(ctx, formsApp, a, form.Session{S: a.s, Users: a.env.Users, User: a.user, SignOn: ask,
		UserHint: strings.ToUpper(a.s.Env()["USER"]), Message: message, Log: a.log})
}

func (a *app) send(op byte, data []byte) error { return a.c.WriteRecord(Record(op, 0, data)) }

// read returns the next inbound record's header and data.
func (a *app) read(ctx context.Context) (Header, []byte, error) {
	for {
		rec, err := a.c.ReadRecord(ctx)
		if err != nil {
			return Header{}, nil, err
		}
		h, d, err := Unwrap(rec)
		if err != nil {
			a.log.Info("Received a malformed 5250 record", "err", err, "bytes", fmt.Sprintf("% x", rec))
			continue
		}
		return h, d, nil
	}
}

// query asks for the 5250 Query reply: the device the client emulates.
func (a *app) query(ctx context.Context) {
	if err := a.send(OpPutGet, Query()); err != nil {
		return
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		rec, ok, err := a.c.ReadRecordTimeout(ctx, time.Until(deadline))
		if err != nil || !ok {
			a.log.Info("The 5250 terminal did not answer the query", "term", a.ttype)
			return
		}
		_, d, err := Unwrap(rec)
		if err != nil {
			continue
		}
		if in, err := ParseInputIn(d, a.page); err == nil && in.AID == AIDQuery {
			a.device = strings.TrimSpace(in.Device + "-" + in.Model)
			a.log.Info("Received the 5250 query reply", "device", a.device)
			a.s.SetFact("tn5250.query-device", a.device)
			return
		}
	}
}

// ibmEnv lists the RFC 2877/4777 variables the client sent.
func (a *app) ibmEnv() []string {
	var out []string
	for k, v := range a.s.Env() {
		switch {
		case k == "DEVNAME", k == "KBDTYPE", k == "CODEPAGE", k == "CHARSET", strings.HasPrefix(k, "IBM"):
			out = append(out, k+"="+v)
		}
	}
	sort.Strings(out)
	return out
}

// The form terminal (form.Terminal): the forms application's screens
// as Put/Get records, keys and fields read back.

// aidKeys are the AIDs as form keys.
var aidKeys = func() map[byte]form.Key {
	m := map[byte]form.Key{AIDEnter: form.Enter, 0xBD: form.Clear, 0xF3: form.Help, 0xF4: form.RollDown,
		0xF5: form.RollUp, 0xF6: form.Print, 0xF8: form.RecordBackspace}
	for i := 0; i < 12; i++ {
		m[0x31+byte(i)] = form.PF(i + 1)
		m[0xB1+byte(i)] = form.PF(i + 13)
	}
	return m
}()

// labels name the keys as a 5250 keyboard does: F3, Enter, Roll Up.
var labels = func() map[form.Key]string {
	m := map[form.Key]string{form.Attn: msg("attention"), form.SysReq: msg("sysreq")}
	for aid, k := range aidKeys {
		m[k] = AIDName(aid)
	}
	return m
}()

// Caps implements form.Terminal.
func (a *app) Caps() form.Caps {
	return form.Caps{Family: "5250", Name: "5250", Rows: a.rows, Cols: a.cols, Color: true, Highlight: true, Labels: labels}
}

// Show implements form.Terminal.
func (a *app) Show(s *form.Screen) error {
	d, fields := render(s, a.rows, a.cols, a.page)
	a.fields = fields
	return a.send(OpPutGet, d)
}

// Read implements form.Terminal: an AID, or Attention / System Request
// (header flags with no data).
func (a *app) Read(ctx context.Context) (form.Reply, error) {
	for {
		h, d, err := a.read(ctx)
		if err != nil {
			return form.Reply{}, err
		}
		flags := map[string]string{"FLAGS": fmt.Sprintf("%02X", h.Flags)}
		switch {
		case h.Flags&FlagATN != 0:
			return form.Reply{Key: form.Attn, Cursor: form.NoPos, Raw: labels[form.Attn], Data: d, Extra: flags}, nil
		case h.Flags&FlagSRQ != 0:
			return form.Reply{Key: form.SysReq, Cursor: form.NoPos, Raw: labels[form.SysReq], Data: d, Extra: flags}, nil
		case len(d) == 0:
			continue
		}
		in, err := ParseInputIn(d, a.page)
		if err != nil {
			a.log.Info("Received a malformed 5250 input", "err", err, "bytes", fmt.Sprintf("% x", d))
		}
		if in.AID == AIDQuery {
			continue
		}
		k, ok := aidKeys[in.AID]
		if !ok {
			k = form.Other
		}
		flags["AIDHEX"] = fmt.Sprintf("%02X", in.AID)
		return form.Reply{Key: k, Cursor: form.Pos{Row: in.Row, Col: in.Col}, Fields: values(in, a.fields),
			Raw: AIDName(in.AID), Data: d, Extra: flags}, nil
	}
}

func orNone(s string) string {
	if s == "" {
		return msg("none")
	}
	return s
}

func cut(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// Facts implements form.Terminal: what the 5250 displays show (their
// own lines, so no labels).
func (a *app) Facts() []form.Fact {
	env := a.s.Env()
	query := a.device
	if query == "" {
		query = msg("unknown")
	}
	f := []form.Fact{
		{Var: "TTYPE", Value: a.ttype},
		{Var: "SIZE", Value: msg("size", "rows", strconv.Itoa(a.rows), "cols", strconv.Itoa(a.cols))},
		{Var: "DEVNAME", Value: orNone(env["DEVNAME"])},
		{Var: "QUERY", Value: query},
	}
	for _, k := range []string{"KBDTYPE", "CODEPAGE", "CHARSET"} {
		f = append(f, form.Fact{Var: k, Value: orNone(env[k])})
	}
	all := a.ibmEnv()
	if len(all) == 0 {
		all = []string{msg("none")}
	}
	for i := 0; i < 6 && i < len(all); i++ {
		f = append(f, form.Fact{Var: "E" + strconv.Itoa(i+1), Value: cut(all[i], 70)})
	}
	return f
}
