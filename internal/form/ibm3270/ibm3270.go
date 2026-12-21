// Package ibm3270 is the IBM 3270 display as a form terminal
// (form.Terminal, docs/ARCHITECTURE.md): the 3270 data stream (IBM
// GA23-0059: commands, orders, field attributes, colours), the query
// replies, the screen sizes of the terminal type's entry in
// term.Profiles, the host's EBCDIC code page, the AIDs as form keys, and
// IND$FILE, the 3270's file transfer (DFT structured fields and CUT
// frames), added to the application's command line (form.Hooks).
//
// It knows nothing of telnet: it reads and writes records on the
// session's record channel (termio.Channel), which TN3270 and TN3270E
// (proto/telnet/tn3270) provide. It registers itself with
// form.RegisterDevice; form.Open binds it to a 3270 display's session.
package ibm3270

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nebuloss/pipelette/internal/form"
	"github.com/nebuloss/pipelette/internal/ibm/ebcdic"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/term"
	"github.com/nebuloss/pipelette/internal/termio"
	"github.com/nebuloss/pipelette/internal/vfs"
)

func init() {
	form.RegisterDevice(form.Device3270, func(ctx context.Context, b form.Binding) (form.Terminal, error) {
		return New(ctx, b.S, b.Channel, b.Profile.Device().Block), nil
	})
}

// Terminal is a 3270 display on a record channel.
type Terminal struct {
	ch      termio.Channel
	s       *session.Session
	log     *slog.Logger
	device  string // the terminal type agreed on the wire
	qr      Caps   // what the query replies said
	queried bool   // the terminal answered a query
	sc      Screen
	fields  []field      // the input fields of the screen shown
	files   *vfs.FS      // IND$FILE's: the session's
	ftMode  string       // IND$FILE: auto, dft or cut
	page    *ebcdic.Page // the host's code page (setting code_page)
}

// QueryTimeout bounds the wait for the query replies.
const QueryTimeout = 3 * time.Second

// New readies the display of s on ch: its screen from the terminal
// type's block facts b (the alternate size; extended attributes on a
// colour or -E type), then, for a -E or DYNAMIC type, its query replies
// (Read Partition Query), which may change both. The wire's settings
// are its code page and IND$FILE mode.
func New(ctx context.Context, s *session.Session, ch termio.Channel, b *term.Block) *Terminal {
	w := ch.Wire()
	t := &Terminal{ch: ch, s: s, log: s.Log(), device: w.Type, files: s.Files(), ftMode: w.Settings["ind_file"]}
	if t.device == "" {
		t.device = strings.ToUpper(s.RequestedTerm())
	}
	if t.ftMode == "" {
		t.ftMode = "auto"
	}
	t.page = ebcdic.MustLookup("")
	if p, ok := ebcdic.Lookup(w.Settings["code_page"]); ok {
		t.page = p
	}
	s.SetFact("tn3270.code-page", t.page.Name)
	t.sc = Screen{Rows: 24, Cols: 80, Alt: true}
	if b != nil {
		t.sc.Rows, t.sc.Cols = b.Alternate()
		t.sc.Ext = b.Color || b.Extended
		if b.Extended || b.Dynamic {
			t.askQuery(ctx)
		}
	}
	s.SetFact("tn3270.screen", fmt.Sprintf("%dx%d", t.sc.Rows, t.sc.Cols))
	s.SetSize(session.Size{Cols: t.sc.Cols, Rows: t.sc.Rows})
	return t
}

// askQuery sends Read Partition Query and reads the Query Replies.
func (t *Terminal) askQuery(ctx context.Context) {
	if err := t.send(ReadPartitionQuery()); err != nil {
		return
	}
	for {
		rec, ok, err := t.readTimeout(ctx, QueryTimeout)
		if err != nil || !ok {
			t.log.Info("The 3270 terminal did not answer the query", "device", t.device)
			return
		}
		in, err := ParseInputIn(rec, t.page)
		if in.AID != AIDQuery {
			continue
		}
		if err != nil {
			t.log.Info("Received malformed 3270 query replies", "err", err)
		}
		t.qr, t.queried = CapsOf(in.Replies), true
		t.log.Info("Received the 3270 query replies", "replies", t.qr.String())
		t.s.SetFact("tn3270.query-replies", t.qr.String())
		if t.qr.Color || t.qr.Highlight {
			t.sc.Ext = true
		}
		if t.qr.AltRows > 0 && t.qr.AltCols > 0 {
			t.sc.Rows, t.sc.Cols = t.qr.AltRows, t.qr.AltCols
		} else if t.qr.Rows > 0 && t.qr.Cols > 0 {
			t.sc.Rows, t.sc.Cols = t.qr.Rows, t.qr.Cols
		}
		return
	}
}

// send writes a 3270 data record.
func (t *Terminal) send(rec []byte) error { return t.ch.WriteRecord(rec) }

// readTimeout is the next record within d; ok false when d passed.
func (t *Terminal) readTimeout(ctx context.Context, d time.Duration) ([]byte, bool, error) {
	if d <= 0 {
		return nil, false, nil
	}
	rctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	rec, err := t.ch.ReadRecord(rctx)
	switch {
	case err == nil:
		return rec, true, nil
	case ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded):
		return nil, false, nil
	}
	return nil, false, err
}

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
func (t *Terminal) Caps() form.Caps {
	return form.Caps{Family: "3270", Name: "3270", Rows: t.sc.Rows, Cols: t.sc.Cols, Color: t.sc.Ext, Highlight: t.sc.Ext}
}

// Show implements form.Terminal: an Erase/Write (Alternate) of the
// screen; its fields are remembered to name what comes back.
func (t *Terminal) Show(s *form.Screen) error {
	rec, fields := render(s, t.sc, t.page)
	t.fields = fields
	return t.send(rec)
}

// Read implements form.Terminal: the next AID, query replies skipped.
func (t *Terminal) Read(ctx context.Context) (form.Reply, error) {
	for {
		rec, err := t.ch.ReadRecord(ctx)
		if err != nil {
			return form.Reply{}, err
		}
		in, err := ParseInputIn(rec, t.page)
		if err != nil {
			t.log.Info("Received a malformed 3270 record", "err", err, "bytes", fmt.Sprintf("% x", rec))
		}
		if in.AID == AIDQuery {
			continue
		}
		t.log.Debug("Received a 3270 key", "key", AIDName(in.AID), "cursor", in.Cursor, "fields", len(in.Fields))
		k, ok := aidKeys[in.AID]
		if !ok {
			k = form.Other
		}
		r := form.Reply{Key: k, Cursor: form.NoPos, Fields: values(in, t.fields), Raw: AIDName(in.AID), Data: rec,
			Extra: map[string]string{"AIDHEX": fmt.Sprintf("%02X", in.AID)}}
		if in.Cursor >= 0 {
			r.Cursor = form.Pos{Row: in.Cursor / t.sc.Cols, Col: in.Cursor % t.sc.Cols}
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
// lines, so no labels), then the wire's (MODE, FUNCS, LU).
func (t *Terminal) Facts() []form.Fact {
	dsize := size(24, 80)
	if t.qr.Rows > 0 {
		dsize = size(t.qr.Rows, t.qr.Cols)
	}
	q := t.qr.Replies
	if !t.queried {
		q = []string{msg("unknown")}
	}
	f := []form.Fact{
		{Var: "TTYPE", Value: orDash(strings.ToUpper(t.s.RequestedTerm()))},
		{Var: "DEVICE", Value: t.device},
		{Var: "SIZE", Value: size(t.sc.Rows, t.sc.Cols)},
		{Var: "DSIZE", Value: dsize},
		{Var: "ASIZE", Value: size(t.sc.Rows, t.sc.Cols)},
		{Var: "COLOR", Value: yesNo(t.qr.Color, t.queried)},
		{Var: "HILITE", Value: yesNo(t.qr.Highlight, t.queried)},
	}
	lines := wrap(strings.Join(q, ", "), 55)
	for i := 0; i < 3 && i < len(lines); i++ {
		f = append(f, form.Fact{Var: "Q" + strconv.Itoa(i+1), Value: lines[i]})
	}
	return append(f, wireFacts(t.ch.Wire())...)
}

// wireVars are the wire's lines the 3270 panels show: "none" when the
// wire does not say.
var wireVars = []string{"MODE", "FUNCS", "LU"}

// wireFacts are the wire's lines, in a stable order.
func wireFacts(w termio.Wire) []form.Fact {
	vars := append([]string(nil), wireVars...)
	var more []string
	for k := range w.Facts {
		if !slices.Contains(wireVars, k) {
			more = append(more, k)
		}
	}
	sort.Strings(more)
	vars = append(vars, more...)
	out := make([]form.Fact, 0, len(vars))
	for _, k := range vars {
		out = append(out, form.Fact{Var: k, Value: orDash(w.Facts[k])})
	}
	return out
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

// Hooks implements form.Hooker: IND$FILE on the command line, its usage
// on the panels.
func (t *Terminal) Hooks() form.Hooks {
	return form.Hooks{Command: t.command, Vars: map[string]string{"INDFILE": msg("indfile-usage")}}
}

// command is the menu's command line hook: IND$FILE.
func (t *Terminal) command(ctx context.Context, cmd string) (string, bool) {
	x, ok, err := parseIndFile(cmd)
	switch {
	case !ok:
		return "", false
	case err != nil:
		return err.Error(), true
	}
	return t.indFile(ctx, x), true
}
