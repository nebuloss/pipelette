package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/websocket"

	"github.com/nebuloss/pipelette/internal/admin/termclient"
	"github.com/nebuloss/pipelette/internal/auth"
	"github.com/nebuloss/pipelette/internal/charset"
	"github.com/nebuloss/pipelette/internal/logring"
	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/server"
	"github.com/nebuloss/pipelette/internal/store"
)

// Terminal sessions: a terminal the admin UI opened on a server lives in
// pipelette, not in the browser tab. It keeps running when the page is
// left, any number of tabs attach to it (each gets what it printed
// lately, then what comes), and a link names it. It ends when its
// connection does, or when it is closed, and is forgotten then.
//
//	POST   /api/listeners/{id}/terminals  {account?, cols?, rows?}  open one
//	GET    /api/listeners/{id}/terminals  a server's;  GET /api/terminals  all
//	GET    /api/terminals/{tid}            one
//	DELETE /api/terminals/{tid}            close it
//	GET    /api/terminals/{tid}/attach     WebSocket, as the direct terminal's

const (
	// scrollback is what a session keeps of its output for a tab that
	// attaches later.
	scrollback = 256 << 10
	// maxTerminals bounds the sessions open at once.
	maxTerminals = 32
)

type terminals struct {
	mu   sync.Mutex
	byID map[string]*termSession
}

type termSession struct {
	ID       string
	Listener model.Listener
	// Account is the name it is signed in as, if one was chosen.
	Account string
	// Term is the TERM it announces (xterm-256color unless another was
	// chosen), and gives the protocols that negotiate none.
	Term    string
	Opener  string // the browser's address
	Started time.Time

	input  chan []byte
	resize chan termclient.Size
	cancel context.CancelFunc

	mu      sync.Mutex
	size    termclient.Size
	buf     []byte
	viewers map[chan []byte]struct{}
	ended   time.Time
	reason  string
}

// termView is a session as the API shows it.
type termView struct {
	ID          string    `json:"id"`
	ListenerID  int64     `json:"listener_id"`
	ListenerUID string    `json:"listener_uid"`
	Server      string    `json:"server"`
	Account     string    `json:"account,omitempty"`
	Term        string    `json:"term,omitempty"`
	Opener      string    `json:"opener"`
	Started     time.Time `json:"started"`
	Ended       time.Time `json:"ended,omitzero"`
	Reason      string    `json:"reason,omitempty"`
	Viewers     int       `json:"viewers"`
	Cols        int       `json:"cols"`
	Rows        int       `json:"rows"`
}

func (t *termSession) view() termView {
	t.mu.Lock()
	defer t.mu.Unlock()
	return termView{ID: t.ID, ListenerID: t.Listener.ID, ListenerUID: t.Listener.UID, Server: t.Listener.Name,
		Account: t.Account, Term: t.Term, Opener: t.Opener, Started: t.Started, Ended: t.ended, Reason: t.reason,
		Viewers: len(t.viewers), Cols: t.size.Cols, Rows: t.size.Rows}
}

// output is the terminal's output: kept, and sent to every viewer. A
// viewer too slow to keep up is dropped (its tab reattaches).
func (t *termSession) output(b []byte) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, b...)
	if len(t.buf) > scrollback {
		t.buf = append([]byte(nil), t.buf[len(t.buf)-scrollback:]...)
	}
	for v := range t.viewers {
		select {
		case v <- append([]byte(nil), b...):
		default:
			delete(t.viewers, v)
			close(v)
		}
	}
	return nil
}

// end records why it ended and lets the viewers go.
func (t *termSession) end(reason string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.ended, t.reason = time.Now(), reason
	for v := range t.viewers {
		delete(t.viewers, v)
		close(v)
	}
}

// attach adds a viewer: what was printed lately, then a channel of what
// comes, closed when the session ends; nil when it has.
func (t *termSession) attach() ([]byte, chan []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.ended.IsZero() {
		return append([]byte(nil), t.buf...), nil
	}
	v := make(chan []byte, 256)
	if t.viewers == nil {
		t.viewers = map[chan []byte]struct{}{}
	}
	t.viewers[v] = struct{}{}
	return append([]byte(nil), t.buf...), v
}

func (t *termSession) detach(v chan []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, ok := t.viewers[v]; ok {
		delete(t.viewers, v)
		close(v)
	}
}

// list returns the open sessions, of one server (listener > 0) or all,
// the newest first.
func (ts *terminals) list(listener int64) []termView {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	out := []termView{}
	for _, t := range ts.byID {
		v := t.view()
		if listener == 0 || v.ListenerID == listener {
			out = append(out, v)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Started.After(out[j].Started) })
	return out
}

func (ts *terminals) get(id string) (*termSession, error) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	t, ok := ts.byID[id]
	if !ok {
		return nil, store.ErrNotFound
	}
	return t, nil
}

// openTerminal answers POST /api/listeners/{id}/terminals.
func (a *Admin) openTerminal(w http.ResponseWriter, r *http.Request) error {
	id, err := a.pathID(r, "id")
	if err != nil {
		return err
	}
	l, err := a.ctl.Listener(r.Context(), id)
	if err != nil {
		return err
	}
	var in struct {
		Account json.RawMessage `json:"account"` // an id or a UID; none: asks at login
		// Backend: where it lands instead of the account's choice; none:
		// the account's. With its options.
		Backend        string          `json:"backend"`
		BackendOptions json.RawMessage `json:"backend_options"`
		// Term is the TERM the terminal announces; empty: xterm-256color.
		Term string `json:"term"`
		Cols int    `json:"cols"`
		Rows int    `json:"rows"`
	}
	if r.ContentLength != 0 {
		if err := readJSON(r, &in); err != nil {
			return err
		}
	}
	if !termclient.Supports(l.Proto) {
		return &badRequest{msg: fmt.Sprintf("a %s server carries no terminal session: the admin terminal opens %s sessions",
			l.Proto, strings.Join(termclient.Protocols(), ", "))}
	}
	var remote net.Addr = &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)}
	if ap, err := net.ResolveTCPAddr("tcp", r.RemoteAddr); err == nil {
		remote = ap
	}
	user := ""
	if ref := accountRef(in.Account); ref != "" {
		if user, err = a.accountOf(r, l.Listener, ref); err != nil {
			return err
		}
	}
	if in.Backend != "" {
		factory, _, err := plugin.Backends.Lookup(in.Backend)
		if err != nil {
			return &badRequest{msg: err.Error()}
		}
		if _, err := factory(in.BackendOptions); err != nil {
			return &badRequest{msg: fmt.Sprintf("backend %s: %v", in.Backend, err)}
		}
	}
	termType := strings.TrimSpace(in.Term)
	if termType == "" {
		termType = termclient.TermType
	}
	// The terminal type must be one the web terminal can be on this
	// protocol (a block display needs records).
	if err := termclient.Check(l.Proto, termType); err != nil {
		return &badRequest{msg: err.Error()}
	}
	tid := store.NewUID()
	// Marked as the admin terminal's, with its id: its session is listed
	// as this terminal (sessions.go); with a user, signed in already; its
	// TERM for the protocols that negotiate none.
	// The terminal follows the session's character set: the browser
	// shows UTF-8 whatever the server sends.
	var cs atomic.Pointer[charset.Set]
	remote = &auth.SignedInAddr{Addr: remote, User: user, Term: termType, Terminal: tid, Backend: in.Backend, BackendOptions: in.BackendOptions,
		OnCharset: func(s *charset.Set) { cs.Store(s) }}
	if len(a.terms.list(0)) >= maxTerminals {
		writeError(w, http.StatusConflict, "unavailable", "too many terminals open: close some first")
		return nil
	}
	conn, err := a.ctl.Connect(l.Name, remote)
	switch {
	case errors.Is(err, server.ErrNotRunning), errors.Is(err, server.ErrFull), errors.Is(err, server.ErrAllFull):
		writeError(w, http.StatusConflict, "unavailable", err.Error())
		return nil
	case err != nil:
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	t := &termSession{
		ID: tid, Listener: l.Listener, Term: termType, Account: user, Opener: r.RemoteAddr, Started: time.Now(),
		input: make(chan []byte, 64), resize: make(chan termclient.Size, 4), cancel: cancel,
		size: termclient.Size{Cols: clampInt(in.Cols, 80), Rows: clampInt(in.Rows, 24)},
	}
	a.terms.mu.Lock()
	a.terms.byID[t.ID] = t
	a.terms.mu.Unlock()
	a.log.Info("Opened an admin terminal", "terminal", t.ID, "listener", l.Name, "listener_id", l.ID, "account", user, "remote", r.RemoteAddr)
	go func() {
		err := termclient.Run(ctx, l.Proto, conn, termclient.Term{
			Input: t.input, Resize: t.resize, Size: t.size, User: user, Output: t.output, TermType: t.Term,
			Charset: cs.Load, CodePage: codePage(l.Listener),
		})
		reason := "connection closed"
		if err != nil && ctx.Err() == nil {
			reason = err.Error()
		} else if ctx.Err() != nil {
			reason = "closed from the admin UI"
		}
		t.end(reason)
		// Ended, it is not listed: its tabs have been told why.
		a.terms.mu.Lock()
		delete(a.terms.byID, t.ID)
		a.terms.mu.Unlock()
		a.log.Info("Closed an admin terminal", "terminal", t.ID, "listener", l.Name, "listener_id", l.ID, "reason", reason)
	}()
	return writeJSON(w, http.StatusCreated, t.view())
}

// accountRef reads the "account" field: a number or a string.
func accountRef(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var n json.Number
	if json.Unmarshal(raw, &n) == nil {
		return n.String()
	}
	return string(raw)
}

// accountOf is the name of the account ref names, which must be the
// listener's.
func (a *Admin) accountOf(r *http.Request, l model.Listener, ref string) (string, error) {
	id, err := a.idOf(r, store.Accounts, ref)
	if err != nil {
		return "", err
	}
	acc, err := a.ctl.Account(r.Context(), id)
	if err != nil {
		return "", err
	}
	if acc.Listener != l.ID {
		return "", &badRequest{msg: "that account is not one of this server's"}
	}
	return acc.Name, nil
}

// listTerminals answers GET /api/terminals and /api/listeners/{id}/terminals.
func (a *Admin) listTerminals(w http.ResponseWriter, r *http.Request) error {
	var listener int64
	if r.PathValue("id") != "" {
		id, err := a.pathID(r, "id")
		if err != nil {
			return err
		}
		if _, err := a.ctl.Listener(r.Context(), id); err != nil {
			return err
		}
		listener = id
	}
	return writeJSON(w, http.StatusOK, a.terms.list(listener))
}

func (a *Admin) getTerminal(w http.ResponseWriter, r *http.Request) error {
	t, err := a.terms.get(r.PathValue("tid"))
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, t.view())
}

// closeTerminal ends a session.
func (a *Admin) closeTerminal(w http.ResponseWriter, r *http.Request) error {
	t, err := a.terms.get(r.PathValue("tid"))
	if err != nil {
		return err
	}
	t.cancel()
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// attachTerminal answers GET /api/terminals/{tid}/attach: a WebSocket that
// gets what the session printed lately, then its output; what it sends
// is typed in the session. Messages as termMsg.
func (a *Admin) attachTerminal(w http.ResponseWriter, r *http.Request) error {
	if crossSite(r) || r.Header.Get("Origin") == "" {
		writeError(w, http.StatusForbidden, "cross_site", "request from another site refused")
		return nil
	}
	if readOnly(r) {
		writeError(w, http.StatusForbidden, "forbidden", "a read token cannot type into a terminal: watch its session instead")
		return nil
	}
	t, err := a.terms.get(r.PathValue("tid"))
	if err != nil {
		return err
	}
	ws := websocket.Server{
		Handshake: func(*websocket.Config, *http.Request) error { return nil },
		Handler: func(ws *websocket.Conn) {
			defer ws.Close()
			ws.PayloadType = websocket.BinaryFrame
			past, live := t.attach()
			if len(past) > 0 && websocket.Message.Send(ws, past) != nil {
				t.detach(live)
				return
			}
			gone := make(chan struct{})
			go func() {
				defer close(gone)
				for {
					var m termMsg
					if err := websocket.JSON.Receive(ws, &m); err != nil {
						return
					}
					switch m.T {
					case "d":
						select {
						case t.input <- []byte(m.D):
						default: // the session is not reading: dropped
						}
					case "r":
						size := termclient.Size{Cols: clampInt(m.Cols, 80), Rows: clampInt(m.Rows, 24)}
						t.mu.Lock()
						t.size = size
						t.mu.Unlock()
						select {
						case t.resize <- size:
						default:
						}
					}
				}
			}()
			if live != nil {
			relay:
				for {
					select {
					case b, ok := <-live:
						if !ok {
							break relay
						}
						if websocket.Message.Send(ws, b) != nil {
							t.detach(live)
							return
						}
					case <-gone:
						t.detach(live)
						return
					}
				}
			}
			v := t.view()
			reason := v.Reason
			if v.Ended.IsZero() {
				reason = "this tab fell behind: reattach"
			}
			end, _ := json.Marshal(map[string]string{"t": "x", "reason": reason})
			websocket.Message.Send(ws, string(end))
		},
	}
	ws.ServeHTTP(w, r)
	return nil
}

// listLogs answers GET /api/logs and /api/listeners/{id}/logs: the latest
// log records, newest first. ?level= the lowest kept (debug, info, warn,
// error; default debug), ?limit= (default 500, at most 5000), ?after= a
// sequence number, for only what is newer, ?q= text in the message or an
// attribute.
func (a *Admin) listLogs(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	f := logring.Filter{Min: slog.LevelDebug, Limit: 500}
	if s := q.Get("level"); s != "" {
		if err := f.Min.UnmarshalText([]byte(s)); err != nil {
			return &badRequest{msg: "level: use debug, info, warn or error"}
		}
	}
	if n, err := strconv.Atoi(q.Get("limit")); err == nil && n > 0 {
		f.Limit = min(n, 5000)
	}
	if n, err := strconv.ParseUint(q.Get("after"), 10, 64); err == nil {
		f.After = n
	}
	if r.PathValue("id") != "" {
		id, err := a.pathID(r, "id")
		if err != nil {
			return err
		}
		l, err := a.ctl.Listener(r.Context(), id)
		if err != nil {
			return err
		}
		f.Attr, f.Value = "listener_id", strconv.FormatInt(l.ID, 10)
	}
	text := strings.ToLower(q.Get("q"))
	recs := a.logs.Records(logring.Filter{Min: f.Min, Attr: f.Attr, Value: f.Value, After: f.After})
	out := []logring.Record{}
	for _, rec := range recs {
		if text != "" && !matches(rec, text) {
			continue
		}
		out = append(out, rec)
		if len(out) >= f.Limit {
			break
		}
	}
	return writeJSON(w, http.StatusOK, out)
}

func matches(rec logring.Record, text string) bool {
	if strings.Contains(strings.ToLower(rec.Msg), text) {
		return true
	}
	for k, v := range rec.Attrs {
		if strings.Contains(strings.ToLower(k+"="+v), text) {
			return true
		}
	}
	return false
}

// codePage is the EBCDIC code page a telnet server's IBM terminals use
// (its option code_page), so the admin terminal reads and types in it;
// "" for the default.
func codePage(l model.Listener) string {
	var o struct {
		CodePage string `json:"code_page"`
	}
	if l.Proto != "telnet" || len(l.Options) == 0 || json.Unmarshal(l.Options, &o) != nil {
		return ""
	}
	return o.CodePage
}
