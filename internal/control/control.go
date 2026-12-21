// Package control is the one place that changes what pipelette runs.
//
// Every change goes the same way: validate against the running server's
// registries (so a bad name or option is refused before anything is
// written), write the database, then apply to the server. A listener that
// is stored but cannot open (address in use, port below 1024 without the
// capability) stays stored, enabled, and shows the error: the
// administrator fixes it or disables it, and nothing else is affected.
//
// Changes are serialized; reads are not.
package control

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/secret"
	"github.com/nebuloss/pipelette/internal/server"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/store"
	"github.com/nebuloss/pipelette/internal/term"
)

// defaults is what a new database starts with: the classic listener set
// and a guest account without a password, so a fresh install answers at
// once.
//
//go:embed res/defaults.json
var defaults []byte

// Invalid wraps a validation failure: the admin API answers 400.
type Invalid struct{ Err error }

func (e *Invalid) Error() string { return e.Err.Error() }
func (e *Invalid) Unwrap() error { return e.Err }

func invalid(err error) error {
	if err == nil {
		return nil
	}
	return &Invalid{Err: err}
}

// Control ties the store to the server.
type Control struct {
	st  *store.Store
	srv *server.Server
	log *slog.Logger

	mu      sync.Mutex // serializes changes
	errMu   sync.Mutex
	openErr map[int64]string // listener ID -> why it did not open
	started time.Time
}

// New returns a Control; call Load to start what the database holds.
func New(st *store.Store, srv *server.Server, log *slog.Logger) *Control {
	c := &Control{st: st, srv: srv, log: log, openErr: map[int64]string{}, started: time.Now()}
	srv.SetOnConn(c.record)
	return c
}

// Seed fills a new database with the defaults.
func (c *Control) Seed(ctx context.Context) error {
	var d struct {
		Listeners []struct {
			model.Listener
			// Accounts are the server's own (seeded as they are).
			Accounts []model.Account `json:"accounts"`
		} `json:"listeners"`
	}
	dec := json.NewDecoder(bytes.NewReader(defaults))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		return fmt.Errorf("defaults.json: %w", err)
	}
	accounts := 0
	for _, sl := range d.Listeners {
		l := sl.Listener
		l.Normalize()
		l, err := c.st.CreateListener(ctx, l)
		if err != nil {
			return fmt.Errorf("seed listener %s: %w", l.Name, err)
		}
		for _, a := range sl.Accounts {
			a.Listener = l.ID
			a.Normalize()
			if _, err := c.st.CreateAccount(ctx, a); err != nil {
				return fmt.Errorf("seed account %s of %s: %w", a.Name, l.Name, err)
			}
			accounts++
		}
	}
	c.log.Info("Created a new database with the default servers and their guest accounts", "listeners", len(d.Listeners), "accounts", accounts)
	return nil
}

// Load sets the accounts and opens every enabled listener. A listener
// that cannot open is logged and shown in its status; it does not stop
// the others.
func (c *Control) Load(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.loadSwitches(ctx); err != nil {
		return err
	}
	if err := c.loadLimits(ctx); err != nil {
		return err
	}
	ls, err := c.st.Listeners(ctx)
	if err != nil {
		return err
	}
	for _, l := range ls {
		if l.Enabled {
			c.open(ctx, l)
		}
	}
	return nil
}

// reloadAccounts gives a listener its accounts as stored. A closed
// listener gets them when it opens.
func (c *Control) reloadAccounts(ctx context.Context, id int64) error {
	l, err := c.st.Listener(ctx, id)
	if err != nil {
		return err
	}
	if _, running := c.srv.Addr(l.Name); !running {
		return nil
	}
	return c.setAccounts(ctx, l)
}

func (c *Control) setAccounts(ctx context.Context, l model.Listener) error {
	as, err := c.st.AccountsOf(ctx, l.ID)
	if err != nil {
		return err
	}
	// An account that does not fit the server's protocol (kept when the
	// protocol changed, AccountView.Problem) is not loaded: it cannot sign
	// in, and the others still can.
	fit := as[:0]
	for _, a := range as {
		if p := c.accountProblem(l.Proto, a); p != "" {
			c.log.Debug("An account does not fit its server's protocol: not loaded", "listener", l.Name, "account", a.Name, "problem", p)
			continue
		}
		fit = append(fit, a)
	}
	return c.srv.SetAccounts(l.Name, l.Proto, fit)
}

// open opens a listener with its accounts.
func (c *Control) open(ctx context.Context, l model.Listener) error {
	if err := c.setAccounts(ctx, l); err != nil {
		c.log.Error("Could not load the accounts", "listener", l.Name, "err", err)
	}
	_, err := c.srv.Open(l)
	c.errMu.Lock()
	defer c.errMu.Unlock()
	if err != nil {
		c.openErr[l.ID] = err.Error()
		c.log.Error("Could not start the server", "listener", l.Name, "addrs", l.Addrs, "err", err)
		return err
	}
	delete(c.openErr, l.ID)
	return nil
}

func (c *Control) close(l model.Listener) {
	c.srv.Close(l.Name)
	c.errMu.Lock()
	delete(c.openErr, l.ID)
	c.errMu.Unlock()
}

// ---- listeners

// State is a listener's place in its life.
type State string

const (
	Running  State = "running"
	Disabled State = "disabled"
	Failed   State = "failed"
	// Partial: it runs on some of its addresses, not on the others
	// (permission denied below 1024, an address in use): Listening says
	// which. It accepts connections, so it counts as running too.
	Partial State = "partial"
)

// ListenerView is a stored listener and what became of it.
type ListenerView struct {
	model.Listener
	State State `json:"state"`
	// Error says why it is not running when it should be.
	Error string `json:"error,omitempty"`
	// Bound is the first address actually bound, Since when, Conns open
	// now, Total accepted since, Refused over max_conns (every address
	// together).
	Bound string `json:"bound,omitempty"`
	// Listening is each address while it should run (enabled), in the
	// order of Addrs: bound, or why not.
	Listening []server.AddrStatus `json:"listening,omitempty"`
	Since     time.Time           `json:"since,omitzero"`
	Conns     int64               `json:"conns"`
	Total     int64               `json:"total"`
	Refused   int64               `json:"refused"`
}

// Listeners returns every stored listener with its state.
func (c *Control) Listeners(ctx context.Context) ([]ListenerView, error) {
	ls, err := c.st.Listeners(ctx)
	if err != nil {
		return nil, err
	}
	running := map[string]server.Status{}
	for _, st := range c.srv.Running() {
		running[st.Name] = st
	}
	out := make([]ListenerView, len(ls))
	for i, l := range ls {
		out[i] = c.view(l, running)
	}
	return out, nil
}

// Listener returns one listener with its state.
func (c *Control) Listener(ctx context.Context, id int64) (ListenerView, error) {
	l, err := c.st.Listener(ctx, id)
	if err != nil {
		return ListenerView{}, err
	}
	running := map[string]server.Status{}
	for _, st := range c.srv.Running() {
		running[st.Name] = st
	}
	return c.view(l, running), nil
}

func (c *Control) view(l model.Listener, running map[string]server.Status) ListenerView {
	v := ListenerView{Listener: l, State: Disabled}
	if !l.Enabled {
		return v
	}
	if st, ok := running[l.Name]; ok {
		v.State, v.Bound, v.Since, v.Conns, v.Total, v.Refused, v.Listening = Running, st.Addr, st.At, st.Conns, st.Total, st.Refused, st.Addrs
		var errs []string
		for _, a := range st.Addrs {
			if a.Error != "" {
				errs = append(errs, a.Error)
			}
		}
		switch {
		case len(errs) == len(st.Addrs):
			v.State = Failed
		case len(errs) > 0:
			v.State = Partial
		}
		v.Error = strings.Join(errs, "; ")
		return v
	}
	v.State = Failed
	c.errMu.Lock()
	v.Error = c.openErr[l.ID]
	c.errMu.Unlock()
	if v.Error == "" {
		v.Error = "not running"
	}
	// Open's error names each address that failed (net.OpError).
	for _, a := range l.Addrs {
		v.Listening = append(v.Listening, server.AddrStatus{Addr: a, Error: v.Error})
	}
	return v
}

// checkListener validates a listener. offOK accepts one whose protocol or
// backend is turned off in Settings (plugin.ErrOff): a stored server that
// uses one can still be edited and switched off; it opens again when the
// extension is turned on. Its extension options are then not checked.
func (c *Control) checkListener(ctx context.Context, l *model.Listener, offOK bool) error {
	l.Normalize()
	if err := c.srv.Check(*l); err != nil && !(offOK && errors.Is(err, plugin.ErrOff)) {
		return invalid(err)
	}
	return c.checkAccountOptions(ctx, *l)
}

// CreateListener validates, stores and (if enabled) opens a listener.
func (c *Control) CreateListener(ctx context.Context, l model.Listener) (ListenerView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	l.ID = 0
	if err := c.checkListener(ctx, &l, false); err != nil {
		return ListenerView{}, err
	}
	l, err := c.st.CreateListener(ctx, l)
	if err != nil {
		return ListenerView{}, err
	}
	c.log.Info("Added a server", "listener", l.Name, "proto", l.Proto, "addrs", l.Addrs)
	if l.Enabled {
		c.open(ctx, l)
	}
	return c.Listener(ctx, l.ID)
}

// UpdateListener replaces a listener. A running one is closed, with its
// connections, and opened again with the new settings. Another protocol
// is taken with the rest adapted to it (protocol.go).
//
// enabled nil keeps whether it is on as stored, read under the same lock as
// the update: a settings save never undoes the switch flipped just before.
func (c *Control) UpdateListener(ctx context.Context, l model.Listener, enabled *bool) (ListenerView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.updateListener(ctx, l, enabled)
}

func (c *Control) updateListener(ctx context.Context, l model.Listener, enabled *bool) (ListenerView, error) {
	v, _, err := c.update(ctx, l, enabled, false)
	return v, err
}

// update replaces a listener; another protocol is adapted to (adapt,
// planAccounts), and what that did is returned. dry: nothing is written,
// the view is the listener as it would be.
func (c *Control) update(ctx context.Context, l model.Listener, enabled *bool, dry bool) (ListenerView, *ProtocolChange, error) {
	old, err := c.st.Listener(ctx, l.ID)
	if err != nil {
		return ListenerView{}, nil, err
	}
	l.Enabled = old.Enabled
	if enabled != nil {
		l.Enabled = *enabled
	}
	var pc *ProtocolChange
	var plan accountPlan
	if l.Proto != old.Proto {
		if _, ok := plugin.Protocols.Info(l.Proto); !ok {
			return ListenerView{}, nil, invalid(fmt.Errorf("unknown protocol %q", l.Proto))
		}
		var changes, more []Change
		l, changes = adapt(old, l)
		if plan, more, err = c.planAccounts(ctx, l.ID, l.Proto); err != nil {
			return ListenerView{}, nil, err
		}
		pc = &ProtocolChange{DryRun: dry, Changes: append(changes, more...), Accounts: plan.fits}
		if pc.Accounts == nil {
			pc.Accounts = []AccountFit{}
		}
	}
	// A dry run checks as Save would: what is turned off is refused only
	// when it is saved, as here.
	if err := c.checkListener(ctx, &l, true); err != nil {
		return ListenerView{}, nil, err
	}
	if dry {
		return c.viewOf(l), pc, nil
	}
	if err := c.st.UpdateListener(ctx, l); err != nil {
		return ListenerView{}, nil, err
	}
	if err := c.renameAccounts(ctx, plan.renames); err != nil {
		return ListenerView{}, nil, err
	}
	if pc != nil {
		c.log.Info("Changed a server's protocol", "listener", l.Name, "from", old.Proto, "proto", l.Proto,
			"renamed_accounts", len(plan.renames), "unfit_accounts", len(plan.fits)-len(plan.renames))
	}
	c.log.Info("Changed a server", "listener", l.Name, "proto", l.Proto, "addrs", l.Addrs, "enabled", l.Enabled)
	// A rename and nothing else: the running listener takes the new name
	// in place, its connections go on.
	renamed := old
	renamed.Name = l.Name
	if old.Name != l.Name && sameListener(renamed, l) {
		if c.srv.Rename(old.Name, l.Name) {
			v, err := c.Listener(ctx, l.ID)
			return v, pc, err
		}
	}
	if old.Name != l.Name || !l.Enabled {
		c.close(old)
	}
	if l.Enabled {
		if err := c.open(ctx, l); err != nil {
			// The server put the old one back (same name, it was running):
			// so does the database, so what is stored is what runs.
			if _, back := c.srv.Addr(old.Name); back && old.Name == l.Name {
				if rerr := c.st.UpdateListener(ctx, old); rerr != nil {
					return ListenerView{}, nil, rerr
				}
				if rerr := c.renameAccounts(ctx, plan.olds); rerr != nil {
					return ListenerView{}, nil, rerr
				}
				if rerr := c.setAccounts(ctx, old); rerr != nil {
					c.log.Error("Could not load the accounts", "listener", old.Name, "err", rerr)
				}
				c.errMu.Lock()
				delete(c.openErr, l.ID)
				c.errMu.Unlock()
				return ListenerView{}, nil, invalid(fmt.Errorf("not applied, it still runs as before: %w", err))
			}
		}
	}
	v, err := c.Listener(ctx, l.ID)
	return v, pc, err
}

// SetListenerEnabled opens or closes a listener and remembers it.
func (c *Control) SetListenerEnabled(ctx context.Context, id int64, enabled bool) (ListenerView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	l, err := c.st.Listener(ctx, id)
	if err != nil {
		return ListenerView{}, err
	}
	return c.updateListener(ctx, l, &enabled)
}

// DeleteListener closes a listener, with its connections, and forgets it.
func (c *Control) DeleteListener(ctx context.Context, id int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	l, err := c.st.Listener(ctx, id)
	if err != nil {
		return err
	}
	if err := c.st.DeleteListener(ctx, id); err != nil {
		return err
	}
	c.close(l)
	c.log.Info("Removed a server", "listener", l.Name)
	return nil
}

// Connect opens an in-process connection to a running listener, for the
// admin UI's terminal (see server.Connect).
func (c *Control) Connect(name string, remote net.Addr) (net.Conn, error) {
	return c.srv.Connect(name, remote)
}

// Sessions are a running server's live sessions.
func (c *Control) Sessions(name string) []*session.Session { return c.srv.Sessions(name) }

// Session is a live session by its id; nil when there is none.
func (c *Control) Session(id uint64) *session.Session { return c.srv.Session(id) }

// Through is the id of the proxy server a live session came through; 0
// for a direct one.
func (c *Control) Through(id uint64) int64 { return c.srv.Through(id) }

// ---- accounts

// AccountView is an account as the admin UI sees it: never the hash.
// Without a password it logs on without one, unless it has keys (then
// only a key signs it in).
type AccountView struct {
	model.Account
	HasPassword bool `json:"has_password"`
	// Problem, when set, says why it cannot sign in on its server's
	// protocol (one it was not made for: the server changed protocol). It
	// is kept, not loaded, until it is fixed or removed.
	Problem string `json:"problem,omitempty"`
}

func (c *Control) accountView(a model.Account, proto string) AccountView {
	return AccountView{Account: a, HasPassword: a.Password != "", Problem: c.accountProblem(proto, a)}
}

// Accounts returns every account.
func (c *Control) Accounts(ctx context.Context) ([]AccountView, error) {
	as, err := c.st.Accounts(ctx)
	if err != nil {
		return nil, err
	}
	ls, err := c.st.Listeners(ctx)
	if err != nil {
		return nil, err
	}
	proto := map[int64]string{}
	for _, l := range ls {
		proto[l.ID] = l.Proto
	}
	out := make([]AccountView, len(as))
	for i, a := range as {
		out[i] = c.accountView(a, proto[a.Listener])
	}
	return out, nil
}

// AccountsOf returns one server's accounts.
func (c *Control) AccountsOf(ctx context.Context, listener int64) ([]AccountView, error) {
	l, err := c.st.Listener(ctx, listener)
	if err != nil {
		return nil, err
	}
	as, err := c.st.AccountsOf(ctx, listener)
	if err != nil {
		return nil, err
	}
	out := make([]AccountView, len(as))
	for i, a := range as {
		out[i] = c.accountView(a, l.Proto)
	}
	return out, nil
}

// Account returns one account.
func (c *Control) Account(ctx context.Context, id int64) (AccountView, error) {
	a, err := c.st.Account(ctx, id)
	if err != nil {
		return AccountView{}, err
	}
	l, err := c.st.Listener(ctx, a.Listener)
	if err != nil {
		return AccountView{}, err
	}
	return c.accountView(a, l.Proto), nil
}

// NewAccount is what the admin UI sends to create an account: the
// password in clear, hashed here; none, the account logs on without one
// (or, with keys, only with a key).
type NewAccount struct {
	Name           string          `json:"name"`
	Password       string          `json:"password"`
	Keys           []string        `json:"keys"`
	Backend        string          `json:"backend"`
	BackendOptions json.RawMessage `json:"backend_options"`
	Term           string          `json:"term"`
	// Charset is the account's character set; empty: the server's.
	Charset string `json:"charset"`
}

// CreateAccount validates, stores and activates an account.
func (c *Control) CreateAccount(ctx context.Context, listener int64, n NewAccount) (AccountView, error) {
	a := model.Account{Listener: listener, Name: n.Name, Backend: n.Backend, BackendOptions: n.BackendOptions, Term: strings.TrimSpace(n.Term), Charset: n.Charset}
	for _, k := range n.Keys {
		if strings.TrimSpace(k) != "" {
			a.Keys = append(a.Keys, model.Key{Line: k})
		}
	}
	if n.Password != "" {
		h, err := secret.Hash(n.Password)
		if err != nil {
			return AccountView{}, err
		}
		a.Password = h
	}
	a.Normalize()
	c.mu.Lock()
	defer c.mu.Unlock()
	l, err := c.st.Listener(ctx, listener)
	if err != nil {
		return AccountView{}, err
	}
	c.srv.NormalizeAccount(l.Proto, &a)
	if err := invalid(c.srv.CheckAccount(l.Proto, a)); err != nil {
		return AccountView{}, err
	}
	a, err = c.st.CreateAccount(ctx, a)
	if err != nil {
		return AccountView{}, err
	}
	c.log.Info("Added an account", "account", a.Name, "listener", l.Name)
	return c.accountView(a, l.Proto), c.reloadAccounts(ctx, listener)
}

// AccountChange is what the admin UI sends to change an account's
// settings; the password and keys have their own calls. A field left out
// keeps its stored value, so a rename does not resend the backend.
type AccountChange struct {
	Name           *string          `json:"name"`
	Backend        *string          `json:"backend"`
	BackendOptions *json.RawMessage `json:"backend_options"`
	Term           *string          `json:"term"`
	Charset        *string          `json:"charset"`
}

// UpdateAccount changes an account's name, emulation, terminal type and
// character set.
// The account a login-off server runs as keeps its name (accountInUse).
func (c *Control) UpdateAccount(ctx context.Context, id int64, ch AccountChange) (AccountView, error) {
	return c.changeAccount(ctx, id, func(a *model.Account) error {
		if ch.Term != nil {
			a.Term = strings.TrimSpace(*ch.Term)
		}
		if ch.Charset != nil {
			a.Charset = *ch.Charset
		}
		if ch.Name != nil {
			a.Name = *ch.Name
		}
		if ch.Backend != nil {
			a.Backend = *ch.Backend
		}
		if ch.BackendOptions != nil {
			a.BackendOptions = *ch.BackendOptions
		}
		return nil
	}, func(a model.Account) error { return c.st.UpdateAccount(ctx, a) })
}

// SetPassword sets an account's password from clear text; "" removes it:
// the account then logs on without one, or, with keys, only with a key.
func (c *Control) SetPassword(ctx context.Context, id int64, password string) (AccountView, error) {
	var h string
	if password != "" {
		var err error
		if h, err = secret.Hash(password); err != nil {
			return AccountView{}, err
		}
	}
	return c.changeAccount(ctx, id, func(a *model.Account) error {
		a.Password = h
		return nil
	}, func(a model.Account) error { return c.st.SetPassword(ctx, a.ID, a.Password) })
}

// AddKey adds an SSH public key (authorized_keys format) to an account.
func (c *Control) AddKey(ctx context.Context, id int64, line string) (AccountView, error) {
	line = strings.TrimSpace(line)
	return c.changeAccount(ctx, id, func(a *model.Account) error {
		if line == "" {
			return errors.New("empty key")
		}
		a.Keys = append(a.Keys, model.Key{Line: line})
		return nil
	}, func(a model.Account) error {
		_, err := c.st.AddKey(ctx, a.ID, line)
		return err
	})
}

// DeleteKey removes one key of an account.
func (c *Control) DeleteKey(ctx context.Context, id, key int64) (AccountView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	a, err := c.st.Account(ctx, id)
	if err != nil {
		return AccountView{}, err
	}
	if err := c.st.DeleteKey(ctx, id, key); err != nil {
		return AccountView{}, err
	}
	if err := c.reloadAccounts(ctx, a.Listener); err != nil {
		return AccountView{}, err
	}
	return c.Account(ctx, id)
}

// DeleteAccount removes an account. Sessions already logged in go on.
// The account a login-off server runs as is not removed (accountInUse).
func (c *Control) DeleteAccount(ctx context.Context, id int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	a, err := c.st.Account(ctx, id)
	if err != nil {
		return err
	}
	l, err := c.st.Listener(ctx, a.Listener)
	if err != nil {
		return err
	}
	if err := invalid(accountInUse(l, a.Name, "removed")); err != nil {
		return err
	}
	if err := c.st.DeleteAccount(ctx, id); err != nil {
		return err
	}
	c.log.Info("Removed an account", "account", a.Name)
	return c.reloadAccounts(ctx, a.Listener)
}

// changeAccount loads an account, applies edit, validates the result,
// stores it with write and reloads the account table.
func (c *Control) changeAccount(ctx context.Context, id int64, edit func(*model.Account) error, write func(model.Account) error) (AccountView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	a, err := c.st.Account(ctx, id)
	if err != nil {
		return AccountView{}, err
	}
	before := a.Name
	l, err := c.st.Listener(ctx, a.Listener)
	if err != nil {
		return AccountView{}, err
	}
	// An account that did not fit its server's protocol (it changed) may
	// still be edited towards fitting: only a problem it did not have is
	// refused.
	had := problems(c.srv.CheckAccount(l.Proto, a))
	if err := edit(&a); err != nil {
		return AccountView{}, invalid(err)
	}
	a.Normalize()
	c.srv.NormalizeAccount(l.Proto, &a)
	if a.Name != before {
		if err := invalid(accountInUse(l, before, "renamed")); err != nil {
			return AccountView{}, err
		}
	}
	if err := c.srv.CheckAccount(l.Proto, a); err != nil && len(had) == 0 {
		return AccountView{}, invalid(err)
	} else if err != nil {
		var added []string
		for _, p := range problems(err) {
			if !slices.Contains(had, p) {
				added = append(added, p)
			}
		}
		if len(added) > 0 {
			return AccountView{}, invalid(errors.New(strings.Join(added, "; ")))
		}
	}
	if err := write(a); err != nil {
		return AccountView{}, err
	}
	c.log.Info("Changed an account", "account", a.Name, "listener", l.Name)
	if err := c.reloadAccounts(ctx, a.Listener); err != nil {
		return AccountView{}, err
	}
	return c.Account(ctx, id)
}

// problems are an error's lines (errors.Join), each one problem.
func problems(err error) []string {
	if err == nil {
		return nil
	}
	return strings.Split(err.Error(), "\n")
}

// ---- catalog and overview

// Kind is one extension registry for the admin UI.
type Kind struct {
	Kind       string        `json:"kind"`
	Extensions []plugin.Info `json:"extensions"`
	// Off lists those turned off in Settings.
	Off []string `json:"off"`
	// Groups, for the backends, are the headings their landings are
	// listed under, in display order (plugin.LandingGroups).
	Groups []plugin.GroupInfo `json:"groups,omitempty"`
	// ServerGroups, for the protocols, are the headings they are listed
	// under, in display order (plugin.ServerGroups).
	ServerGroups []plugin.ServerGroupInfo `json:"server_groups,omitempty"`
	// Families, for the terminal types, are the headings they are listed
	// under, in display order (plugin.TerminalFamilies).
	Families []plugin.FamilyInfo `json:"families,omitempty"`
	// CharsetGroups, for the character sets, are the headings they are
	// listed under, in display order (plugin.CharsetGroups).
	CharsetGroups []plugin.CharsetGroup `json:"charset_groups,omitempty"`
}

// Catalog lists every registry: what can be chosen in a listener or an
// account, and what else is built in.
func (c *Control) Catalog() []Kind {
	var out []Kind
	for _, l := range plugin.AllListers() {
		k := Kind{Kind: l.Kind(), Extensions: l.Infos(), Off: l.Off()}
		if l.Kind() == plugin.Backends.Kind() {
			k.Groups = plugin.LandingGroups
		}
		if l.Kind() == plugin.Protocols.Kind() {
			k.ServerGroups = plugin.ServerGroups
		}
		if l.Kind() == term.Profiles.Kind() {
			k.Families = plugin.TerminalFamilies
		}
		if l.Kind() == plugin.Charsets.Kind() {
			k.CharsetGroups = plugin.CharsetGroups
		}
		out = append(out, k)
	}
	return out
}

// Overview is the admin UI's first page.
type Overview struct {
	Started   time.Time `json:"started"`
	Listeners int       `json:"listeners"`
	Running   int       `json:"running"`
	// Partial ones are counted in Running too.
	Partial  int   `json:"partial"`
	Failed   int   `json:"failed"`
	Disabled int   `json:"disabled"`
	Conns    int64 `json:"conns"`
	Accounts int   `json:"accounts"`
	// MaxConns is the global connection limit (Limits).
	MaxConns int `json:"max_conns"`
}

// Overview counts listeners by state, open connections and accounts.
func (c *Control) Overview(ctx context.Context) (Overview, error) {
	ls, err := c.Listeners(ctx)
	if err != nil {
		return Overview{}, err
	}
	as, err := c.st.Accounts(ctx)
	if err != nil {
		return Overview{}, err
	}
	_, max := c.srv.Conns()
	o := Overview{Started: c.started, Listeners: len(ls), Accounts: len(as), MaxConns: max}
	for _, l := range ls {
		switch l.State {
		case Running:
			o.Running++
		case Partial:
			o.Running++
			o.Partial++
		case Failed:
			o.Failed++
		case Disabled:
			o.Disabled++
		}
		o.Conns += l.Conns
	}
	return o, nil
}

// sameListener reports whether two listeners differ in nothing that is
// served: their stored form is the same.
func sameListener(a, b model.Listener) bool {
	canon := func(l model.Listener) []byte {
		l.UID = "" // not sent back by every caller, never changed
		l.Normalize()
		l.Options, l.TransportOptions, l.BackendOptions = canonJSON(l.Options), canonJSON(l.TransportOptions), canonJSON(l.BackendOptions)
		j, _ := json.Marshal(l)
		return j
	}
	return bytes.Equal(canon(a), canon(b))
}

// canonJSON writes options one way: absent, null and {} alike, keys sorted.
func canonJSON(m json.RawMessage) json.RawMessage {
	var v any
	if len(bytes.TrimSpace(m)) == 0 || json.Unmarshal(m, &v) != nil || v == nil {
		return json.RawMessage("{}")
	}
	j, _ := json.Marshal(v)
	return j
}
