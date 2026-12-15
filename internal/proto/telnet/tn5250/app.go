// Package tn5250 serves IBM 5250 terminals (IBM i, AS/400 displays) over
// telnet: RFC 1205 (terminal type IBM-5555-C01, IBM-3477-FC..., BINARY
// and EOR, records with a GDS header), with the RFC 2877 and RFC 4777
// environment (DEVNAME, KBDTYPE, CODEPAGE... through NEW-ENVIRON) shown.
// What it shows is a 5250 application: RFC 4777's automatic sign-on, or a
// sign-on display, checked against the listener's accounts, then a menu
// of test displays.
//
// The 5250 data stream is IBM SA21-9247; text is EBCDIC code page 037.
package tn5250

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nebuloss/pipelette/internal/auth"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/proto/telnet"
	"github.com/nebuloss/pipelette/internal/session"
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

// termRE: the 5250 terminal types of RFC 1205, RFC 2877 and RFC 4777.
var termRE = regexp.MustCompile(`(?i)^IBM-(5555-[BCG]0[12]|3477-F[CG]|3180-2|3179-2|3196-A1|5292-2|5291-1|5251-11)$`)

// wideRE: the 27x132 ones.
var wideRE = regexp.MustCompile(`(?i)^IBM-(3477-F[CG]|3180-2)$`)

func match(c *telnet.Conn) bool {
	s := c.Session()
	return termRE.MatchString(s.RequestedTerm()) || isPrinter(s.RequestedTerm(), s.Env())
}

const maxTries = 3

type app struct {
	c          *telnet.Conn
	s          *session.Session
	env        plugin.Env
	log        *slog.Logger
	ttype      string
	rows, cols int
	device     string // from the query reply
	user       string
	fields     []field
	lastF3     bool
	keys       []string
}

func serve(ctx context.Context, c *telnet.Conn, env plugin.Env, o telnet.BlockOptions) error {
	if s := c.Session(); isPrinter(s.RequestedTerm(), s.Env()) {
		return servePrinter(ctx, c, o) // printer.go
	}
	login, user := o.Login, o.User
	a := &app{c: c, s: c.Session(), env: env, log: c.Log(), ttype: strings.ToUpper(c.Session().RequestedTerm()), rows: 24, cols: 80}
	if wideRE.MatchString(a.ttype) {
		a.rows, a.cols = 27, 132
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
	if a.user == "" && ask {
		if err := a.signOn(ctx, message); err != nil {
			return err
		}
	}
	return a.menu(ctx)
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
		if in, err := ParseInput(d); err == nil && in.AID == AIDQuery {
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

func (a *app) show(name string, vars map[string]string) error {
	if vars == nil {
		vars = map[string]string{}
	}
	vars["USER"] = a.user
	d, fields, err := render(set.Panels[name], a.rows, a.cols, vars)
	if err != nil {
		return err
	}
	a.fields = fields
	return a.send(OpPutGet, d)
}

// key reads the next key: an AID, or Attention / System Request (header
// flags with no data).
func (a *app) key(ctx context.Context) (Header, Input, map[string]string, []byte, error) {
	for {
		h, d, err := a.read(ctx)
		if err != nil {
			return h, Input{}, nil, nil, err
		}
		if h.Flags&(FlagATN|FlagSRQ) != 0 {
			return h, Input{Row: -1, Col: -1}, nil, d, nil
		}
		if len(d) == 0 {
			continue
		}
		in, err := ParseInput(d)
		if err != nil {
			a.log.Info("Received a malformed 5250 input", "err", err, "bytes", fmt.Sprintf("% x", d))
		}
		if in.AID == AIDQuery {
			continue
		}
		return h, in, values(in, a.fields), d, nil
	}
}

func (a *app) vars() map[string]string {
	env := a.s.Env()
	return map[string]string{
		"TTYPE":   a.ttype,
		"SIZE":    fmt.Sprintf("%d x %d", a.rows, a.cols),
		"DEVNAME": orNone(env["DEVNAME"]),
		"USER":    "",
	}
}

func orNone(s string) string {
	if s == "" {
		return msg("none")
	}
	return s
}

// signOn shows the sign-on display, with message (an automatic sign-on
// that failed) if any.
func (a *app) signOn(ctx context.Context, message string) error {
	v := a.vars()
	// RFC 4777: USER from NEW-ENVIRON fills the field.
	v["USERID"] = strings.ToUpper(a.s.Env()["USER"])
	if message != "" {
		v["MSG"] = message
	}
	for tries := 0; ; {
		if err := a.show("signon", v); err != nil {
			return err
		}
		h, in, f, _, err := a.key(ctx)
		if err != nil {
			return err
		}
		if h.Flags != 0 {
			continue
		}
		switch in.AID {
		case AIDF3:
			a.log.Info("The 5250 user left the sign-on display")
			return nil
		case AIDEnter:
		default:
			continue
		}
		name, pass := strings.TrimSpace(f["USERID"]), strings.TrimSpace(f["PASSWORD"])
		if name == "" {
			name = strings.TrimSpace(v["USERID"])
		}
		if name == "" {
			v["MSG"] = msg("signon-empty")
			continue
		}
		v["USERID"] = name
		if a.env.Users != nil {
			// IBM i names are upper case; the accounts here need not be.
			for _, n := range []string{name, strings.ToLower(name)} {
				if u, ok := a.env.Users.Password(n, pass); ok {
					a.user = u.Name
					a.s.SetUser(u.Name)
					return nil
				}
			}
		}
		tries++
		a.log.Warn("Refused a 5250 sign-on", "user", name)
		if tries >= maxTries {
			v["MSG"] = msg("signon-locked")
			a.show("signon", v)
			return fmt.Errorf("tn5250: %d wrong sign-ons", tries)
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
		h, in, f, _, err := a.key(ctx)
		if err != nil {
			return err
		}
		if h.Flags != 0 {
			continue
		}
		switch in.AID {
		case AIDF3:
			a.log.Info("The 5250 user signed off")
			return nil
		case AIDEnter:
		default:
			continue
		}
		opt := strings.TrimSpace(f["OPT"])
		var err2 error
		switch opt {
		case "":
		case "1":
			err2 = a.fieldsPanel(ctx)
		case "2":
			err2 = a.loop(ctx, "colours", map[string]string{"NOTE": msg("colours-note")}, nil)
		case "3":
			err2 = a.keysPanel(ctx)
		case "4":
			err2 = a.terminalPanel(ctx)
		case "5":
			err2 = a.screenPanel(ctx)
		case "90":
			a.log.Info("The 5250 user signed off")
			return nil
		default:
			v["MSG"] = msg("option-unknown", "opt", opt)
		}
		if err2 != nil {
			return err2
		}
	}
}

// loop shows a panel until F3 or F12.
func (a *app) loop(ctx context.Context, name string, vars map[string]string, on func(Input, map[string]string)) error {
	for {
		if err := a.show(name, vars); err != nil {
			return err
		}
		h, in, f, _, err := a.key(ctx)
		if err != nil {
			return err
		}
		if h.Flags == 0 && (in.AID == AIDF3 || in.AID == AIDF12) {
			return nil
		}
		if on != nil && h.Flags == 0 {
			on(in, f)
		}
	}
}

func cursorText(row, col int) string {
	if row < 0 {
		return msg("none")
	}
	return fmt.Sprintf("row %d, column %d", row+1, col+1)
}

func (a *app) fieldsPanel(ctx context.Context) error {
	v := map[string]string{}
	return a.loop(ctx, "fields", v, func(in Input, f map[string]string) {
		for k := range v {
			delete(v, k)
		}
		v["AID"], v["CURSOR"] = AIDName(in.AID), cursorText(in.Row, in.Col)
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

func (a *app) keysPanel(ctx context.Context) error {
	v := map[string]string{}
	a.lastF3, a.keys = false, nil
	for {
		if err := a.show("keys", v); err != nil {
			return err
		}
		h, in, f, d, err := a.key(ctx)
		if err != nil {
			return err
		}
		name := AIDName(in.AID)
		switch {
		case h.Flags&FlagATN != 0:
			name = "Attention"
		case h.Flags&FlagSRQ != 0:
			name = "System Request"
		case in.AID == AIDF3 && a.lastF3:
			return nil
		}
		a.lastF3 = h.Flags == 0 && in.AID == AIDF3
		a.keys = append(a.keys, name)
		if len(a.keys) > 8 {
			a.keys = a.keys[len(a.keys)-8:]
		}
		hex := fmt.Sprintf("% X", d)
		v = map[string]string{
			"AID": name, "AIDHEX": fmt.Sprintf("%02X", in.AID), "CURSOR": cursorText(in.Row, in.Col),
			"COUNT": strconv.Itoa(len(in.Fields)), "FLAGS": fmt.Sprintf("%02X", h.Flags), "COUNTS": strings.Join(a.keys, " "),
			"K1": f["K1"], "K2": f["K2"],
		}
		if h.Flags != 0 {
			v["AIDHEX"] = msg("none")
		}
		v["HEX1"], v["HEX2"] = cut(hex, 60), cut(strings.TrimPrefix(hex, cut(hex, 60)), 60)
	}
}

func cut(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func (a *app) terminalPanel(ctx context.Context) error {
	v := a.vars()
	env := a.s.Env()
	v["QUERY"] = a.device
	if a.device == "" {
		v["QUERY"] = msg("unknown")
	}
	for _, k := range []string{"KBDTYPE", "CODEPAGE", "CHARSET"} {
		v[k] = orNone(env[k])
	}
	v["REMOTE"] = a.s.Remote().String()
	all := a.ibmEnv()
	if len(all) == 0 {
		all = []string{msg("none")}
	}
	for i := 0; i < 6 && i < len(all); i++ {
		v["E"+strconv.Itoa(i+1)] = cut(all[i], 70)
	}
	return a.loop(ctx, "terminal", v, nil)
}

// screenPanel fills the whole screen: row numbers down both sides, a
// column ruler on top, the size in the middle.
func (a *app) screenPanel(ctx context.Context) error {
	for {
		rows, cols := a.rows, a.cols
		s := (&Stream{}).Clear(cols > 80).Write(0x00, 0x00, rows)
		ruler := make([]byte, 0, cols)
		for c := 1; c < cols; c++ {
			ch := byte('0' + c%10)
			if c%10 == 0 {
				ch = byte('0' + (c/10)%10)
			}
			ruler = append(ruler, ch)
		}
		s.At(0, 0).Attr(AttrWhite).Text(string(ruler))
		for r := 1; r < rows-1; r++ {
			s.At(r, 0).Attr(AttrGreen).Text(fmt.Sprintf("%02d", r+1))
			s.At(r, cols-3).Text(fmt.Sprintf("%02d", r+1))
		}
		mid := fmt.Sprintf("%d rows x %d columns", rows, cols)
		s.At(rows/2, (cols-len(mid))/2).Text(mid)
		s.At(rows-1, 0).Attr(AttrWhite).Text(fmt.Sprintf("%02d F3=Exit", rows))
		s.RepeatTo(rows-1, cols-2, '-').Text("+")
		a.fields = nil
		if err := a.send(OpPutGet, s.ReadMDT().Bytes()); err != nil {
			return err
		}
		h, in, _, _, err := a.key(ctx)
		if err != nil || (h.Flags == 0 && (in.AID == AIDF3 || in.AID == AIDF12)) {
			return err
		}
	}
}
