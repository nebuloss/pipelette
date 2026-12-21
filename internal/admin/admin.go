// Package admin serves the admin UI and the JSON API behind it: sign in
// with the password from pipelette.yaml, then add, change and remove
// listeners and accounts while pipelette runs (through package control).
//
// Every API answer is JSON; an error is {"error":{"type","message"}} with
// the matching status. The UI is a single-page app compiled from web/ and
// embedded from webdist/; any path that is not an API path or a file
// answers index.html, so the app's own routes survive a reload.
package admin

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/nebuloss/pipelette/internal/control"
	"github.com/nebuloss/pipelette/internal/health"
	"github.com/nebuloss/pipelette/internal/logring"
	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/store"
	"github.com/nebuloss/pipelette/internal/version"
)

//go:embed all:webdist
var webdist embed.FS

// Options configure the admin handler.
type Options struct {
	// PasswordHash is the admin password (package secret form).
	PasswordHash string
	// SessionIdle signs a browser out after this long without use.
	SessionIdle time.Duration
	// Secure marks the cookie Secure (the UI is reached over HTTPS).
	Secure bool
	// Logs is the latest log records, for GET /api/logs; none: empty.
	Logs *logring.Ring
	// StateDir is where the database lives: the overview says the room left there.
	StateDir string
}

// Admin is the HTTP handler.
type Admin struct {
	// build is the UI's entry script ("/assets/index-….js"), sent with
	// every API answer.
	build    string
	ctl      *control.Control
	log      *slog.Logger
	hash     string
	secure   bool
	sessions *sessions
	throttle *throttle
	mux      *http.ServeMux
	static   http.Handler
	index    []byte
	terms    terminals
	patterns []string // every route, for the API description's test
	logs     *logring.Ring
	stateDir string
}

// New builds the handler.
func New(ctl *control.Control, log *slog.Logger, opt Options) *Admin {
	if opt.SessionIdle <= 0 {
		opt.SessionIdle = 8 * time.Hour
	}
	a := &Admin{
		ctl: ctl, log: log, hash: opt.PasswordHash, secure: opt.Secure,
		sessions: newSessions(opt.SessionIdle), throttle: newThrottle(), mux: http.NewServeMux(),
		terms: terminals{byID: map[string]*termSession{}}, logs: opt.Logs, stateDir: opt.StateDir,
	}
	if a.logs == nil {
		a.logs = logring.New(1)
	}
	sub, _ := fs.Sub(webdist, "webdist")
	a.static = http.FileServerFS(sub)
	a.index, _ = fs.ReadFile(sub, "index.html")
	if m := entryRE.FindSubmatch(a.index); m != nil {
		a.build = string(m[1])
	}
	a.routes()
	return a
}

// entryRE finds the entry script of the built index.html.
var entryRE = regexp.MustCompile(`<script[^>]*type="module"[^>]*src="([^"]+)"`)

func (a *Admin) routes() {
	// Every route is recorded: the API description must name each one
	// (openapi_test.go).
	open := func(pattern string, h func(http.ResponseWriter, *http.Request) error) {
		a.patterns = append(a.patterns, pattern)
		a.mux.HandleFunc(pattern, a.wrap(h, false))
	}
	authed := func(pattern string, h func(http.ResponseWriter, *http.Request) error) {
		a.patterns = append(a.patterns, pattern)
		a.mux.HandleFunc(pattern, a.wrap(h, true))
	}
	// Signed in only: an API token cannot manage tokens.
	person := func(pattern string, h func(http.ResponseWriter, *http.Request) error) {
		a.patterns = append(a.patterns, pattern)
		a.mux.HandleFunc(pattern, a.wrap(personOnly(h), true))
	}
	// Discovery, without signing in: what the API is, for agents.
	open("GET /api", a.apiDoc)
	open("GET /api/openapi.json", a.apiDoc)
	a.mux.HandleFunc("GET /llms.txt", a.llmsTxt)
	open("GET /api/session", a.getSession)
	open("POST /api/login", a.login)
	open("POST /api/logout", a.logout)

	authed("GET /api/overview", a.overview)
	authed("GET /api/catalog", a.catalog)
	authed("GET /api/interfaces", a.interfaces)
	authed("GET /api/ports/check", a.checkPort)
	authed("PUT /api/extensions/{kind}/{name}", a.setExtension)
	authed("GET /api/limits", a.getLimits)
	authed("PUT /api/limits", a.setLimits)
	authed("GET /api/connections", a.connections)
	authed("GET /api/requests", a.apiRequests)
	authed("GET /api/listeners/{id}/connections", a.connections)
	person("GET /api/tokens", a.listTokens)
	person("POST /api/tokens", a.addToken)
	person("DELETE /api/tokens/{id}", a.deleteToken)

	authed("GET /api/listeners", a.listListeners)
	authed("POST /api/listeners", a.createListener)
	authed("GET /api/listeners/{id}", a.getListener)
	authed("PUT /api/listeners/{id}", a.updateListener)
	authed("PUT /api/listeners/{id}/enabled", a.enableListener)
	authed("POST /api/listeners/{id}/protocol", a.changeProtocol)
	authed("DELETE /api/listeners/{id}", a.deleteListener)
	authed("GET /api/listeners/{id}/terminals", a.listTerminals)
	authed("POST /api/listeners/{id}/terminals", a.openTerminal)
	authed("GET /api/terminals", a.listTerminals)
	authed("GET /api/logs", a.listLogs)
	authed("GET /api/listeners/{id}/sessions", a.listSessions)
	authed("GET /api/sessions/{sid}", a.getLiveSession)
	authed("DELETE /api/sessions/{sid}", a.closeSession)
	authed("GET /api/sessions/{sid}/watch", a.watchSession)
	authed("GET /api/listeners/{id}/logs", a.listLogs)
	authed("GET /api/terminals/{tid}", a.getTerminal)
	authed("DELETE /api/terminals/{tid}", a.closeTerminal)
	authed("GET /api/terminals/{tid}/attach", a.attachTerminal)

	authed("GET /api/accounts", a.listAccounts)
	authed("GET /api/listeners/{id}/accounts", a.listAccountsOf)
	authed("POST /api/listeners/{id}/accounts", a.createAccount)
	authed("GET /api/accounts/{id}", a.getAccount)
	authed("PUT /api/accounts/{id}", a.updateAccount)
	authed("PUT /api/accounts/{id}/password", a.setPassword)
	authed("POST /api/accounts/{id}/keys", a.addKey)
	authed("DELETE /api/accounts/{id}/keys/{key}", a.deleteKey)
	authed("DELETE /api/accounts/{id}", a.deleteAccount)

	a.mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "no such API endpoint: the API is described at /api/openapi.json")
	})
	a.mux.HandleFunc("/", a.serveUI)
}

// ServeHTTP implements http.Handler.
func (a *Admin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "same-origin")
	h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'")
	a.mux.ServeHTTP(w, r)
}

func (a *Admin) wrap(h func(http.ResponseWriter, *http.Request) error, needAuth bool) http.HandlerFunc {
	return func(rw http.ResponseWriter, r *http.Request) {
		// The API log: every call with a token, every change signed in.
		w := &statusWriter{ResponseWriter: rw}
		start := time.Now()
		who := "admin"
		defer func() {
			if who == "admin" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
				return
			}
			a.ctl.RecordAPI(store.APIRequest{At: start, Who: who, Method: r.Method, Path: r.URL.RequestURI(),
				Status: w.code(), DurationMS: time.Since(start).Milliseconds(), Remote: r.RemoteAddr})
		}()
		w.Header().Set("Cache-Control", "no-store")
		// Which UI this binary serves: a tab running another reloads (the
		// UI polls, so it hears of a deploy within seconds).
		if a.build != "" {
			w.Header().Set("X-Pipelette-UI", a.build)
		}
		// An API token (Authorization: Bearer): an agent or a script. It
		// carries no cookie, so no cross-site check; its scope decides.
		if secret, ok := bearer(r); ok && needAuth {
			who = "token:?"
			t, err := a.ctl.TokenBySecret(r.Context(), secret)
			if err != nil {
				writeError(w, http.StatusUnauthorized, "unauthenticated", "unknown or revoked API token")
				return
			}
			who = "token:" + t.Name
			if t.Scope != store.ScopeFull && r.Method != http.MethodGet && r.Method != http.MethodHead {
				writeError(w, http.StatusForbidden, "forbidden", "token "+t.Name+" has scope "+t.Scope+": it only reads")
				return
			}
			r = r.WithContext(context.WithValue(r.Context(), tokenKey{}, t))
		} else {
			if r.Method != http.MethodGet && crossSite(r) {
				writeError(w, http.StatusForbidden, "cross_site", "request from another site refused")
				return
			}
			if needAuth && !a.authenticated(r) {
				writeError(w, http.StatusUnauthorized, "unauthenticated", "sign in first")
				return
			}
		}
		if err := h(w, r); err != nil {
			a.fail(w, r, err)
		}
	}
}

func (a *Admin) authenticated(r *http.Request) bool {
	c, err := r.Cookie(cookieName)
	return err == nil && a.sessions.touch(c.Value)
}

func (a *Admin) fail(w http.ResponseWriter, r *http.Request, err error) {
	var inv *control.Invalid
	var bad *badRequest
	switch {
	case errors.As(err, &bad):
		writeError(w, http.StatusBadRequest, "bad_request", bad.Error())
	case errors.As(err, &inv):
		writeError(w, http.StatusBadRequest, "invalid", inv.Error())
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "not found")
	case errors.Is(err, store.ErrConflict):
		writeError(w, http.StatusConflict, "conflict", "already used: an account of this name on this server, a key already on this account, a server or an API token of this name")
	case errors.Is(err, context.Canceled):
	default:
		a.log.Error("An admin API request failed", "method", r.Method, "path", r.URL.Path, "err", err)
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
	}
}

// ---- session

type sessionInfo struct {
	Authenticated bool   `json:"authenticated"`
	Version       string `json:"version"`
}

func (a *Admin) getSession(w http.ResponseWriter, r *http.Request) error {
	return writeJSON(w, http.StatusOK, sessionInfo{Authenticated: a.authenticated(r), Version: version.Version})
}

func (a *Admin) login(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Password string `json:"password"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	ip := clientIP(r)
	if !a.throttle.attempt(ip) {
		writeError(w, http.StatusTooManyRequests, "throttled", "too many wrong passwords: wait a quarter of an hour")
		return nil
	}
	if !a.checkPassword(in.Password) {
		a.log.Warn("Refused an admin sign-in: wrong password", "remote", ip)
		writeError(w, http.StatusUnauthorized, "wrong_password", "wrong password")
		return nil
	}
	a.throttle.clear(ip)
	id := a.sessions.create()
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: id, Path: "/", HttpOnly: true, Secure: a.secure, SameSite: http.SameSiteStrictMode})
	a.log.Info("Admin signed in", "remote", ip)
	return writeJSON(w, http.StatusOK, sessionInfo{Authenticated: true, Version: version.Version})
}

func (a *Admin) logout(w http.ResponseWriter, r *http.Request) error {
	if c, err := r.Cookie(cookieName); err == nil {
		a.sessions.end(c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: a.secure, SameSite: http.SameSiteStrictMode})
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ---- overview and catalog

func (a *Admin) overview(w http.ResponseWriter, r *http.Request) error {
	o, err := a.ctl.Overview(r.Context())
	if err != nil {
		return err
	}
	sessions := 0
	if ls, err := a.ctl.Listeners(r.Context()); err == nil {
		for _, l := range ls {
			sessions += len(a.ctl.Sessions(l.Name))
		}
	}
	return writeJSON(w, http.StatusOK, struct {
		control.Overview
		Version  string          `json:"version"`
		Sessions int             `json:"sessions"`
		Process  health.Snapshot `json:"process"`
	}{o, version.Version, sessions, health.Read(a.stateDir)})
}

func (a *Admin) catalog(w http.ResponseWriter, r *http.Request) error {
	return writeJSON(w, http.StatusOK, a.ctl.Catalog())
}

// ---- listeners

func (a *Admin) listListeners(w http.ResponseWriter, r *http.Request) error {
	ls, err := a.ctl.Listeners(r.Context())
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, ls)
}

func (a *Admin) getListener(w http.ResponseWriter, r *http.Request) error {
	id, err := a.pathID(r, "id")
	if err != nil {
		return err
	}
	l, err := a.ctl.Listener(r.Context(), id)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, l)
}

func (a *Admin) createListener(w http.ResponseWriter, r *http.Request) error {
	var l model.Listener
	if err := readJSON(r, &l); err != nil {
		return err
	}
	v, err := a.ctl.CreateListener(r.Context(), l)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusCreated, v)
}

func (a *Admin) updateListener(w http.ResponseWriter, r *http.Request) error {
	id, err := a.pathID(r, "id")
	if err != nil {
		return err
	}
	// "enabled" left out keeps the stored value: the UI switches it with
	// its own call, and a settings save must not turn a server off.
	var in struct {
		model.Listener
		Enabled *bool `json:"enabled"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	l := in.Listener
	l.ID = id
	v, err := a.ctl.UpdateListener(r.Context(), l, in.Enabled)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, v)
}

func (a *Admin) enableListener(w http.ResponseWriter, r *http.Request) error {
	id, err := a.pathID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	v, err := a.ctl.SetListenerEnabled(r.Context(), id, in.Enabled)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, v)
}

// changeProtocol gives a server another protocol, the rest adapted to it
// (control.ChangeProtocol); ?dry_run=1 answers what it would do and
// changes nothing.
func (a *Admin) changeProtocol(w http.ResponseWriter, r *http.Request) error {
	id, err := a.pathID(r, "id")
	if err != nil {
		return err
	}
	dry := false
	if q := r.URL.Query().Get("dry_run"); q != "" {
		if dry, err = strconv.ParseBool(q); err != nil {
			return &badRequest{"dry_run: 1, true, 0 or false"}
		}
	}
	var in struct {
		Proto string `json:"proto"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	pc, err := a.ctl.ChangeProtocol(r.Context(), id, in.Proto, dry)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, pc)
}

func (a *Admin) deleteListener(w http.ResponseWriter, r *http.Request) error {
	id, err := a.pathID(r, "id")
	if err != nil {
		return err
	}
	if err := a.ctl.DeleteListener(r.Context(), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ---- accounts

func (a *Admin) listAccounts(w http.ResponseWriter, r *http.Request) error {
	as, err := a.ctl.Accounts(r.Context())
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, as)
}

func (a *Admin) getAccount(w http.ResponseWriter, r *http.Request) error {
	id, err := a.pathID(r, "id")
	if err != nil {
		return err
	}
	v, err := a.ctl.Account(r.Context(), id)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, v)
}

// listAccountsOf lists one server's accounts.
func (a *Admin) listAccountsOf(w http.ResponseWriter, r *http.Request) error {
	id, err := a.pathID(r, "id")
	if err != nil {
		return err
	}
	as, err := a.ctl.AccountsOf(r.Context(), id)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, as)
}

// createAccount adds an account to the server {id}.
func (a *Admin) createAccount(w http.ResponseWriter, r *http.Request) error {
	id, err := a.pathID(r, "id")
	if err != nil {
		return err
	}
	var n control.NewAccount
	if err := readJSON(r, &n); err != nil {
		return err
	}
	v, err := a.ctl.CreateAccount(r.Context(), id, n)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusCreated, v)
}

func (a *Admin) updateAccount(w http.ResponseWriter, r *http.Request) error {
	id, err := a.pathID(r, "id")
	if err != nil {
		return err
	}
	var ch control.AccountChange
	if err := readJSON(r, &ch); err != nil {
		return err
	}
	v, err := a.ctl.UpdateAccount(r.Context(), id, ch)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, v)
}

func (a *Admin) setPassword(w http.ResponseWriter, r *http.Request) error {
	id, err := a.pathID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Password string `json:"password"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	v, err := a.ctl.SetPassword(r.Context(), id, in.Password)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, v)
}

func (a *Admin) addKey(w http.ResponseWriter, r *http.Request) error {
	id, err := a.pathID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Line string `json:"line"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	v, err := a.ctl.AddKey(r.Context(), id, in.Line)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, v)
}

func (a *Admin) deleteKey(w http.ResponseWriter, r *http.Request) error {
	id, err := a.pathID(r, "id")
	if err != nil {
		return err
	}
	key, err := a.pathID(r, "key")
	if err != nil {
		return err
	}
	v, err := a.ctl.DeleteKey(r.Context(), id, key)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, v)
}

func (a *Admin) deleteAccount(w http.ResponseWriter, r *http.Request) error {
	id, err := a.pathID(r, "id")
	if err != nil {
		return err
	}
	if err := a.ctl.DeleteAccount(r.Context(), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ---- the UI

func (a *Admin) serveUI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if a.index == nil {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusServiceUnavailable)
		io.WriteString(w, "pipelette: the admin UI is not built into this binary (make web); the API is under /api/.\n")
		return
	}
	p := strings.TrimPrefix(r.URL.Path, "/")
	if p != "" && p != "index.html" {
		if f, err := fs.Stat(webdist, "webdist/"+p); err == nil && !f.IsDir() {
			if strings.HasPrefix(p, "assets/") {
				// Vite names assets by content hash.
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			a.static.ServeHTTP(w, r)
			return
		}
		// A miss that looks like a file is a 404, not the index: a stale
		// asset (an old lazy chunk after a deploy) answered with HTML is
		// parsed as JavaScript and fails nowhere near the cause.
		if strings.Contains(path.Base(p), ".") {
			http.NotFound(w, r)
			return
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(a.index)
}

// ---- JSON helpers

type badRequest struct{ msg string }

func (e *badRequest) Error() string { return e.msg }

func readJSON(r *http.Request, v any) error {
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		return &badRequest{"Content-Type must be application/json"}
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return &badRequest{"invalid JSON: " + err.Error()}
	}
	return nil
}

// pathID reads a server's or account's id from the path: its UID (what the
// UI's URLs use) or its row number. The route says which: an {id} under
// /api/accounts/ is an account's, any other a server's, so a UUID of the
// other kind is not found.
func (a *Admin) pathID(r *http.Request, name string) (int64, error) {
	if name == "key" {
		return a.idOf(r, store.Listeners, r.PathValue(name)) // a number: the table is not asked
	}
	kind := store.Listeners
	if _, path, _ := strings.Cut(r.Pattern, " "); strings.HasPrefix(path, "/api/accounts/") {
		kind = store.Accounts
	}
	return a.idOf(r, kind, r.PathValue(name))
}

func (a *Admin) idOf(r *http.Request, kind store.Kind, v string) (int64, error) {
	if id, err := strconv.ParseInt(v, 10, 64); err == nil {
		if id <= 0 {
			return 0, &badRequest{"invalid id"}
		}
		return id, nil
	}
	if !uidRE.MatchString(v) {
		return 0, &badRequest{"invalid id: a number or a UUID"}
	}
	return a.ctl.IDOf(r.Context(), kind, v)
}

var uidRE = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func writeJSON(w http.ResponseWriter, status int, v any) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, typ, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"type": typ, "message": msg}})
}
