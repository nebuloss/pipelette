// Package tn3270 serves IBM 3270 terminals and printers over telnet:
// TN3270 (RFC 1576: terminal type IBM-327x, BINARY and EOR) and TN3270E
// (RFC 2355: device type, LU name, functions, headed records). A display
// is a form terminal (form.Terminal) running the forms application
// (backend/forms: a sign-on panel checked against the listener's
// accounts, test panels), IND$FILE added to its command line. A 3287
// printer session gets a test page.
//
// The 3270 data stream is IBM GA23-0059; text is EBCDIC code page 037.
package tn3270

import (
	"context"
	"encoding/binary"
	"fmt"
	"github.com/nebuloss/pipelette/internal/ibm/ebcdic"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/nebuloss/pipelette/internal/auth"
	"github.com/nebuloss/pipelette/internal/form"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/proto/telnet"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/term"
	"github.com/nebuloss/pipelette/internal/vfs"
)

func init() {
	telnet.RegisterBlockMode(plugin.Info{
		Name:    "tn3270",
		Summary: "IBM 3270 terminals (IBM-327x types, TN3270E): sign-on, test panels, IND$FILE",
		Specs: []plugin.Spec{
			{ID: "RFC 1576", Title: "TN3270 Current Practices"},
			{ID: "RFC 2355", Title: "TN3270 Enhancements"},
			{ID: "GA23-0059", Title: "IBM 3270 Data Stream Programmer's Reference"},
		},
		Maturity: plugin.Experimental,
	}, telnet.BlockMode{Match: match, Serve: serve})
}

// match: TN3270E agreed, or a 3270 display's terminal type (RFC 1576;
// the 3287 printer only through TN3270E).
func match(c *telnet.Conn) bool {
	if e, ok := c.Handler(telnet.OptTN3270E).(*e3270); ok && e.agreed() {
		return true
	}
	_, ok := display(c.Session().RequestedTerm())
	return ok
}

// display is the block facts of a 3270 display's terminal type.
func display(t string) (*term.Block, bool) {
	p, exact := term.Lookup(t)
	if p == nil || !exact || !p.Device().Display(plugin.Block3270) {
		return nil, false
	}
	return p.Device().Block, true
}

// deviceType is the entry of a TN3270E device type: a 3270 display
// or printer.
func deviceType(t string) (term.Device, bool) {
	p, exact := term.Lookup(t)
	if p == nil || !exact {
		return term.Device{}, false
	}
	d := p.Device()
	return d, d.Display(plugin.Block3270) || d.Printer(plugin.Block3270)
}

// formsApp is the application a 3270 display runs (backend/forms,
// registered with form.RegisterApp).
const formsApp = "forms"

type app struct {
	c       *telnet.Conn
	s       *session.Session
	env     plugin.Env
	log     *slog.Logger
	e       *e3270 // nil: classic TN3270
	device  string
	lu      string
	qr      Caps // what the query replies said
	queried bool // the terminal answered a query
	sc      Screen
	seq     uint16
	fields  []field      // the input fields of the screen shown
	files   *vfs.FS      // IND$FILE's, made on first use
	ftMode  string       // IND$FILE: auto, dft or cut
	page    *ebcdic.Page // the host's code page (option code_page)
}

func serve(ctx context.Context, c *telnet.Conn, env plugin.Env, o telnet.BlockOptions) error {
	login, user := o.Login, o.Account
	a := &app{c: c, s: c.Session(), env: env, log: c.Log(), ftMode: o.IndFile, page: o.Page}
	if a.page == nil {
		a.page = ebcdic.MustLookup("")
	}
	a.s.SetFact("tn3270.code-page", a.page.Name)
	c.Lock()
	if e, ok := c.Handler(telnet.OptTN3270E).(*e3270); ok && e.agreed() {
		a.e, a.device, a.lu = e, e.device, e.name
	}
	c.Unlock()
	c.StartRecords()
	if a.e == nil {
		a.device = strings.ToUpper(a.s.RequestedTerm())
		// RFC 1576: BINARY and EOR both ways, or no 3270 at all.
		if !c.RequestRecords(ctx, 5*time.Second) {
			a.log.Warn("The 3270 client did not agree to BINARY and END-OF-RECORD; closing", "term", a.device)
			return fmt.Errorf("tn3270: BINARY and EOR refused")
		}
	} else {
		// TN3270E implies them; ask anyway, as clients may expect it.
		c.RequestRecords(ctx, time.Second)
	}
	a.s.SetFact("tn3270.device-type", a.device)
	if d, _ := deviceType(a.device); d.Class == plugin.ClassPrinter {
		return a.printer(ctx)
	}
	if a.sizeFromDevice() {
		a.askQuery(ctx)
	}
	a.s.SetFact("tn3270.screen", fmt.Sprintf("%dx%d", a.sc.Rows, a.sc.Cols))
	a.s.SetSize(session.Size{Cols: a.sc.Cols, Rows: a.sc.Rows})

	sess := form.Session{S: a.s, Users: env.Users, Log: a.log,
		Hooks: form.Hooks{Command: a.command, Vars: map[string]string{"INDFILE": msg("indfile-usage")}}}
	switch {
	case !login:
		sess.User = user
		a.s.SetUser(user)
	default:
		if name, ok := auth.SignedIn(a.s.Remote()); ok {
			sess.User = name
			a.s.SetUser(name)
		} else {
			sess.SignOn = true
		}
	}
	return form.Run(ctx, formsApp, a, sess)
}

// sizeFromDevice sets the screen from the terminal type's entry: the
// alternate size (Erase/Write Alternate), extended attributes on a
// colour or -E type. It reports whether the type is to be queried (-E,
// DYNAMIC).
func (a *app) sizeFromDevice() bool {
	a.sc = Screen{Rows: 24, Cols: 80, Alt: true}
	b, ok := display(a.device)
	if !ok {
		return false
	}
	a.sc.Rows, a.sc.Cols = b.Alternate()
	a.sc.Ext = b.Color || b.Extended
	return b.Extended || b.Dynamic
}

// askQuery sends Read Partition Query and reads the Query Replies.
func (a *app) askQuery(ctx context.Context) {
	if err := a.send(ReadPartitionQuery()); err != nil {
		return
	}
	for {
		rec, ok, err := a.readTimeout(ctx, 3*time.Second)
		if err != nil || !ok {
			a.log.Info("The 3270 terminal did not answer the query", "device", a.device)
			return
		}
		in, err := ParseInputIn(rec, a.page)
		if in.AID != AIDQuery {
			continue
		}
		if err != nil {
			a.log.Info("Received malformed 3270 query replies", "err", err)
		}
		a.qr, a.queried = CapsOf(in.Replies), true
		a.log.Info("Received the 3270 query replies", "replies", a.qr.String())
		a.s.SetFact("tn3270.query-replies", a.qr.String())
		if a.qr.Color || a.qr.Highlight {
			a.sc.Ext = true
		}
		if a.qr.AltRows > 0 && a.qr.AltCols > 0 {
			a.sc.Rows, a.sc.Cols = a.qr.AltRows, a.qr.AltCols
		} else if a.qr.Rows > 0 && a.qr.Cols > 0 {
			a.sc.Rows, a.sc.Cols = a.qr.Rows, a.qr.Cols
		}
		return
	}
}

// send writes a 3270 data record (with the TN3270E header in E mode).
func (a *app) send(rec []byte) error { return a.sendType(dt3270, rec) }

func (a *app) sendType(dt byte, rec []byte) error {
	if a.e != nil {
		h := []byte{dt, 0, 0, 0, 0}
		binary.BigEndian.PutUint16(h[3:], a.seq)
		a.seq++
		rec = append(h, rec...)
	}
	return a.c.WriteRecord(rec)
}

// read returns the next 3270 data record, answering or skipping the
// other TN3270E data types.
func (a *app) read(ctx context.Context) ([]byte, error) {
	for {
		rec, err := a.c.ReadRecord(ctx)
		if err != nil {
			return nil, err
		}
		if r, ok := a.unhead(rec); ok {
			return r, nil
		}
	}
}

func (a *app) readTimeout(ctx context.Context, d time.Duration) ([]byte, bool, error) {
	deadline := time.Now().Add(d)
	for {
		rec, ok, err := a.c.ReadRecordTimeout(ctx, time.Until(deadline))
		if err != nil || !ok {
			return nil, ok, err
		}
		if r, ok := a.unhead(rec); ok {
			return r, true, nil
		}
	}
}

// unhead strips the TN3270E header; false for records that are not 3270
// data (responses, SYSREQ, NVT data).
func (a *app) unhead(rec []byte) ([]byte, bool) {
	if a.e == nil {
		return rec, true
	}
	if len(rec) < 5 {
		return nil, false
	}
	switch rec[0] {
	case dt3270:
		return rec[5:], true
	case dtResp:
		a.log.Debug("Received a TN3270E response", "flag", rec[2], "seq", binary.BigEndian.Uint16(rec[3:]))
	default:
		a.log.Info("Ignored a TN3270E record", "data_type", rec[0])
	}
	return nil, false
}

// The form terminal (form.Terminal): the forms application's screens
// in the 3270 data stream, keys and fields read back.

// aidKeys are the AIDs as form keys.
var aidKeys = func() map[byte]form.Key {
	m := map[byte]form.Key{AIDEnter: form.Enter, AIDClear: form.Clear, AIDPA1: form.PA1, AIDPA2: form.PA2, AIDPA3: form.PA3, 0xF0: form.SysReq}
	pf := []byte{0xF1, 0xF2, 0xF3, 0xF4, 0xF5, 0xF6, 0xF7, 0xF8, 0xF9, 0x7A, 0x7B, 0x7C,
		0xC1, 0xC2, 0xC3, 0xC4, 0xC5, 0xC6, 0xC7, 0xC8, 0xC9, 0x4A, 0x4B, 0x4C}
	for i, b := range pf {
		m[b] = form.PF(i + 1)
	}
	return m
}()

// Caps implements form.Terminal. The keys are labelled with their
// names (PF3, ENTER, CLEAR), as on a 3270 keyboard.
func (a *app) Caps() form.Caps {
	return form.Caps{Family: "3270", Name: "3270", Rows: a.sc.Rows, Cols: a.sc.Cols, Color: a.sc.Ext, Highlight: a.sc.Ext}
}

// Show implements form.Terminal: an Erase/Write (Alternate) of the
// screen; its fields are remembered to name what comes back.
func (a *app) Show(s *form.Screen) error {
	rec, fields := render(s, a.sc, a.page)
	a.fields = fields
	return a.send(rec)
}

// Read implements form.Terminal: the next AID, query replies skipped.
func (a *app) Read(ctx context.Context) (form.Reply, error) {
	for {
		rec, err := a.read(ctx)
		if err != nil {
			return form.Reply{}, err
		}
		in, err := ParseInputIn(rec, a.page)
		if err != nil {
			a.log.Info("Received a malformed 3270 record", "err", err, "bytes", fmt.Sprintf("% x", rec))
		}
		if in.AID == AIDQuery {
			continue
		}
		a.log.Debug("Received a 3270 key", "key", AIDName(in.AID), "cursor", in.Cursor, "fields", len(in.Fields))
		k, ok := aidKeys[in.AID]
		if !ok {
			k = form.Other
		}
		r := form.Reply{Key: k, Cursor: form.NoPos, Fields: values(in, a.fields), Raw: AIDName(in.AID), Data: rec,
			Extra: map[string]string{"AIDHEX": fmt.Sprintf("%02X", in.AID)}}
		if in.Cursor >= 0 {
			r.Cursor = form.Pos{Row: in.Cursor / a.sc.Cols, Col: in.Cursor % a.sc.Cols}
		}
		return r, nil
	}
}

func orDash(s string) string {
	if s == "" {
		return msg("none")
	}
	return s
}

func yesNo(b bool, known bool) string {
	switch {
	case !known:
		return msg("unknown")
	case b:
		return msg("yes")
	}
	return msg("no")
}

func size(rows, cols int) string {
	return msg("size", "rows", strconv.Itoa(rows), "cols", strconv.Itoa(cols))
}

// Facts implements form.Terminal: what the 3270 panels show (their own
// lines, so no labels).
func (a *app) Facts() []form.Fact {
	mode, funcs := msg("classic"), msg("none")
	if a.e != nil {
		mode = msg("enhanced")
		a.c.Lock()
		funcs = orDash(a.e.FunctionNames())
		a.c.Unlock()
	}
	dsize := size(24, 80)
	if a.qr.Rows > 0 {
		dsize = size(a.qr.Rows, a.qr.Cols)
	}
	q := a.qr.Replies
	if !a.queried {
		q = []string{msg("unknown")}
	}
	f := []form.Fact{
		{Var: "MODE", Value: mode},
		{Var: "FUNCS", Value: funcs},
		{Var: "TTYPE", Value: orDash(strings.ToUpper(a.s.RequestedTerm()))},
		{Var: "DEVICE", Value: a.device},
		{Var: "LU", Value: orDash(a.lu)},
		{Var: "SIZE", Value: size(a.sc.Rows, a.sc.Cols)},
		{Var: "DSIZE", Value: dsize},
		{Var: "ASIZE", Value: size(a.sc.Rows, a.sc.Cols)},
		{Var: "COLOR", Value: yesNo(a.qr.Color, a.queried)},
		{Var: "HILITE", Value: yesNo(a.qr.Highlight, a.queried)},
	}
	lines := wrap(strings.Join(q, ", "), 55)
	for i := 0; i < 3 && i < len(lines); i++ {
		f = append(f, form.Fact{Var: "Q" + strconv.Itoa(i+1), Value: lines[i]})
	}
	return f
}

func wrap(s string, n int) []string {
	var out []string
	for len(s) > n {
		i := strings.LastIndex(s[:n], " ")
		if i <= 0 {
			i = n
		}
		out = append(out, s[:i])
		s = strings.TrimLeft(s[i:], " ")
	}
	return append(out, s)
}

// command is the menu's command line hook: IND$FILE.
func (a *app) command(ctx context.Context, cmd string) (string, bool) {
	t, ok, err := parseIndFile(cmd)
	switch {
	case !ok:
		return "", false
	case err != nil:
		return err.Error(), true
	}
	return a.indFile(ctx, t), true
}

// printer sends a 3287 a test page, then stays connected as printer
// sessions do, until the client leaves.
func (a *app) printer(ctx context.Context) error {
	a.s.SetUser("printer")
	funcs := ""
	scs := false
	if a.e != nil {
		a.c.Lock()
		funcs, scs = a.e.FunctionNames(), a.e.has(fnSCSCtlCodes)
		a.c.Unlock()
	}
	how := "3270 data stream (LU 3)"
	if scs {
		how = "SCS (LU 1)"
	}
	lines := []string{
		msg("printer-title"),
		msg("printer-line1", "device", a.device, "lu", a.lu, "funcs", orDash(funcs)),
		msg("printer-line2", "how", how, "time", time.Now().UTC().Format("2006-01-02 15:04:05 UTC")),
		msg("printer-line3"),
		msg("printer-line4"),
	}
	var err error
	if scs {
		// SCS: text, NL (0x15) between lines, FF (0x0C) at the end.
		var b []byte
		for _, l := range lines {
			b = append(append(b, a.page.Encode(l)...), 0x15)
		}
		b = append(b, 0x0C)
		err = a.sendType(dtSCS, b)
	} else {
		// LU 3: Erase/Write with the start-print WCC bit; NL orders
		// (0x15) end the lines.
		s := NewStream(CmdEraseWrite, WCCReset|WCCPrint|WCCRestore, 80).In(a.page)
		for _, l := range lines {
			s.Text(l)
			s.b = append(s.b, 0x15)
		}
		err = a.send(s.Bytes())
	}
	if err != nil {
		return err
	}
	if a.e != nil {
		a.sendType(dtPrinEOJ, nil)
	}
	a.log.Info("Sent a 3287 test page", "device", a.device, "lu", a.lu, "as", how)
	for {
		if _, err := a.c.ReadRecord(ctx); err != nil {
			return nil
		}
	}
}
