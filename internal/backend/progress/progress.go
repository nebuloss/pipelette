// Package progress is a character application in the manner of those
// written for the Progress OpenEdge character client (CHUI) on UNIX:
// frames with box borders and side labels, key functions (GO,
// END-ERROR, HELP...) on the keys the PROTERMCAP file binds for the
// terminal type, a browse, alert boxes, the two-line message area and
// the status line. It is a test of terminal emulators, not Progress:
// the application (a fictitious food-processing company's lots, stock
// and orders) is pipelette's own, in French, accents included.
//
// Its key table is res/keys.json, copied from PROTERMCAP; its texts are
// in res/text (internal/catalog), its forms and data in res/data.
// CONFORMANCE.md lists what is reproduced and from which source.
package progress

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"

	"github.com/nebuloss/pipelette/internal/catalog"
	"github.com/nebuloss/pipelette/internal/ldisc"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/term"
)

//go:embed res/options.json res/keys.json res/text res/data
var res embed.FS

var (
	cat = catalog.MustLoad(res, "res/text/*.txt")
	// keyData is PROTERMCAP's key functions.
	keyData = mustKeys()
	forms   = mustForms()
	stock   = mustStock()
)

// msg is a text of the catalog.
func msg(key string, args ...string) string { return cat.Msg(key, args...) }

// msgKey is a text whose key is built at run time (texts_test.go lists
// them).
func msgKey(key string, args ...string) string { return cat.Msg(key, args...) }

func mustKeys() *keyFile {
	b, err := res.ReadFile("res/keys.json")
	if err != nil {
		panic(err)
	}
	f, err := parseKeyFile(b)
	if err != nil {
		panic("progress: res/keys.json: " + err.Error())
	}
	return f
}

func mustForms() map[string]*formDef {
	out := map[string]*formDef{}
	names, err := fs.Glob(res, "res/data/forms/*.json")
	if err != nil {
		panic(err)
	}
	for _, n := range names {
		b, err := res.ReadFile(n)
		if err != nil {
			panic(err)
		}
		id := strings.TrimSuffix(path.Base(n), ".json")
		d, err := parseForm(id, b)
		if err != nil {
			panic("progress: " + err.Error())
		}
		out[id] = d
	}
	return out
}

// product is a row of the stock (res/data/stock.json).
type product struct {
	Code        string `json:"code"`
	Designation string `json:"designation"`
	Lot         string `json:"lot"`
	DLC         string `json:"dlc"` // dd/mm/yyyy
	Qty         int64  `json:"qty"`
	Unit        string `json:"unit"`
	Price       int64  `json:"price_cents"`
}

func mustStock() []product {
	b, err := res.ReadFile("res/data/stock.json")
	if err != nil {
		panic(err)
	}
	var p []product
	if err := strictJSON(b, &p); err != nil {
		panic("progress: res/data/stock.json: " + err.Error())
	}
	return p
}

func stockByCode(code string) *product {
	for i := range stock {
		if strings.EqualFold(stock[i].Code, strings.TrimSpace(code)) {
			return &stock[i]
		}
	}
	return nil
}

// Options are "backend_options".
type Options struct {
	// FallbackTerm is used when the session's TERM matches no profile.
	FallbackTerm string `json:"fallback_term,omitempty"`
	// KeyTable is the PROTERMCAP entry whose key functions apply:
	// "auto" (the terminal type's), or an entry's name.
	KeyTable string `json:"key_table,omitempty"`
	// LineDrawing draws the frames: "line-drawing" (the terminal's
	// alternate character set), "ascii", "unicode".
	LineDrawing string `json:"line_drawing,omitempty"`
	// NumericFormat is "european" (-E: 1.234,56) or "american".
	NumericFormat string `json:"numeric_format,omitempty"`
	// DateFormat is the date order (-d): "dmy" or "mdy".
	DateFormat string `json:"date_format,omitempty"`
	// EscTimeoutMs is how long a lone ESC waits for the rest of a
	// terminal's sequence.
	EscTimeoutMs int `json:"esc_timeout_ms,omitempty"`
}

func init() {
	opts, err := res.ReadFile("res/options.json")
	if err != nil {
		panic(err)
	}
	plugin.Backends.Register(plugin.Info{
		Name:      "progress",
		Summary:   "a Progress OpenEdge-style character application: frames, key functions bound as PROTERMCAP binds them, browse, alert boxes, message area, French text",
		Reference: "Progress OpenEdge documentation (PROTERMCAP, key functions, STATUS, MESSAGE); the PROTERMCAP file's vt100, vt220, xterm and linux entries",
		Maturity:  plugin.Experimental,
		Options:   plugin.MustFields(opts),
		Landing: &plugin.Landing{
			Title:    "Progress-style character application",
			Phrase:   "the Progress-style application",
			Group:    plugin.GroupFullScreen,
			Emulates: "a Progress OpenEdge character client application",
			Device:   plugin.DeviceStream,
			Terms:    []string{"vt220", "xterm", "putty", "vt100", "linux"},
		},
	}, func(raw json.RawMessage) (plugin.Backend, error) {
		o := Options{FallbackTerm: "vt220", KeyTable: "auto", LineDrawing: "line-drawing",
			NumericFormat: "european", DateFormat: "dmy", EscTimeoutMs: 50}
		if err := plugin.DecodeOptions(raw, &o); err != nil {
			return nil, err
		}
		if err := o.check(); err != nil {
			return nil, err
		}
		return &Backend{o: o}, nil
	})
}

func (o Options) check() error {
	if p, _ := term.LookupStream(o.FallbackTerm); p == nil {
		return fmt.Errorf("fallback_term %q: no such terminal profile", o.FallbackTerm)
	}
	if o.KeyTable != "auto" && keyData.Entries[o.KeyTable] == nil {
		return fmt.Errorf("key_table %q: auto or a PROTERMCAP entry (%s)", o.KeyTable, strings.Join(entryNames(), ", "))
	}
	switch {
	case o.LineDrawing != "line-drawing" && o.LineDrawing != "ascii" && o.LineDrawing != "unicode":
		return fmt.Errorf("line_drawing %q: line-drawing, ascii or unicode", o.LineDrawing)
	case o.NumericFormat != "european" && o.NumericFormat != "american":
		return fmt.Errorf("numeric_format %q: european or american", o.NumericFormat)
	case o.DateFormat != "dmy" && o.DateFormat != "mdy":
		return fmt.Errorf("date_format %q: dmy or mdy", o.DateFormat)
	case o.EscTimeoutMs <= 0:
		return errors.New("esc_timeout_ms must be positive")
	}
	return nil
}

func entryNames() []string {
	var out []string
	for n := range keyData.Terms {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Backend is the progress backend.
type Backend struct{ o Options }

// nf are the session's numeric and date conventions.
func (u *ui) nf() numFmt {
	n := numFmt{group: '.', point: ',', dateOrder: u.o.DateFormat}
	if u.o.NumericFormat == "american" {
		n.group, n.point = ',', '.'
	}
	return n
}

// Run runs the application until it is left or the session ends.
func (b *Backend) Run(ctx context.Context, s *session.Session) error {
	ld := s.LD()
	saved := ld.Modes()
	defer ld.SetModes(saved)
	ld.SetModes(ldisc.MakeRaw(saved))

	u := &ui{ctx: ctx, s: s, o: b.o, input: make(chan []byte, 16)}
	p, exact := term.LookupStream(s.Term())
	switch {
	case p == nil:
		p, _ = term.LookupStream(b.o.FallbackTerm)
		u.match = msg("match.unknown")
	case exact:
		u.match = msg("match.exact")
	default:
		u.match = msg("match.fallback")
	}
	u.prof = p
	u.dec = p.NewDecoder()
	entry := b.o.KeyTable
	if entry == "auto" {
		entry = keyData.entryFor(p.Info().Name)
		if entry == "" {
			entry = keyData.entryFor(b.o.FallbackTerm)
		}
		if entry == "" {
			entry = "vt100"
		}
	}
	t, err := keyData.table(entry, sttyChars(saved))
	if err != nil {
		return err
	}
	u.keys = t
	u.m = &matcher{t: t}
	s.SetFact("progress.profile", p.Info().Name)
	s.SetFact("progress.protermcap", strings.Join(t.Chain, " > "))
	u.newWriter()
	go u.readLoop()
	defer func() {
		_ = u.w.ResetAttr()
		_ = u.w.Clear()
		_ = u.w.Flush()
	}()
	a := &app{u: u, order: 1001}
	for {
		err := a.mainMenu()
		switch {
		case errors.Is(err, errQuit), errors.Is(err, errGone):
			return nil
		case errors.Is(err, errStop):
			// STOP undoes and goes back to the startup procedure.
			u.showInsert = false
			u.msgs = [2]string{}
			a.stopped = true
		case err != nil:
			return err
		}
	}
}

// app is the application: its menu and screens.
type app struct {
	u       *ui
	sel     int
	order   int
	stopped bool
}

// menuItems are the main menu's choices, by number; their texts are
// menu.<action>.
var menuItems = []struct{ key, action string }{
	{"1", "lot"}, {"2", "order"}, {"3", "stock"}, {"4", "messages"}, {"5", "alerts"},
	{"6", "keys"}, {"7", "keytable"}, {"8", "charset"}, {"0", "quit"},
}

func (a *app) mainMenu() error {
	u := a.u
	draw := func() error {
		if err := u.clear(msg("menu.title")); err != nil {
			return err
		}
		wid := width(msg("menu.title")) + 6
		for _, it := range menuItems {
			wid = max(wid, width(msgKey("menu."+it.action))+10)
		}
		height := len(menuItems) + 4
		top, left := max(2, (u.frameBottom()+1-height)/2), (u.cols-wid)/2
		if err := u.box(top, left, height, wid, msg("menu.title")); err != nil {
			return err
		}
		for i, it := range menuItems {
			a2 := colorNormal
			if i == a.sel {
				a2 = colorMessages
			}
			line := pad(fmt.Sprintf(" %s. %s", it.key, msgKey("menu."+it.action)), wid-4)
			if err := u.put(top+2+i, left+2, line, a2); err != nil {
				return err
			}
		}
		return u.setStatus(msg("status.menu", "go", u.keys.Label("GO"), "end", u.keys.Label("END-ERROR")))
	}
	if err := draw(); err != nil {
		return err
	}
	if a.stopped {
		a.stopped = false
		if err := u.message(msg("stop", "key", u.keys.Label("STOP"))); err != nil {
			return err
		}
	}
	for {
		if err := u.park(); err != nil {
			return err
		}
		ev, err := u.next()
		if err != nil {
			return err
		}
		if ev.resize {
			if err := draw(); err != nil {
				return err
			}
			continue
		}
		k := ev.key
		if k == nil {
			continue
		}
		if err := u.clearMessages(); err != nil {
			return err
		}
		switch k.Fn {
		case "CURSOR-UP", "BACK-TAB":
			a.sel = (a.sel + len(menuItems) - 1) % len(menuItems)
		case "CURSOR-DOWN", "TAB":
			a.sel = (a.sel + 1) % len(menuItems)
		case "HOME":
			a.sel = 0
		case "END":
			a.sel = len(menuItems) - 1
		case "RETURN", "GO":
			if err := a.run(menuItems[a.sel].action); err != nil {
				return err
			}
		case "END-ERROR", "UNIX-END":
			if err := a.run("quit"); err != nil {
				return err
			}
		case "":
			// A choice's number runs it: no RETURN to press after it.
			found := false
			for i, it := range menuItems {
				if k.Rune != 0 && string(k.Rune) == it.key {
					a.sel, found = i, true
				}
			}
			if !found {
				if err := u.bell(); err != nil {
					return err
				}
				continue
			}
			if err := draw(); err != nil {
				return err
			}
			if err := a.run(menuItems[a.sel].action); err != nil {
				return err
			}
		default:
			if err := u.bell(); err != nil {
				return err
			}
			continue
		}
		if err := draw(); err != nil {
			return err
		}
	}
}

func (a *app) run(action string) error {
	u := a.u
	switch action {
	case "lot":
		e := newEntry(u, forms["lot"])
		e.save = func(e *entry) (bool, error) {
			return false, u.message(msg("lot.saved", "lot", e.fields[0].val.Str))
		}
		return e.run()
	case "order":
		return a.orderEntry()
	case "stock":
		return a.stockBrowse()
	case "messages":
		return a.messagesTest()
	case "alerts":
		return a.alertsTest()
	case "keys":
		return a.keyInspector()
	case "keytable":
		return a.keyTable()
	case "charset":
		return a.charsetPage()
	case "quit":
		i, err := u.alert("question", "", msg("quit.confirm"), []string{"button.yes", "button.no"}, 1, func() error { return nil })
		if err != nil {
			return err
		}
		if i == 0 {
			return errQuit
		}
	}
	return nil
}

func (a *app) orderEntry() error {
	u := a.u
	e := newEntry(u, forms["order"])
	val := func(name string) *field {
		for _, f := range e.fields {
			if f.def.Name == name {
				return f
			}
		}
		return nil
	}
	e.save = func(e *entry) (bool, error) {
		p := stockByCode(val("product").val.Str)
		qty := val("qty")
		text := msg("order.confirm", "n", fmt.Sprint(a.order), "qty", strings.TrimSpace(qty.f.display(qty.val, u.nf())),
			"product", p.Designation, "date", val("delivery").f.display(val("delivery").val, u.nf()))
		i, err := u.alert("question", "", text, []string{"button.yes", "button.no"}, 0, e.draw)
		if err != nil {
			return false, err
		}
		if i != 0 {
			return true, u.message(msg("order.not-saved"))
		}
		n := a.order
		a.order++
		return false, u.message(msg("order.saved", "n", fmt.Sprint(n)))
	}
	return e.run()
}

func (a *app) stockBrowse() error {
	u := a.u
	qf, _ := parseFormat(">>>,>>9", kInt)
	pf, _ := parseFormat(">>9.99", kDec)
	df, _ := parseFormat("99/99/9999", kDate)
	dmy := numFmt{group: '.', point: ',', dateOrder: "dmy"}
	date := func(s string) string {
		v, err := df.parse(s, dmy)
		if err != nil {
			return s
		}
		return df.display(v, u.nf())
	}
	b := &browse{u: u, title: msg("stock.title"), search: 1,
		status: msg("status.browse", "end", u.keys.Label("END-ERROR")),
		cols: []column{
			{Label: msg("stock.col.code"), Width: 6},
			{Label: msg("stock.col.designation"), Width: 26},
			{Label: msg("stock.col.lot"), Width: 10},
			{Label: msg("stock.col.dlc"), Width: 10},
			{Label: msg("stock.col.qty"), Width: 7, Right: true},
			{Label: msg("stock.col.unit"), Width: 5},
		}}
	for _, p := range stock {
		b.rows = append(b.rows, []string{p.Code, p.Designation, p.Lot, date(p.DLC),
			strings.TrimSpace(qf.number(p.Qty, u.nf())), p.Unit})
	}
	b.choose = func(r int) error {
		p := stock[r]
		text := msg("stock.detail", "code", p.Code, "designation", p.Designation, "lot", p.Lot, "dlc", date(p.DLC),
			"qty", strings.TrimSpace(qf.number(p.Qty, u.nf())), "unit", p.Unit, "price", strings.TrimSpace(pf.number(p.Price, u.nf())))
		_, err := u.alert("information", p.Code, text, []string{"button.ok"}, 0, b.draw)
		return err
	}
	return b.run()
}

// page draws a frame of text lines; it returns the first free row.
func (a *app) page(title string, lines []string) (int, error) {
	u := a.u
	if err := u.clear(title); err != nil {
		return 0, err
	}
	top, height := 2, u.frameBottom()-1
	if err := u.box(top, 0, height, u.cols, title); err != nil {
		return 0, err
	}
	row := top + 1
	for _, l := range lines {
		if row >= top+height-1 {
			break
		}
		if err := u.put(row, 2, clip(l, u.cols-4), colorNormal); err != nil {
			return 0, err
		}
		row++
	}
	return row, nil
}

// isBack reports a key that leaves a page or a browse for the menu:
// END-ERROR, UNIX-END (the stty eof character), or BACKSPACE, which
// edits nothing there.
func isBack(k *keyEvent) bool {
	switch k.Fn {
	case "END-ERROR", "UNIX-END", "BACKSPACE":
		return true
	}
	return false
}

// waitEnd waits for a back key (isBack), redrawing after a resize;
// other keys go to onKey (nil: RETURN and GO go back too, the rest
// ring the bell).
func (a *app) waitEnd(draw func() error, onKey func(k *keyEvent) error) error {
	u := a.u
	if err := draw(); err != nil {
		return err
	}
	for {
		if err := u.park(); err != nil {
			return err
		}
		ev, err := u.next()
		if err != nil {
			return err
		}
		if ev.resize {
			if err := draw(); err != nil {
				return err
			}
			continue
		}
		if ev.key == nil {
			continue
		}
		if isBack(ev.key) {
			return nil
		}
		if onKey == nil {
			// A page with nothing to do: RETURN goes back too.
			if ev.key.Fn == "RETURN" || ev.key.Fn == "GO" {
				return nil
			}
			if err := u.bell(); err != nil {
				return err
			}
			continue
		}
		if err := onKey(ev.key); err != nil {
			return err
		}
	}
}

// messageTests are the messages test's steps: a message key, and what
// comes with it.
var messageTests = []struct{ key, with string }{
	{"messages.1", ""}, {"messages.2", ""}, {"messages.3", ""}, {"messages.4", "bell"},
	{"messages.5", ""}, {"messages.6", "pause"}, {"messages.7", ""}, {"messages.8", "two"},
}

func (a *app) messagesTest() error {
	u := a.u
	step := 0
	draw := func() error {
		if _, err := a.page(msg("messages.title"), strings.Split(msg("messages.intro"), "\n")); err != nil {
			return err
		}
		return u.setStatus(msg("status.messages", "go", u.keys.Label("GO"), "end", u.keys.Label("END-ERROR")))
	}
	return a.waitEnd(draw, func(k *keyEvent) error {
		if k.Fn != "RETURN" && k.Fn != "GO" {
			return u.bell()
		}
		t := messageTests[step%len(messageTests)]
		step++
		text := msg(t.key)
		if t.with == "two" {
			text += "\n" + msg("messages.8b")
		}
		if err := u.message(text); err != nil {
			return err
		}
		switch t.with {
		case "bell":
			return u.bell()
		case "pause":
			// PAUSE: "Press space bar to continue." until a key.
			if err := u.setStatus(msg("status.pause")); err != nil {
				return err
			}
			if err := u.park(); err != nil {
				return err
			}
			for {
				ev, err := u.next()
				if err != nil {
					return err
				}
				if ev.resize {
					if err := draw(); err != nil {
						return err
					}
					if err := u.drawMessages(); err != nil {
						return err
					}
					continue
				}
				if ev.key != nil {
					break
				}
			}
			return draw()
		}
		return nil
	})
}

// alertTests are the alert boxes the alerts test shows in turn.
var alertTests = []struct {
	kind    string
	buttons []string
}{
	{"message", []string{"button.ok"}},
	{"question", []string{"button.yes", "button.no"}},
	{"warning", []string{"button.yes", "button.no", "button.cancel"}},
	{"error", []string{"button.ok", "button.cancel"}},
	{"information", []string{"button.retry", "button.cancel"}},
}

func (a *app) alertsTest() error {
	u := a.u
	step := 0
	draw := func() error {
		if _, err := a.page(msg("alerts.title"), strings.Split(msg("alerts.intro"), "\n")); err != nil {
			return err
		}
		return u.setStatus(msg("status.alerts", "go", u.keys.Label("GO"), "end", u.keys.Label("END-ERROR")))
	}
	return a.waitEnd(draw, func(k *keyEvent) error {
		if k.Fn != "RETURN" && k.Fn != "GO" {
			return u.bell()
		}
		t := alertTests[step%len(alertTests)]
		step++
		i, err := u.alert(t.kind, "", msgKey("alerts.text."+t.kind), t.buttons, 0, draw)
		if err != nil {
			return err
		}
		return u.message(msg("alerts.result", "button", msg(t.buttons[i]), "n", fmt.Sprint(i+1)))
	})
}

// keyInspector shows each key: its bytes, its key label and the key
// function the PROTERMCAP entry gives it.
func (a *app) keyInspector() error {
	u := a.u
	var logTop, row int
	draw := func() error {
		t := u.keys
		lines := []string{
			msg("keys.table", "entry", strings.Join(t.Chain, " > "), "term", u.s.Term(), "profile", u.prof.Info().Name, "match", u.match),
			msg("keys.main", "go", strings.Join(t.Labels("GO"), ", "), "end", strings.Join(t.Labels("END-ERROR"), ", "),
				"help", strings.Join(t.Labels("HELP"), ", ")),
		}
		lines = append(lines, strings.Split(msgKey("keys.putty."+t.Name), "\n")...)
		lines = append(lines, "", msg("keys.header"))
		r, err := a.page(msg("keys.title"), lines)
		if err != nil {
			return err
		}
		logTop, row = r, r
		return u.setStatus(msg("status.keys", "end", u.keys.Label("END-ERROR")))
	}
	if err := draw(); err != nil {
		return err
	}
	lastEnd := false
	for {
		if err := u.park(); err != nil {
			return err
		}
		ev, err := u.next()
		if errors.Is(err, errStop) {
			// STOP is shown here, not obeyed.
			err = nil
		}
		if err != nil {
			return err
		}
		if ev.resize {
			if err := draw(); err != nil {
				return err
			}
			continue
		}
		if ev.waiting {
			if err := u.message(msg("keys.waiting", "seq", term.Escape(u.m.Pending()))); err != nil {
				return err
			}
			continue
		}
		k := ev.key
		if k == nil {
			continue
		}
		if err := u.clearMessages(); err != nil {
			return err
		}
		if row >= u.frameBottom() {
			for r := logTop; r < u.frameBottom(); r++ {
				if err := u.put(r, 2, strings.Repeat(" ", u.cols-4), colorNormal); err != nil {
					return err
				}
			}
			row = logTop
		}
		hex := make([]string, len(k.Seq))
		for i, c := range k.Seq {
			hex[i] = fmt.Sprintf("%02x", c)
		}
		fn := k.Fn
		if fn == "" {
			fn = msg("keys.none")
		}
		src := k.Entry
		if k.Cap != "" {
			src = strings.TrimSpace(src + " " + msg("keys.terminfo", "cap", k.Cap, "name", term.KeyName(k.Cap)))
		}
		line := fmt.Sprintf("%-17s %-12s %-13s %-18s %s", clip(strings.Join(hex, " "), 17), clip(term.Escape(k.Seq), 12),
			clip(k.Label, 13), clip(fn, 18), src)
		if err := u.put(row, 2, clip(line, u.cols-4), colorNormal); err != nil {
			return err
		}
		row++
		if k.Fn == "END-ERROR" {
			if lastEnd {
				return nil
			}
			lastEnd = true
			if err := u.message(msg("keys.again", "key", k.Label)); err != nil {
				return err
			}
		} else {
			lastEnd = false
		}
	}
}

// keyTable lists the key functions of the terminal's PROTERMCAP entry
// in a browse.
func (a *app) keyTable() error {
	u := a.u
	t := u.keys
	b := &browse{u: u, title: msg("keytable.title", "entry", t.Name), search: 0,
		status: msg("status.keytable", "end", u.keys.Label("END-ERROR")),
		cols: []column{
			{Label: msg("keytable.col.function"), Width: 20},
			{Label: msg("keytable.col.label"), Width: 18},
			{Label: msg("keytable.col.sequence"), Width: 16},
			{Label: msg("keytable.col.entry"), Width: 10},
		}}
	for _, bd := range t.bindings {
		fn := bd.Fn
		if fn == "" {
			fn = msg("keys.none")
		}
		seq := term.Escape([]byte(bd.Seq))
		if bd.Seq == "" {
			seq = msg("keytable.no-sequence")
		}
		b.rows = append(b.rows, []string{fn, bd.Label, seq, bd.Entry})
	}
	return b.run()
}

// charsetPage shows the accented letters and symbols of French in the
// session's character set, and the frame characters.
func (a *app) charsetPage() error {
	u := a.u
	draw := func() error {
		var lines []string
		cs := u.s.Charset()
		lines = append(lines, msg("charset.current", "charset", cs.Name, "lines", u.o.LineDrawing,
			"term", u.s.Term(), "profile", u.prof.Info().Name, "cols", fmt.Sprint(u.cols), "rows", fmt.Sprint(u.rows)))
		for _, l := range strings.Split(msg("charset.samples"), "\n") {
			lines = append(lines, l)
		}
		var missing []string
		for _, r := range msg("charset.check") {
			if r != ' ' && !cs.Has(r) {
				// By code point: the character itself would be sent
				// as "?" in this very set.
				missing = append(missing, fmt.Sprintf("U+%04X", r))
			}
		}
		if len(missing) > 0 {
			lines = append(lines, msg("charset.missing", "chars", strings.Join(missing, " ")))
		} else {
			lines = append(lines, msg("charset.complete"))
		}
		var hex []string
		sample, _ := cs.EncodeString(msg("charset.byte-sample"))
		for _, c := range sample {
			hex = append(hex, fmt.Sprintf("%02x", c))
		}
		lines = append(lines, msg("charset.bytes", "sample", msg("charset.byte-sample"), "hex", strings.Join(hex, " ")))
		row, err := a.page(msg("charset.title"), lines)
		if err != nil {
			return err
		}
		// A small frame and a tee junction in the configured style.
		if row+4 < u.frameBottom() {
			if err := u.line(row+1, 4, "lqqqwqqqk"); err != nil {
				return err
			}
			if err := u.line(row+2, 4, "x   x   x"); err != nil {
				return err
			}
			if err := u.line(row+3, 4, "tqqqnqqqu"); err != nil {
				return err
			}
			if err := u.line(row+4, 4, "mqqqvqqqj"); err != nil {
				return err
			}
			if err := u.put(row+2, 16, msg("charset.frame"), colorNormal); err != nil {
				return err
			}
		}
		return u.setStatus(msg("status.end", "end", u.keys.Label("END-ERROR")))
	}
	return a.waitEnd(draw, nil)
}
