package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"time"

	"golang.org/x/net/websocket"

	"github.com/nebuloss/pipelette/internal/auth"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/store"
)

// Live sessions: every session open on a server now — a client's (PuTTY,
// ssh...) or an admin terminal's — to list, watch and close.
//
//	GET    /api/listeners/{id}/sessions  a server's, oldest first
//	GET    /api/sessions/{sid}           one
//	DELETE /api/sessions/{sid}           close it (the client is disconnected)
//	GET    /api/sessions/{sid}/watch     WebSocket, read only: what the
//	                                     session sent its client lately, then
//	                                     what it sends
//
// An admin terminal is listed by its terminal id (`terminal`), which
// attaches to it read-write (terminals.go); before its protocol has made a
// session (SSH asking "login as:"), it is listed all the same.

type sessionView struct {
	// ID is the session's number; 0 for an admin terminal not yet in.
	ID          uint64 `json:"id"`
	Terminal    string `json:"terminal,omitempty"`
	ListenerUID string `json:"listener_uid"`
	Server      string `json:"server"`
	Protocol    string `json:"protocol"`
	User        string `json:"user,omitempty"`
	Remote      string `json:"remote"`
	// Local is the server's address it came in on (one of its addresses;
	// the proxy's, with the server's port, through a tunnel).
	Local string `json:"local,omitempty"`
	Term  string `json:"term,omitempty"`
	// RequestedTerm is the TERM the client asked for, when it differs or
	// the server forces its own.
	RequestedTerm string `json:"requested_term,omitempty"`
	// Charset is the character set the session sends and reads (a
	// charset id); CharsetMissing counts the characters sent as '?',
	// CharsetUndefined the bytes received that the set leaves undefined.
	Charset          string    `json:"charset"`
	CharsetMissing   int64     `json:"charset_missing,omitempty"`
	CharsetUndefined int64     `json:"charset_undefined,omitempty"`
	Cols             int       `json:"cols"`
	Rows             int       `json:"rows"`
	Started          time.Time `json:"started"`
	// Proxy and ProxyUID name the proxy server the session came through;
	// absent for a direct one.
	Proxy    string `json:"proxy,omitempty"`
	ProxyUID string `json:"proxy_uid,omitempty"`
}

// through fills in the proxy server a session came through, by its name now.
func (a *Admin) through(ctx context.Context, v *sessionView) {
	if v.ID == 0 {
		return
	}
	if id := a.ctl.Through(v.ID); id != 0 {
		if l, err := a.ctl.Listener(ctx, id); err == nil {
			v.Proxy, v.ProxyUID = l.Name, l.UID
		}
	}
}

func viewOfSession(s *session.Session, uid string) sessionView {
	v := sessionView{ID: s.ID(), ListenerUID: uid, Server: s.Listener(), Protocol: s.Protocol(), User: s.User(),
		Term: s.Term(), RequestedTerm: s.RequestedTerm(), Started: s.Started()}
	if r := s.Remote(); r != nil {
		if a, ok := r.(*auth.SignedInAddr); ok {
			v.Terminal = a.Terminal
			v.Remote = a.Addr.String()
		} else {
			v.Remote = r.String()
		}
	}
	if l := s.Local(); l != nil {
		v.Local = l.String()
	}
	z := s.Size()
	v.Cols, v.Rows = z.Cols, z.Rows
	v.Charset = s.Charset().ID
	v.CharsetMissing, v.CharsetUndefined = s.CharsetCounts()
	return v
}

func (a *Admin) listSessions(w http.ResponseWriter, r *http.Request) error {
	id, err := a.pathID(r, "id")
	if err != nil {
		return err
	}
	l, err := a.ctl.Listener(r.Context(), id)
	if err != nil {
		return err
	}
	out := []sessionView{}
	seen := map[string]bool{}
	for _, s := range a.ctl.Sessions(l.Name) {
		v := viewOfSession(s, l.UID)
		v.Server = l.Name // its name now
		a.through(r.Context(), &v)
		out = append(out, v)
		if v.Terminal != "" {
			seen[v.Terminal] = true
		}
	}
	// Admin terminals whose protocol has made no session yet.
	for _, t := range a.terms.list(l.ID) {
		if !seen[t.ID] {
			out = append(out, sessionView{Terminal: t.ID, ListenerUID: l.UID, Server: l.Name, Protocol: l.Proto,
				User: t.Account, Remote: t.Opener, Cols: t.Cols, Rows: t.Rows, Started: t.Started})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Started.Before(out[j].Started) })
	return writeJSON(w, http.StatusOK, out)
}

// liveSession is the session the path names.
func (a *Admin) liveSession(r *http.Request) (*session.Session, error) {
	id, err := strconv.ParseUint(r.PathValue("sid"), 10, 64)
	if err != nil {
		return nil, store.ErrNotFound
	}
	s := a.ctl.Session(id)
	if s == nil {
		return nil, store.ErrNotFound
	}
	return s, nil
}

func (a *Admin) getLiveSession(w http.ResponseWriter, r *http.Request) error {
	s, err := a.liveSession(r)
	if err != nil {
		return err
	}
	v := viewOfSession(s, "")
	// By id: the name the session was given may be an old one.
	if l, err := a.ctl.Listener(r.Context(), s.ListenerID()); err == nil {
		v.ListenerUID, v.Server = l.UID, l.Name
	}
	a.through(r.Context(), &v)
	return writeJSON(w, http.StatusOK, v)
}

func (a *Admin) closeSession(w http.ResponseWriter, r *http.Request) error {
	s, err := a.liveSession(r)
	if err != nil {
		return err
	}
	if v := viewOfSession(s, ""); v.Terminal != "" {
		if t, err := a.terms.get(v.Terminal); err == nil {
			t.cancel()
		}
	}
	a.log.Info("Closed a session from the admin UI", "listener", s.Listener(), "listener_id", s.ListenerID(), "session", s.ID())
	s.Close("closed from the admin UI")
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// watchSession answers GET /api/sessions/{sid}/watch: read only; what the
// watcher sends is ignored. Ends with {"t":"x","reason"} as a terminal's.
func (a *Admin) watchSession(w http.ResponseWriter, r *http.Request) error {
	if crossSite(r) || r.Header.Get("Origin") == "" {
		writeError(w, http.StatusForbidden, "cross_site", "request from another site refused")
		return nil
	}
	s, err := a.liveSession(r)
	if err != nil {
		return err
	}
	ws := websocket.Server{
		Handshake: func(*websocket.Config, *http.Request) error { return nil },
		Handler: func(ws *websocket.Conn) {
			defer ws.Close()
			ws.PayloadType = websocket.BinaryFrame
			past, live, stop := s.Watch()
			defer stop()
			gone := make(chan struct{})
			go func() {
				defer close(gone)
				var m termMsg
				for websocket.JSON.Receive(ws, &m) == nil {
				}
			}()
			if len(past) > 0 && websocket.Message.Send(ws, past) != nil {
				return
			}
			reason := "session ended"
			if live != nil {
			relay:
				for {
					select {
					case b, ok := <-live:
						if !ok {
							break relay
						}
						if websocket.Message.Send(ws, b) != nil {
							return
						}
					case <-gone:
						return
					}
				}
				select {
				case <-s.Done():
				default:
					reason = "this tab fell behind: watch again"
				}
			}
			end, _ := json.Marshal(map[string]string{"t": "x", "reason": reason})
			websocket.Message.Send(ws, string(end))
		},
	}
	ws.ServeHTTP(w, r)
	return nil
}
