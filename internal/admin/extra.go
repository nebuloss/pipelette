package admin

import (
	"bufio"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/nebuloss/pipelette/internal/store"
)

// tokenKey marks a request made with an API token; its value is the
// token (store.Token).
type tokenKey struct{}

// readOnly reports whether the request was made with a read-scope token.
// Most writes are refused by method; a WebSocket that types is a GET, so
// it asks.
func readOnly(r *http.Request) bool {
	t, ok := r.Context().Value(tokenKey{}).(store.Token)
	return ok && t.Scope != store.ScopeFull
}

// bearer is the request's API token secret, if it sends one.
func bearer(r *http.Request) (string, bool) {
	scheme, secret, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	secret = strings.TrimSpace(secret)
	return secret, secret != ""
}

// personOnly refuses API tokens: managing tokens takes someone signed in.
func personOnly(h func(http.ResponseWriter, *http.Request) error) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		if r.Context().Value(tokenKey{}) != nil {
			writeError(w, http.StatusForbidden, "forbidden", "API tokens cannot manage tokens: sign in to the UI")
			return nil
		}
		return h(w, r)
	}
}

// ---- Settings: switches

func (a *Admin) setExtension(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		On *bool `json:"on"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if in.On == nil {
		return &badRequest{msg: `want {"on": true|false}`}
	}
	if err := a.ctl.SetExtension(r.Context(), r.PathValue("kind"), r.PathValue("name"), *in.On); err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, a.ctl.Catalog())
}

// ---- Settings: limits

func (a *Admin) getLimits(w http.ResponseWriter, r *http.Request) error {
	return writeJSON(w, http.StatusOK, a.ctl.Limits())
}

func (a *Admin) setLimits(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		MaxConns *int `json:"max_conns"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if in.MaxConns == nil {
		return &badRequest{msg: `want {"max_conns": n}`}
	}
	l, err := a.ctl.SetMaxConns(r.Context(), *in.MaxConns)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, l)
}

// ---- connections

// connections answers GET /api/connections[?listener=<id>][&limit=] and
// GET /api/listeners/{id}/connections.
func (a *Admin) connections(w http.ResponseWriter, r *http.Request) error {
	var listener int64
	s := r.PathValue("id")
	if s == "" {
		s = r.URL.Query().Get("listener")
	}
	if s != "" {
		id, err := a.idOf(r, store.Listeners, s)
		if err != nil {
			return err
		}
		if _, err := a.ctl.Listener(r.Context(), id); err != nil {
			return err
		}
		listener = id
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	cs, err := a.ctl.Connections(r.Context(), listener, limit)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, cs)
}

// ---- API tokens

func (a *Admin) listTokens(w http.ResponseWriter, r *http.Request) error {
	ts, err := a.ctl.Tokens(r.Context())
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, ts)
}

func (a *Admin) addToken(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name  string `json:"name"`
		Scope string `json:"scope"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	t, secret, err := a.ctl.AddToken(r.Context(), in.Name, in.Scope)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusCreated, struct {
		store.Token
		// Secret is shown once, here.
		Secret string `json:"secret"`
	}{t, secret})
}

func (a *Admin) deleteToken(w http.ResponseWriter, r *http.Request) error {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return &badRequest{msg: "not an id"}
	}
	if err := a.ctl.DeleteToken(r.Context(), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// apiRequests answers GET /api/requests[?limit=]: the admin API's log.
func (a *Admin) apiRequests(w http.ResponseWriter, r *http.Request) error {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	rs, err := a.ctl.APIRequests(r.Context(), limit)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, rs)
}

// statusWriter remembers the status of an answer, for the API log. It
// passes Hijack through: the terminal's WebSocket takes the connection.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusWriter) code() int {
	if w.status == 0 {
		return http.StatusOK
	}
	return w.status
}

func (w *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	h, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("admin: connection cannot be taken over")
	}
	w.status = http.StatusSwitchingProtocols
	return h.Hijack()
}

func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
