// Package ibm5250 is the IBM 5250 display (IBM i, AS/400) as a form
// terminal (form.Terminal, docs/ARCHITECTURE.md): the 5250 data stream
// (IBM SA21-9247) in its records (a GDS header, RFC 1205, whose opcode
// says what the host asks and whose flags carry Attention and System
// Request), the 5250 query, the screen sizes of the terminal type's
// entry in term.Profiles, the host's EBCDIC code page, the AIDs as form
// keys.
//
// It knows nothing of telnet: it reads and writes records on the
// session's record channel (termio.Channel), which TN5250
// (proto/telnet/tn5250) provides after its negotiation and RFC 4777's
// automatic sign-on. It registers itself with form.RegisterDevice;
// form.Open binds it to a 5250 display's session.
package ibm5250

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nebuloss/pipelette/internal/form"
	"github.com/nebuloss/pipelette/internal/ibm/ebcdic"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/term"
	"github.com/nebuloss/pipelette/internal/termio"
)

func init() {
	form.RegisterDevice(form.Device5250, func(ctx context.Context, b form.Binding) (form.Terminal, error) {
		return New(ctx, b.S, b.Channel, b.Profile.Device().Block), nil
	})
}

// Terminal is a 5250 display on a record channel.
type Terminal struct {
	ch         termio.Channel
	s          *session.Session
	log        *slog.Logger
	ttype      string
	rows, cols int
	device     string       // from the query reply
	fields     []field      // the input fields of the screen shown
	page       *ebcdic.Page // the host's code page (setting code_page)
}

// QueryTimeout bounds the wait for the query reply.
const QueryTimeout = 3 * time.Second

// New readies the display of s on ch: its screen from the terminal
// type's block facts b (the alternate size), the code page from the
// wire's settings, then the 5250 query, which says the device the
// client emulates.
func New(ctx context.Context, s *session.Session, ch termio.Channel, b *term.Block) *Terminal {
	w := ch.Wire()
	t := &Terminal{ch: ch, s: s, log: s.Log(), ttype: strings.ToUpper(w.Type), rows: 24, cols: 80}
	if t.ttype == "" {
		t.ttype = strings.ToUpper(s.RequestedTerm())
	}
	t.page = ebcdic.MustLookup("")
	if p, ok := ebcdic.Lookup(w.Settings["code_page"]); ok {
		t.page = p
	}
	s.SetFact("tn5250.code-page", t.page.Name)
	if b != nil {
		t.rows, t.cols = b.Alternate()
	}
	s.SetSize(session.Size{Cols: t.cols, Rows: t.rows})
	s.SetFact("tn5250.screen", fmt.Sprintf("%dx%d", t.rows, t.cols))
	t.query(ctx)
	return t
}

func (t *Terminal) send(op byte, data []byte) error { return t.ch.WriteRecord(Record(op, 0, data)) }

// read returns the next inbound record's header and data.
func (t *Terminal) read(ctx context.Context) (Header, []byte, error) {
	for {
		rec, err := t.ch.ReadRecord(ctx)
		if err != nil {
			return Header{}, nil, err
		}
		h, d, err := Unwrap(rec)
		if err != nil {
			t.log.Info("Received a malformed 5250 record", "err", err, "bytes", fmt.Sprintf("% x", rec))
			continue
		}
		return h, d, nil
	}
}

// query asks for the 5250 Query reply: the device the client emulates.
func (t *Terminal) query(ctx context.Context) {
	if err := t.send(OpPutGet, Query()); err != nil {
		return
	}
	qctx, cancel := context.WithTimeout(ctx, QueryTimeout)
	defer cancel()
	for {
		rec, err := t.ch.ReadRecord(qctx)
		if err != nil {
			t.log.Info("The 5250 terminal did not answer the query", "term", t.ttype)
			return
		}
		_, d, err := Unwrap(rec)
		if err != nil {
			continue
		}
		if in, err := ParseInputIn(d, t.page); err == nil && in.AID == AIDQuery {
			t.device = strings.TrimSpace(in.Device + "-" + in.Model)
			t.log.Info("Received the 5250 query reply", "device", t.device)
			t.s.SetFact("tn5250.query-device", t.device)
			return
		}
	}
}

// IBMEnv lists the RFC 2877 and RFC 4777 variables in env (DEVNAME,
// KBDTYPE, CODEPAGE, CHARSET, IBM*), as NAME=value, sorted.
func IBMEnv(env map[string]string) []string {
	var out []string
	for k, v := range env {
		switch {
		case k == "DEVNAME", k == "KBDTYPE", k == "CODEPAGE", k == "CHARSET", strings.HasPrefix(k, "IBM"):
			out = append(out, k+"="+v)
		}
	}
	sort.Strings(out)
	return out
}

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
func (t *Terminal) Caps() form.Caps {
	return form.Caps{Family: "5250", Name: "5250", Rows: t.rows, Cols: t.cols, Color: true, Highlight: true, Labels: labels}
}

// Show implements form.Terminal.
func (t *Terminal) Show(s *form.Screen) error {
	d, fields := render(s, t.rows, t.cols, t.page)
	t.fields = fields
	return t.send(OpPutGet, d)
}

// Read implements form.Terminal: an AID, or Attention / System Request
// (header flags with no data).
func (t *Terminal) Read(ctx context.Context) (form.Reply, error) {
	for {
		h, d, err := t.read(ctx)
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
		in, err := ParseInputIn(d, t.page)
		if err != nil {
			t.log.Info("Received a malformed 5250 input", "err", err, "bytes", fmt.Sprintf("% x", d))
		}
		if in.AID == AIDQuery {
			continue
		}
		k, ok := aidKeys[in.AID]
		if !ok {
			k = form.Other
		}
		flags["AIDHEX"] = fmt.Sprintf("%02X", in.AID)
		return form.Reply{Key: k, Cursor: form.Pos{Row: in.Row, Col: in.Col}, Fields: values(in, t.fields),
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
func (t *Terminal) Facts() []form.Fact {
	env := t.s.Env()
	query := t.device
	if query == "" {
		query = msg("unknown")
	}
	f := []form.Fact{
		{Var: "TTYPE", Value: t.ttype},
		{Var: "SIZE", Value: msg("size", "rows", strconv.Itoa(t.rows), "cols", strconv.Itoa(t.cols))},
		{Var: "DEVNAME", Value: orNone(env["DEVNAME"])},
		{Var: "QUERY", Value: query},
	}
	for _, k := range []string{"KBDTYPE", "CODEPAGE", "CHARSET"} {
		f = append(f, form.Fact{Var: k, Value: orNone(env[k])})
	}
	all := IBMEnv(env)
	if len(all) == 0 {
		all = []string{msg("none")}
	}
	for i := 0; i < 6 && i < len(all); i++ {
		f = append(f, form.Fact{Var: "E" + strconv.Itoa(i+1), Value: cut(all[i], 70)})
	}
	wire := t.ch.Wire().Facts
	vars := make([]string, 0, len(wire))
	for k := range wire {
		vars = append(vars, k)
	}
	sort.Strings(vars)
	for _, k := range vars {
		f = append(f, form.Fact{Var: k, Value: wire[k]})
	}
	return f
}
