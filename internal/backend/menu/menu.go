// Package menu is the full-screen test menu backend: it lists the test
// screens and draws them through the session's terminal profile, and
// offers a key inspector, terminal identification and the session's
// negotiated details. Its texts are in text/menu.json.
package menu

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/nebuloss/pipelette/internal/charset"
	"github.com/nebuloss/pipelette/internal/ldisc"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/screens"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/term"
	"github.com/nebuloss/pipelette/internal/term/screen"
)

//go:embed res/text/menu.json
var textJSON []byte

type texts struct {
	Title           string            `json:"title"`
	Status          string            `json:"status"`
	Exact           string            `json:"exact"`
	Fallback        string            `json:"fallback"`
	Unknown         string            `json:"unknown"`
	Help            string            `json:"help"`
	Needs           string            `json:"needs"`
	Items           map[string]string `json:"items"`
	Footer          string            `json:"footer"`
	DrawnAnyway     string            `json:"drawn_anyway"`
	Unsupported     string            `json:"unsupported"`
	KeysHelp        string            `json:"keys_help"`
	IdentifySent    string            `json:"identify_sent"`
	IdentifyReply   string            `json:"identify_reply"`
	IdentifyNone    string            `json:"identify_none"`
	IdentifyMatches string            `json:"identify_matches"`
	IdentifyNoMatch string            `json:"identify_nomatch"`
	IdentifyDA2     string            `json:"identify_da2"`
	InfoTitle       string            `json:"info_title"`
}

var txt = func() texts {
	var t texts
	dec := json.NewDecoder(strings.NewReader(string(textJSON)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&t); err != nil {
		panic("menu: text/menu.json: " + err.Error())
	}
	return t
}()

// Options are "backend_options".
type Options struct {
	// FallbackTerm is used when the session's TERM matches no profile.
	FallbackTerm string `json:"fallback_term,omitempty"`
	// IdentifyTimeoutMs bounds the wait for an identification reply.
	IdentifyTimeoutMs int `json:"identify_timeout_ms,omitempty"`
	// EscTimeoutMs is how long a lone ESC waits for the rest of a sequence.
	EscTimeoutMs int `json:"esc_timeout_ms,omitempty"`
}

// optionsJSON describes the options for the admin UI.
//
//go:embed res/options.json
var optionsJSON []byte

func init() {
	plugin.Backends.Register(plugin.Info{
		Name:      "menu",
		Summary:   "full-screen test menu: test screens, key inspector, terminal identification",
		Reference: "built-in; screens listed under \"test screen\"",
		Maturity:  plugin.Experimental,
		Options:   plugin.MustFields(optionsJSON),
		Landing: &plugin.Landing{
			Title:  "Test menu",
			Phrase: "the test menu",
			Group:  plugin.GroupFullScreen,
			Device: plugin.DeviceStream,
		},
	}, func(raw json.RawMessage) (plugin.Backend, error) {
		o := Options{FallbackTerm: "vt100", IdentifyTimeoutMs: 1500, EscTimeoutMs: 50}
		if err := plugin.DecodeOptions(raw, &o); err != nil {
			return nil, err
		}
		if p, _ := term.LookupStream(o.FallbackTerm); p == nil {
			return nil, fmt.Errorf("fallback_term %q: no such terminal profile", o.FallbackTerm)
		}
		if o.IdentifyTimeoutMs <= 0 || o.EscTimeoutMs <= 0 {
			return nil, errors.New("timeouts must be positive")
		}
		return &Backend{o: o}, nil
	})
}

// Backend is the menu backend.
type Backend struct{ o Options }

type item struct {
	key    string
	label  string
	screen *screens.Screen
	action string
}

type menu struct {
	o       Options
	ctx     context.Context
	s       *session.Session
	prof    term.Profile
	match   string
	dec     *term.Decoder
	input   chan []byte
	pending []term.Key
	w       screen.Writer
	items   []item
	sel     int
}

// errQuit ends the menu.
var errQuit = errors.New("quit")

// Run shows the menu until the user quits or the session ends.
func (b *Backend) Run(ctx context.Context, s *session.Session) error {
	ld := s.LD()
	saved := ld.Modes()
	defer ld.SetModes(saved)
	ld.SetModes(ldisc.MakeRaw(saved))

	m := &menu{o: b.o, ctx: ctx, s: s, input: make(chan []byte, 16)}
	m.pickProfile()
	m.buildItems()
	go m.readLoop()
	// Keypad transmit mode, as curses' keypad() sets it: the profile's key
	// strings are those the terminal sends in it, and some terminals (HP
	// 2392A) send no cursor or editing key at all without it.
	m.keypad("smkx")
	defer func() {
		if m.w != nil {
			m.w.ResetAttr()
			m.w.Clear()
			m.w.Flush()
		}
		m.keypad("rmkx")
	}()
	for {
		err := m.mainMenu()
		if errors.Is(err, errQuit) || errors.Is(err, errGone) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func (m *menu) pickProfile() {
	p, exact := term.LookupStream(m.s.Term())
	switch {
	case p == nil:
		p, _ = term.LookupStream(m.o.FallbackTerm)
		m.match = txt.Unknown
	case exact:
		m.match = txt.Exact
	default:
		m.match = txt.Fallback
	}
	m.prof = p
	m.dec = p.NewDecoder()
	m.s.SetFact("menu.profile", p.Info().Name)
	m.newWriter()
}

// keypad sends smkx or rmkx, if the profile has it.
func (m *menu) keypad(capName string) {
	if v, ok := m.prof.Capability(capName); ok && v != "" {
		m.s.Write([]byte(v))
	}
}

func (m *menu) newWriter() {
	z := m.s.Size()
	m.w = m.prof.NewWriter(m.s, z.Cols, z.Rows)
}

func (m *menu) buildItems() {
	letters := "abcdefghijklmnoprstuvwxyz"
	for i, sc := range screens.Sorted() {
		if i >= len(letters) {
			break
		}
		m.items = append(m.items, item{key: string(letters[i]), label: sc.Title, screen: sc})
	}
	for _, a := range []struct{ key, action string }{{"1", "info"}, {"2", "keys"}, {"3", "identify"}, {"0", "quit"}} {
		m.items = append(m.items, item{key: a.key, label: txt.Items[a.action], action: a.action})
	}
}

// readLoop is the only reader of the session while the menu runs.
func (m *menu) readLoop() {
	buf := make([]byte, 1024)
	for {
		n, err := m.s.Read(buf)
		if n > 0 {
			select {
			case m.input <- append([]byte(nil), buf[:n]...):
			case <-m.s.Done():
				return
			}
		}
		if err != nil && !errors.Is(err, ldisc.ErrInterrupted) {
			close(m.input)
			return
		}
	}
}

var errGone = errors.New("session ended")

// event is a key, a resize, or a timeout.
type event struct {
	key     *term.Key
	resize  bool
	timeout bool
	raw     []byte
}

// next waits for a key or a resize; with a timeout it may also return
// event.timeout. raw is set when raw bytes are wanted (identification).
func (m *menu) next(timeout time.Duration, wantRaw bool) (event, error) {
	if !wantRaw && len(m.pending) > 0 {
		k := m.pending[0]
		m.pending = m.pending[1:]
		return event{key: &k}, nil
	}
	var deadline <-chan time.Time
	if timeout > 0 {
		deadline = time.After(timeout)
	}
	for {
		var escTimer <-chan time.Time
		if m.dec.Pending() {
			escTimer = time.After(time.Duration(m.o.EscTimeoutMs) * time.Millisecond)
		}
		select {
		case b, ok := <-m.input:
			if !ok {
				return event{}, errGone
			}
			if wantRaw {
				return event{raw: b}, nil
			}
			m.pending = append(m.pending, m.dec.Feed(b)...)
		case <-escTimer:
			m.pending = append(m.pending, m.dec.Flush()...)
		case e := <-m.s.Events():
			if e.Kind == session.EventResize {
				m.newWriter()
				return event{resize: true}, nil
			}
			continue
		case <-deadline:
			return event{timeout: true}, nil
		case <-m.s.Done():
			return event{}, errGone
		case <-m.ctx.Done():
			return event{}, errGone
		}
		if len(m.pending) > 0 {
			k := m.pending[0]
			m.pending = m.pending[1:]
			return event{key: &k}, nil
		}
	}
}

// ignoreUnsupported drops ErrUnsupported: the menu draws what it can.
func ignoreUnsupported(err error) error {
	if errors.Is(err, screen.ErrUnsupported) {
		return nil
	}
	return err
}

func (m *menu) line(row int, text string, a *screen.Attr) error {
	w := m.w
	if err := ignoreUnsupported(w.Move(row, 0)); err != nil {
		return err
	}
	if a != nil {
		if err := ignoreUnsupported(w.SetAttr(*a)); err != nil {
			return err
		}
	}
	cols, _ := w.Size()
	if len([]rune(text)) > cols-1 {
		text = string([]rune(text)[:cols-1])
	}
	if err := w.Text(text); err != nil {
		return err
	}
	if a != nil {
		if err := ignoreUnsupported(w.ResetAttr()); err != nil {
			return err
		}
	}
	return ignoreUnsupported(w.ClearToEOL())
}

func (m *menu) drawMenu() error {
	w := m.w
	cols, rows := w.Size()
	if err := ignoreUnsupported(w.ResetAttr()); err != nil {
		return err
	}
	if err := ignoreUnsupported(w.Clear()); err != nil {
		return err
	}
	if err := m.line(0, txt.Title, &screen.Attr{Bold: true}); err != nil {
		return err
	}
	status := fmt.Sprintf(txt.Status, m.s.Term(), m.prof.Info().Name, m.match, cols, rows, m.s.Protocol())
	if err := m.line(1, status, nil); err != nil {
		return err
	}
	// Show a window of items around the selection if the screen is short.
	first, room := 0, max(1, rows-4)
	if m.sel >= room {
		first = m.sel - room + 1
	}
	for i := first; i < len(m.items) && i-first < room; i++ {
		it := m.items[i]
		label := fmt.Sprintf("  %s  %s", it.key, it.label)
		if it.screen != nil {
			if miss := it.screen.Missing(w); len(miss) > 0 {
				label += " " + fmt.Sprintf(txt.Needs, strings.Join(miss, ", "))
			}
		}
		var a *screen.Attr
		if i == m.sel {
			label = ">" + label[1:]
			a = &screen.Attr{Reverse: true}
		}
		if err := m.line(3+i-first, label, a); err != nil {
			return err
		}
	}
	if err := m.line(rows-1, txt.Help, nil); err != nil {
		return err
	}
	return w.Flush()
}

func (m *menu) mainMenu() error {
	if err := m.drawMenu(); err != nil {
		return err
	}
	for {
		ev, err := m.next(0, false)
		if err != nil {
			return err
		}
		if ev.resize {
			return m.drawMenu()
		}
		k := ev.key
		if k == nil {
			continue
		}
		switch {
		case arrow(k, "kcuu1", 'A'):
			m.sel = (m.sel + len(m.items) - 1) % len(m.items)
		case arrow(k, "kcud1", 'B'):
			m.sel = (m.sel + 1) % len(m.items)
		case len(k.Seq) == 1 && (k.Seq[0] == '\r' || k.Seq[0] == '\n'):
			return m.activate(m.items[m.sel])
		case len(k.Seq) == 1 && k.Seq[0] == 0x0c:
		case k.Rune == 'q' || k.Rune == 'Q' || (len(k.Seq) == 1 && k.Seq[0] == 0x04):
			return errQuit
		default:
			for i, it := range m.items {
				if k.Rune != 0 && string(k.Rune) == it.key {
					m.sel = i
					return m.activate(it)
				}
			}
			continue
		}
		if err := m.drawMenu(); err != nil {
			return err
		}
	}
}

// arrow reports whether k is the arrow key cap: the profile's own
// sequence, or any common one (CSI, SS3, VT52), since the terminal on the
// other end may not be the one its TERM names (a forced or chosen type),
// or may be in the other cursor key mode.
func arrow(k *term.Key, cap string, final byte) bool {
	if k.Cap == cap {
		return true
	}
	s := string(k.Seq)
	return s == "\x1b["+string(final) || s == "\x1bO"+string(final) || s == "\x1b"+string(final)
}

func (m *menu) activate(it item) error {
	switch {
	case it.screen != nil:
		return m.showScreen(it.screen)
	case it.action == "info":
		return m.showInfo()
	case it.action == "keys":
		return m.keyInspector()
	case it.action == "identify":
		return m.identify()
	}
	return errQuit
}

// cleanup leaves the terminal in a known state after a screen.
func (m *menu) cleanup() error {
	w := m.w
	for _, err := range []error{w.ResetAttr(), w.SetCharset(screen.ASCII), w.ResetScrollRegion()} {
		if err := ignoreUnsupported(err); err != nil {
			return err
		}
	}
	return nil
}

func (m *menu) waitAnyKey(redraw func() error) error {
	for {
		ev, err := m.next(0, false)
		if err != nil {
			return err
		}
		if ev.resize {
			if err := redraw(); err != nil {
				return err
			}
			continue
		}
		if ev.key != nil {
			return m.cleanup()
		}
	}
}

func (m *menu) showScreen(sc *screens.Screen) error {
	draw := func() error {
		if err := m.cleanup(); err != nil {
			return err
		}
		res, err := screens.DrawIn(m.w, sc, m.s.Charset())
		if err != nil {
			return err
		}
		if err := m.cleanup(); err != nil {
			return err
		}
		_, rows := m.w.Size()
		var notes []string
		if miss := sc.Missing(m.w); len(miss) > 0 {
			notes = append(notes, fmt.Sprintf(txt.DrawnAnyway, m.prof.Info().Name, strings.Join(miss, ", ")))
		}
		if len(res.Unsupported) > 0 {
			notes = append(notes, fmt.Sprintf(txt.Unsupported, m.prof.Info().Name, strings.Join(res.Unsupported, ", ")))
		}
		notes = append(notes, txt.Footer)
		start := max(0, rows-len(notes))
		for i, n := range notes {
			if err := m.line(start+i, n, &screen.Attr{Reverse: true}); err != nil {
				return err
			}
		}
		return m.w.Flush()
	}
	if err := draw(); err != nil {
		return err
	}
	return m.waitAnyKey(draw)
}

func (m *menu) page(title string, lines []string) error {
	draw := func() error {
		if err := ignoreUnsupported(m.w.Clear()); err != nil {
			return err
		}
		if err := m.line(0, title, &screen.Attr{Bold: true}); err != nil {
			return err
		}
		_, rows := m.w.Size()
		for i, l := range lines {
			if 2+i >= rows-1 {
				break
			}
			if err := m.line(2+i, l, nil); err != nil {
				return err
			}
		}
		if err := m.line(rows-1, txt.Footer, &screen.Attr{Reverse: true}); err != nil {
			return err
		}
		return m.w.Flush()
	}
	if err := draw(); err != nil {
		return err
	}
	return m.waitAnyKey(draw)
}

func (m *menu) showInfo() error {
	s := m.s
	z := s.Size()
	lines := []string{
		fmt.Sprintf("%-18s %s", "protocol", s.Protocol()),
		fmt.Sprintf("%-18s %s", "user", s.User()),
		fmt.Sprintf("%-18s %s", "TERM", s.Term()),
		fmt.Sprintf("%-18s %s (%s)", "profile", m.prof.Info().Name, m.match),
		fmt.Sprintf("%-18s %s", "charset", charsetFact(s)),
		fmt.Sprintf("%-18s %d x %d (%d x %d pixels)", "size", z.Cols, z.Rows, z.XPixels, z.YPixels),
	}
	if sp := s.Speed(); sp.Tx != 0 || sp.Rx != 0 {
		lines = append(lines, fmt.Sprintf("%-18s %d / %d bps", "speed", sp.Tx, sp.Rx))
	}
	for _, f := range s.Facts() {
		lines = append(lines, fmt.Sprintf("%-18s %s", f.Key, f.Value))
	}
	for k, v := range s.Env() {
		lines = append(lines, fmt.Sprintf("%-18s %s", "env "+k, v))
	}
	return m.page(txt.InfoTitle, lines)
}

func (m *menu) keyInspector() error {
	_, rows := m.w.Size()
	row := 2
	redraw := func() error {
		_, rows = m.w.Size()
		row = 2
		if err := ignoreUnsupported(m.w.Clear()); err != nil {
			return err
		}
		if err := m.line(0, txt.KeysHelp, &screen.Attr{Bold: true}); err != nil {
			return err
		}
		return m.w.Flush()
	}
	if err := redraw(); err != nil {
		return err
	}
	lastQ := false
	for {
		ev, err := m.next(0, false)
		if err != nil {
			return err
		}
		if ev.resize {
			if err := redraw(); err != nil {
				return err
			}
			continue
		}
		k := ev.key
		if k == nil {
			continue
		}
		if k.Rune == 'q' {
			if lastQ {
				return nil
			}
			lastQ = true
		} else {
			lastQ = false
		}
		if row >= rows-1 {
			if err := redraw(); err != nil {
				return err
			}
		}
		// The bytes on the wire: the key's, in the session's set.
		cs := m.s.Charset()
		wire, _ := cs.Encode(nil, k.Seq)
		hex := make([]string, len(wire))
		for i, c := range wire {
			hex[i] = fmt.Sprintf("%02x", c)
		}
		text := fmt.Sprintf("%-22s %-20s %s", k.Name(), term.Escape(wire), strings.Join(hex, " "))
		if d := charset.Describe(wire, cs); len(d) > 0 {
			text = fmt.Sprintf("%-22s %s", k.Name(), strings.Join(d, "; "))
		}
		if err := m.line(row, text, nil); err != nil {
			return err
		}
		row++
		if err := m.w.Flush(); err != nil {
			return err
		}
	}
}

// ask sends a query and collects the reply until it looks complete or
// the timeout passes.
func (m *menu) ask(query string, done func(string) bool) (string, error) {
	// Discard keys typed before the question.
	m.pending = nil
	if _, err := m.s.Write([]byte(query)); err != nil {
		return "", err
	}
	var reply []byte
	deadline := time.Now().Add(time.Duration(m.o.IdentifyTimeoutMs) * time.Millisecond)
	for {
		left := time.Until(deadline)
		if left <= 0 {
			return string(reply), nil
		}
		ev, err := m.next(left, true)
		if err != nil {
			return "", err
		}
		if ev.timeout {
			return string(reply), nil
		}
		reply = append(reply, ev.raw...)
		if done(string(reply)) {
			return string(reply), nil
		}
	}
}

func (m *menu) identify() error {
	query := m.prof.Identity().Query
	if query == "" {
		query = "\x1b[c"
	}
	timeout := time.Duration(m.o.IdentifyTimeoutMs) * time.Millisecond
	lines := []string{fmt.Sprintf(txt.IdentifySent, term.Escape([]byte(query)))}
	reply, err := m.ask(query, func(r string) bool {
		// A DA reply ends with c, a VT52 one is ESC / x, an HP terminal
		// ID (ESC * s ^) is a block ended by CR.
		return strings.HasSuffix(r, "c") || (strings.HasPrefix(r, "\x1b/") && len(r) >= 3) ||
			strings.HasSuffix(r, "\r")
	})
	if err != nil {
		return err
	}
	if reply == "" {
		lines = append(lines, fmt.Sprintf(txt.IdentifyNone, timeout))
	} else {
		lines = append(lines, fmt.Sprintf(txt.IdentifyReply, term.Escape([]byte(reply))))
		for _, d := range term.DescribeDA1(reply) {
			lines = append(lines, "  "+d)
		}
		if ids := term.Identify(reply); len(ids) > 0 {
			lines = append(lines, fmt.Sprintf(txt.IdentifyMatches, strings.Join(ids, ", ")))
		} else {
			lines = append(lines, txt.IdentifyNoMatch)
		}
		m.s.SetFact("menu.identify", term.Escape([]byte(reply)))
	}
	if q2, ok := m.prof.Capability("XDA2"); ok {
		r2, err := m.ask(q2, func(r string) bool { return strings.HasSuffix(r, "c") })
		if err != nil {
			return err
		}
		if r2 != "" {
			lines = append(lines, fmt.Sprintf(txt.IdentifyDA2, term.Escape([]byte(r2))))
		}
	}
	return m.page(txt.Items["identify"], lines)
}

// charsetFact is the session's character set for the information page.
func charsetFact(s *session.Session) string {
	missing, undefined := s.CharsetCounts()
	return charset.Summary(s.Charset(), missing, undefined)
}
