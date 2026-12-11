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
	"strings"
	"sync"
	"time"

	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/secret"
	"github.com/nebuloss/pipelette/internal/server"
	"github.com/nebuloss/pipelette/internal/store"
)

// defaults is what a new database starts with: the classic listener set
// and a guest account, so a fresh install answers at once.
//
//go:embed defaults.json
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
	return &Control{st: st, srv: srv, log: log, openErr: map[int64]string{}, started: time.Now()}
}

// Seed fills a new database with the defaults.
func (c *Control) Seed(ctx context.Context) error {
	var d struct {
		Accounts  []model.Account  `json:"accounts"`
		Listeners []model.Listener `json:"listeners"`
	}
	dec := json.NewDecoder(bytes.NewReader(defaults))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		return fmt.Errorf("defaults.json: %w", err)
	}
	for _, a := range d.Accounts {
		a.Normalize()
		if _, err := c.st.CreateAccount(ctx, a); err != nil {
			return fmt.Errorf("seed account %s: %w", a.Name, err)
		}
	}
	for _, l := range d.Listeners {
		l.Normalize()
		if _, err := c.st.CreateListener(ctx, l); err != nil {
			return fmt.Errorf("seed listener %s: %w", l.Name, err)
		}
	}
	c.log.Info("new database: default listeners and the guest account added", "listeners", len(d.Listeners), "accounts", len(d.Accounts))
	return nil
}

// Load sets the accounts and opens every enabled listener. A listener
// that cannot open is logged and shown in its status; it does not stop
// the others.
func (c *Control) Load(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.reloadAccounts(ctx); err != nil {
		return err
	}
	ls, err := c.st.Listeners(ctx)
	if err != nil {
		return err
	}
	for _, l := range ls {
		if l.Enabled {
			c.open(l)
		}
	}
	return nil
}

func (c *Control) reloadAccounts(ctx context.Context) error {
	as, err := c.st.Accounts(ctx)
	if err != nil {
		return err
	}
	return c.srv.SetAccounts(as)
}

func (c *Control) open(l model.Listener) {
	_, err := c.srv.Open(l)
	c.errMu.Lock()
	defer c.errMu.Unlock()
	if err != nil {
		c.openErr[l.ID] = err.Error()
		c.log.Error("listener did not open", "listener", l.Name, "addr", l.Addr, "err", err)
		return
	}
	delete(c.openErr, l.ID)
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
)

// ListenerView is a stored listener and what became of it.
type ListenerView struct {
	model.Listener
	State State `json:"state"`
	// Error says why it is not running when it should be.
	Error string `json:"error,omitempty"`
	// Bound is the address actually bound, Since when, Conns open now,
	// Total accepted since, Refused over max_conns.
	Bound   string    `json:"bound,omitempty"`
	Since   time.Time `json:"since,omitzero"`
	Conns   int64     `json:"conns"`
	Total   int64     `json:"total"`
	Refused int64     `json:"refused"`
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
		v.State, v.Bound, v.Since, v.Conns, v.Total, v.Refused = Running, st.Addr, st.At, st.Conns, st.Total, st.Refused
		if st.Error != "" {
			v.State, v.Error = Failed, st.Error
		}
		return v
	}
	v.State = Failed
	c.errMu.Lock()
	v.Error = c.openErr[l.ID]
	c.errMu.Unlock()
	if v.Error == "" {
		v.Error = "not running"
	}
	return v
}

func (c *Control) checkListener(ctx context.Context, l *model.Listener) error {
	l.Normalize()
	// The selected accounts must be of the server's type: one that is not
	// (the type changed, the account is gone) is dropped, not an error.
	if len(l.Accounts) > 0 {
		as, err := c.st.Accounts(ctx)
		if err != nil {
			return err
		}
		ok := map[int64]bool{}
		for _, a := range as {
			if a.Proto == l.Proto {
				ok[a.ID] = true
			}
		}
		kept := []int64{}
		for _, id := range l.Accounts {
			if ok[id] {
				kept = append(kept, id)
				delete(ok, id) // and once only
			}
		}
		l.Accounts = kept
	}
	return invalid(c.srv.Check(*l))
}

// CreateListener validates, stores and (if enabled) opens a listener.
func (c *Control) CreateListener(ctx context.Context, l model.Listener) (ListenerView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	l.ID = 0
	if err := c.checkListener(ctx, &l); err != nil {
		return ListenerView{}, err
	}
	l, err := c.st.CreateListener(ctx, l)
	if err != nil {
		return ListenerView{}, err
	}
	c.log.Info("listener added", "listener", l.Name, "proto", l.Proto, "addr", l.Addr)
	if l.Enabled {
		c.open(l)
	}
	return c.Listener(ctx, l.ID)
}

// UpdateListener replaces a listener. A running one is closed, with its
// connections, and opened again with the new settings.
func (c *Control) UpdateListener(ctx context.Context, l model.Listener) (ListenerView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	old, err := c.st.Listener(ctx, l.ID)
	if err != nil {
		return ListenerView{}, err
	}
	if err := c.checkListener(ctx, &l); err != nil {
		return ListenerView{}, err
	}
	if err := c.st.UpdateListener(ctx, l); err != nil {
		return ListenerView{}, err
	}
	c.log.Info("listener changed", "listener", l.Name, "proto", l.Proto, "addr", l.Addr, "enabled", l.Enabled)
	if old.Name != l.Name || !l.Enabled {
		c.close(old)
	}
	if l.Enabled {
		c.open(l)
	}
	return c.Listener(ctx, l.ID)
}

// SetListenerEnabled opens or closes a listener and remembers it.
func (c *Control) SetListenerEnabled(ctx context.Context, id int64, enabled bool) (ListenerView, error) {
	c.mu.Lock()
	l, err := c.st.Listener(ctx, id)
	c.mu.Unlock()
	if err != nil {
		return ListenerView{}, err
	}
	l.Enabled = enabled
	return c.UpdateListener(ctx, l)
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
	c.log.Info("listener removed", "listener", l.Name)
	return nil
}

// Connect opens an in-process connection to a running listener, for the
// admin UI's terminal (see server.Connect).
func (c *Control) Connect(name string, remote net.Addr) (net.Conn, error) {
	return c.srv.Connect(name, remote)
}

// ---- accounts

// AccountView is an account as the admin UI sees it: never the hash.
type AccountView struct {
	model.Account
	HasPassword bool `json:"has_password"`
	CanLogIn    bool `json:"can_log_in"`
}

func accountView(a model.Account) AccountView {
	return AccountView{Account: a, HasPassword: a.Password != "", CanLogIn: a.CanLogIn()}
}

// Accounts returns every account.
func (c *Control) Accounts(ctx context.Context) ([]AccountView, error) {
	as, err := c.st.Accounts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]AccountView, len(as))
	for i, a := range as {
		out[i] = accountView(a)
	}
	return out, nil
}

// Account returns one account.
func (c *Control) Account(ctx context.Context, id int64) (AccountView, error) {
	a, err := c.st.Account(ctx, id)
	return accountView(a), err
}

// NewAccount is what the admin UI sends to create an account: the
// password in clear, hashed here.
type NewAccount struct {
	// Proto is the server type the account signs in to (ssh, telnet...).
	Proto          string          `json:"proto"`
	Name           string          `json:"name"`
	Password       string          `json:"password"`
	Guest          bool            `json:"guest"`
	Keys           []string        `json:"keys"`
	Backend        string          `json:"backend"`
	BackendOptions json.RawMessage `json:"backend_options"`
}

// CreateAccount validates, stores and activates an account.
func (c *Control) CreateAccount(ctx context.Context, n NewAccount) (AccountView, error) {
	a := model.Account{Proto: n.Proto, Name: n.Name, Guest: n.Guest, Backend: n.Backend, BackendOptions: n.BackendOptions}
	for _, k := range n.Keys {
		if strings.TrimSpace(k) != "" {
			a.Keys = append(a.Keys, model.Key{Line: k})
		}
	}
	if n.Password != "" {
		if n.Guest {
			return AccountView{}, invalid(errors.New("a guest has no password"))
		}
		h, err := secret.Hash(n.Password)
		if err != nil {
			return AccountView{}, err
		}
		a.Password = h
	}
	a.Normalize()
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := invalid(c.srv.CheckAccount(a)); err != nil {
		return AccountView{}, err
	}
	a, err := c.st.CreateAccount(ctx, a)
	if err != nil {
		return AccountView{}, err
	}
	c.log.Info("account added", "account", a.Name, "type", a.Proto)
	return accountView(a), c.reloadAccounts(ctx)
}

// AccountChange is what the admin UI sends to change an account's
// settings; the password and keys have their own calls. A field left out
// keeps its stored value, so a rename does not resend the backend.
type AccountChange struct {
	Name           *string          `json:"name"`
	Guest          *bool            `json:"guest"`
	Backend        *string          `json:"backend"`
	BackendOptions *json.RawMessage `json:"backend_options"`
}

// UpdateAccount changes an account's name, guest flag and backend.
// Making an account a guest removes its password.
func (c *Control) UpdateAccount(ctx context.Context, id int64, ch AccountChange) (AccountView, error) {
	return c.changeAccount(ctx, id, func(a *model.Account) error {
		if ch.Name != nil {
			a.Name = *ch.Name
		}
		if ch.Guest != nil {
			a.Guest = *ch.Guest
		}
		if ch.Backend != nil {
			a.Backend = *ch.Backend
		}
		if ch.BackendOptions != nil {
			a.BackendOptions = *ch.BackendOptions
		}
		if a.Guest {
			a.Password = ""
		}
		return nil
	}, func(a model.Account) error {
		if a.Guest {
			if err := c.st.SetPassword(ctx, a.ID, ""); err != nil {
				return err
			}
		}
		return c.st.UpdateAccount(ctx, a)
	})
}

// SetPassword sets an account's password from clear text; "" removes
// password login.
func (c *Control) SetPassword(ctx context.Context, id int64, password string) (AccountView, error) {
	var h string
	if password != "" {
		var err error
		if h, err = secret.Hash(password); err != nil {
			return AccountView{}, err
		}
	}
	return c.changeAccount(ctx, id, func(a *model.Account) error {
		if a.Guest && h != "" {
			return errors.New("a guest has no password")
		}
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
	if err := c.st.DeleteKey(ctx, id, key); err != nil {
		return AccountView{}, err
	}
	if err := c.reloadAccounts(ctx); err != nil {
		return AccountView{}, err
	}
	return c.Account(ctx, id)
}

// DeleteAccount removes an account. Sessions already logged in go on.
func (c *Control) DeleteAccount(ctx context.Context, id int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	a, err := c.st.Account(ctx, id)
	if err != nil {
		return err
	}
	if err := c.st.DeleteAccount(ctx, id); err != nil {
		return err
	}
	c.log.Info("account removed", "account", a.Name)
	return c.reloadAccounts(ctx)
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
	if err := edit(&a); err != nil {
		return AccountView{}, invalid(err)
	}
	a.Normalize()
	if err := invalid(c.srv.CheckAccount(a)); err != nil {
		return AccountView{}, err
	}
	if err := write(a); err != nil {
		return AccountView{}, err
	}
	c.log.Info("account changed", "account", a.Name)
	if err := c.reloadAccounts(ctx); err != nil {
		return AccountView{}, err
	}
	return c.Account(ctx, id)
}

// ---- catalog and overview

// Kind is one extension registry for the admin UI.
type Kind struct {
	Kind       string        `json:"kind"`
	Extensions []plugin.Info `json:"extensions"`
}

// Catalog lists every registry: what can be chosen in a listener or an
// account, and what else is built in.
func (c *Control) Catalog() []Kind {
	var out []Kind
	for _, l := range plugin.AllListers() {
		out = append(out, Kind{Kind: l.Kind(), Extensions: l.Infos()})
	}
	return out
}

// Overview is the admin UI's first page.
type Overview struct {
	Started   time.Time `json:"started"`
	Listeners int       `json:"listeners"`
	Running   int       `json:"running"`
	Failed    int       `json:"failed"`
	Disabled  int       `json:"disabled"`
	Conns     int64     `json:"conns"`
	Accounts  int       `json:"accounts"`
}

// Overview counts listeners by state, open connections and accounts.
func (c *Control) Overview(ctx context.Context) (Overview, error) {
	ls, err := c.Listeners(ctx)
	if err != nil {
		return Overview{}, err
	}
	o := Overview{Started: c.started, Listeners: len(ls), Accounts: c.srv.AccountCount()}
	for _, l := range ls {
		switch l.State {
		case Running:
			o.Running++
		case Failed:
			o.Failed++
		case Disabled:
			o.Disabled++
		}
		o.Conns += l.Conns
	}
	return o, nil
}
