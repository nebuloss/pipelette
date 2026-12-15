// Package tn3270 serves IBM 3270 terminals and printers over telnet:
// TN3270 (RFC 1576: terminal type IBM-327x, BINARY and EOR) and TN3270E
// (RFC 2355: device type, LU name, functions, headed records). What it
// shows is a 3270 application: a sign-on panel checked against the
// listener's accounts, then a menu of test panels (fields, colours, keys,
// terminal, whole screen). A 3287 printer session gets a test page.
//
// The 3270 data stream is IBM GA23-0059; text is EBCDIC code page 037.
package tn3270

import (
	"context"
	"encoding/binary"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/nebuloss/pipelette/internal/auth"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/proto/telnet"
	"github.com/nebuloss/pipelette/internal/session"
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

// termRE: the terminal types of RFC 1576 (and IBM-DYNAMIC).
var termRE = regexp.MustCompile(`(?i)^IBM-(327[89]-[2-5](-E)?|DYNAMIC)$`)

func match(c *telnet.Conn) bool {
	if e, ok := c.Handler(telnet.OptTN3270E).(*e3270); ok && e.agreed() {
		return true
	}
	return termRE.MatchString(c.Session().RequestedTerm())
}

// modelSize is the screen of a 3278/3279 model.
var modelSize = map[byte][2]int{'2': {24, 80}, '3': {32, 80}, '4': {43, 80}, '5': {27, 132}}

// maxTries is how many wrong sign-ons end the connection.
const maxTries = 3

type app struct {
	c      *telnet.Conn
	s      *session.Session
	env    plugin.Env
	log    *slog.Logger
	e      *e3270 // nil: classic TN3270
	device string
	lu     string
	caps   Caps
	query  bool // the terminal answered a query
	sc     Screen
	seq    uint16
	user   string
	fields []field
	// The keys panel's history.
	lastPF3 bool
	keys    []string
	files   *vfs.FS // IND$FILE's, made on first use
	ftMode  string  // IND$FILE: auto, dft or cut
}

func serve(ctx context.Context, c *telnet.Conn, env plugin.Env, o telnet.BlockOptions) error {
	login, user := o.Login, o.User
	a := &app{c: c, s: c.Session(), env: env, log: c.Log(), ftMode: o.IndFile}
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
	if strings.HasPrefix(a.device, "IBM-3287") {
		return a.printer(ctx)
	}
	a.sizeFromDevice()
	if strings.HasSuffix(a.device, "-E") || a.device == "IBM-DYNAMIC" {
		a.askQuery(ctx)
	}
	a.s.SetFact("tn3270.screen", fmt.Sprintf("%dx%d", a.sc.Rows, a.sc.Cols))
	a.s.SetSize(session.Size{Cols: a.sc.Cols, Rows: a.sc.Rows})

	switch {
	case !login:
		a.user = user
		a.s.SetUser(user)
	default:
		if name, ok := auth.SignedIn(a.s.Remote()); ok {
			a.user = name
			a.s.SetUser(name)
		} else if err := a.signOn(ctx); err != nil {
			return err
		}
	}
	return a.menu(ctx)
}

func (a *app) sizeFromDevice() {
	a.sc = Screen{Rows: 24, Cols: 80, Alt: true}
	d := strings.TrimSuffix(a.device, "-E")
	if len(d) > 0 {
		if sz, ok := modelSize[d[len(d)-1]]; ok && strings.HasPrefix(d, "IBM-327") {
			a.sc.Rows, a.sc.Cols = sz[0], sz[1]
		}
	}
	a.sc.Ext = strings.HasPrefix(d, "IBM-3279") || strings.HasSuffix(a.device, "-E")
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
		in, err := ParseInput(rec)
		if in.AID != AIDQuery {
			continue
		}
		if err != nil {
			a.log.Info("Received malformed 3270 query replies", "err", err)
		}
		a.caps, a.query = CapsOf(in.Replies), true
		a.log.Info("Received the 3270 query replies", "replies", a.caps.String())
		a.s.SetFact("tn3270.query-replies", a.caps.String())
		if a.caps.Color || a.caps.Highlight {
			a.sc.Ext = true
		}
		if a.caps.AltRows > 0 && a.caps.AltCols > 0 {
			a.sc.Rows, a.sc.Cols = a.caps.AltRows, a.caps.AltCols
		} else if a.caps.Rows > 0 && a.caps.Cols > 0 {
			a.sc.Rows, a.sc.Cols = a.caps.Rows, a.caps.Cols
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

// show renders a panel and remembers its fields.
func (a *app) show(name string, vars map[string]string) error {
	if vars == nil {
		vars = map[string]string{}
	}
	vars["USER"] = a.user
	vars["INDFILE"] = msg("indfile-usage")
	rec, fields, err := render(set.Panels[name], a.sc, vars)
	if err != nil {
		return err
	}
	a.fields = fields
	return a.send(rec)
}

// key reads the next key.
func (a *app) key(ctx context.Context) (Input, map[string]string, error) {
	for {
		rec, err := a.read(ctx)
		if err != nil {
			return Input{}, nil, err
		}
		in, err := ParseInput(rec)
		if err != nil {
			a.log.Info("Received a malformed 3270 record", "err", err, "bytes", fmt.Sprintf("% x", rec))
		}
		if in.AID == AIDQuery {
			continue
		}
		a.log.Debug("Received a 3270 key", "key", AIDName(in.AID), "cursor", in.Cursor, "fields", len(in.Fields))
		return in, values(in, a.fields), nil
	}
}

func (a *app) vars() map[string]string {
	return map[string]string{
		"DEVICE": a.device,
		"LU":     orDash(a.lu),
		"SIZE":   fmt.Sprintf("%d x %d", a.sc.Rows, a.sc.Cols),
	}
}

func orDash(s string) string {
	if s == "" {
		return msg("none")
	}
	return s
}

func (a *app) signOn(ctx context.Context) error {
	v := a.vars()
	for tries := 0; ; {
		if err := a.show("signon", v); err != nil {
			return err
		}
		in, f, err := a.key(ctx)
		if err != nil {
			return err
		}
		switch in.AID {
		case AIDPF3:
			a.log.Info("The 3270 user left the sign-on panel")
			return nil
		case AIDEnter:
		default:
			continue
		}
		name, pass := strings.TrimSpace(f["USERID"]), strings.TrimSpace(f["PASSWORD"])
		if name == "" {
			v["MSG"] = msg("signon-empty")
			continue
		}
		v["USERID"] = name
		if a.env.Users != nil {
			if u, ok := a.env.Users.Password(name, pass); ok {
				a.user = u.Name
				a.s.SetUser(u.Name)
				return nil
			}
		}
		tries++
		a.log.Warn("Refused a 3270 sign-on", "user", name)
		if tries >= maxTries {
			v["MSG"] = msg("signon-locked")
			a.show("signon", v)
			return fmt.Errorf("tn3270: %d wrong sign-ons", tries)
		}
		v["MSG"] = msg("signon-refused")
	}
}

func (a *app) menu(ctx context.Context) error {
	if a.user == "" {
		return nil
	}
	v := map[string]string{}
	for {
		if err := a.show("menu", v); err != nil {
			return err
		}
		v = map[string]string{}
		in, f, err := a.key(ctx)
		if err != nil {
			return err
		}
		switch in.AID {
		case AIDPF3:
			a.log.Info("The 3270 user signed off")
			return nil
		case AIDEnter:
		default:
			continue
		}
		opt := strings.ToUpper(strings.TrimSpace(f["OPT"]))
		if t, ok, err := parseIndFile(f["OPT"]); ok {
			if err != nil {
				v["MSG"] = err.Error()
			} else {
				v["MSG"] = a.indFile(ctx, t)
			}
			continue
		}
		var err2 error
		switch opt {
		case "":
		case "1":
			err2 = a.fieldsPanel(ctx)
		case "2":
			err2 = a.coloursPanel(ctx)
		case "3":
			err2 = a.keysPanel(ctx)
		case "4":
			err2 = a.terminalPanel(ctx)
		case "5":
			err2 = a.screenPanel(ctx)
		case "X":
			a.log.Info("The 3270 user signed off")
			return nil
		default:
			v["MSG"] = msg("option-unknown", "opt", opt)
		}
		if err2 != nil {
			return err2
		}
	}
}

// loop shows a panel until PF3; each other key goes to on, which may
// change vars.
func (a *app) loop(ctx context.Context, name string, vars map[string]string, on func(Input, map[string]string)) error {
	for {
		if err := a.show(name, vars); err != nil {
			return err
		}
		in, f, err := a.key(ctx)
		if err != nil {
			return err
		}
		if in.AID == AIDPF3 {
			return nil
		}
		if on != nil {
			on(in, f)
		}
	}
}

func (a *app) cursorText(addr int) string {
	if addr < 0 {
		return msg("none")
	}
	return fmt.Sprintf("row %d, column %d (address %d)", addr/a.sc.Cols+1, addr%a.sc.Cols+1, addr)
}

func (a *app) fieldsPanel(ctx context.Context) error {
	v := map[string]string{}
	return a.loop(ctx, "fields", v, func(in Input, f map[string]string) {
		for k := range v {
			delete(v, k)
		}
		v["AID"], v["CURSOR"] = AIDName(in.AID), a.cursorText(in.Cursor)
		i := 1
		for _, fl := range a.fields {
			if t, ok := f[fl.Name]; ok && i <= 6 {
				v["R"+strconv.Itoa(i)] = msg("received-field", "name", fl.Name, "text", t)
				i++
			}
		}
		if i == 1 {
			v["R1"] = msg("received-none")
		}
	})
}

func (a *app) coloursPanel(ctx context.Context) error {
	note := msg("colours-basic")
	if a.sc.Ext {
		note = msg("colours-ext")
	}
	return a.loop(ctx, "colours", map[string]string{"NOTE": note}, nil)
}

func (a *app) keysPanel(ctx context.Context) error {
	v := map[string]string{}
	a.lastPF3, a.keys = false, nil
	for {
		if err := a.show("keys", v); err != nil {
			return err
		}
		rec, err := a.read(ctx)
		if err != nil {
			return err
		}
		in, _ := ParseInput(rec)
		if in.AID == AIDQuery {
			continue
		}
		if in.AID == AIDPF3 && a.lastPF3 {
			return nil
		}
		a.lastPF3 = in.AID == AIDPF3
		name := AIDName(in.AID)
		a.keys = append(a.keys, name)
		if len(a.keys) > 8 {
			a.keys = a.keys[len(a.keys)-8:]
		}
		hex := fmt.Sprintf("% X", rec)
		v = map[string]string{
			"AID": name, "AIDHEX": fmt.Sprintf("%02X", in.AID), "CURSOR": a.cursorText(in.Cursor),
			"COUNT": strconv.Itoa(len(in.Fields)), "COUNTS": strings.Join(a.keys, " "),
		}
		v["HEX1"], v["HEX2"] = cut(hex, 60), cut(strings.TrimPrefix(hex, cut(hex, 60)), 60)
		f := values(in, a.fields)
		v["K1"], v["K2"] = f["K1"], f["K2"]
	}
}

func cut(s string, n int) string {
	if len(s) > n {
		return s[:n]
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

func (a *app) terminalPanel(ctx context.Context) error {
	v := a.vars()
	v["MODE"] = msg("classic")
	v["FUNCS"] = msg("none")
	if a.e != nil {
		v["MODE"] = msg("enhanced")
		a.c.Lock()
		v["FUNCS"] = orDash(a.e.FunctionNames())
		a.c.Unlock()
	}
	v["TTYPE"] = orDash(strings.ToUpper(a.s.RequestedTerm()))
	v["DSIZE"] = "24 x 80"
	v["ASIZE"] = fmt.Sprintf("%d x %d", a.sc.Rows, a.sc.Cols)
	if a.caps.Rows > 0 {
		v["DSIZE"] = fmt.Sprintf("%d x %d", a.caps.Rows, a.caps.Cols)
	}
	v["COLOR"] = yesNo(a.caps.Color, a.query)
	v["HILITE"] = yesNo(a.caps.Highlight, a.query)
	q := a.caps.Replies
	if !a.query {
		q = []string{msg("unknown")}
	}
	lines := wrap(strings.Join(q, ", "), 55)
	for i := 0; i < 3 && i < len(lines); i++ {
		v["Q"+strconv.Itoa(i+1)] = lines[i]
	}
	v["REMOTE"] = a.s.Remote().String()
	return a.loop(ctx, "terminal", v, nil)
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

// screenPanel fills the whole screen: a frame, the row numbers down the
// left, a column ruler at the top, the size in the middle. Drawn here,
// not from a file: its size is the terminal's.
func (a *app) screenPanel(ctx context.Context) error {
	for {
		rows, cols := a.sc.Rows, a.sc.Cols
		s := NewStream(CmdEraseWriteAlt, WCCReset|WCCRestore|WCCResetMDT, cols)
		ruler := make([]byte, 0, cols)
		for c := 1; c < cols; c++ {
			ch := byte('0' + c%10)
			if c%10 == 0 {
				ch = byte('0' + (c/10)%10)
			}
			ruler = append(ruler, ch)
		}
		s.At(0, 0).Field(FAProtected | FAIntense).Text(string(ruler))
		for r := 1; r < rows-1; r++ {
			s.At(r, 0).Field(FAProtected).Text(fmt.Sprintf("%02d", r+1))
			s.At(r, cols-3).Text(fmt.Sprintf("%02d", r+1))
		}
		mid := fmt.Sprintf("%d rows x %d columns", rows, cols)
		s.At(rows/2, (cols-len(mid))/2).Text(mid)
		last := fmt.Sprintf("%02d PF3 back", rows)
		s.At(rows-1, 0).Field(FAProtected | FAIntense).Text(last)
		s.RepeatTo(rows-1, cols-1, '-').Text("+")
		if err := a.send(s.Bytes()); err != nil {
			return err
		}
		a.fields = nil
		in, _, err := a.key(ctx)
		if err != nil || in.AID == AIDPF3 {
			return err
		}
	}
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
			b = append(append(b, Encode(l)...), 0x15)
		}
		b = append(b, 0x0C)
		err = a.sendType(dtSCS, b)
	} else {
		// LU 3: Erase/Write with the start-print WCC bit; NL orders
		// (0x15) end the lines.
		s := NewStream(CmdEraseWrite, WCCReset|WCCPrint|WCCRestore, 80)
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
