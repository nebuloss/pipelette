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
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/store"
	"github.com/nebuloss/pipelette/internal/term"
)

// defaults is what a new database starts with: the classic listener set
// and a guest account, so a fresh install answers at once.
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
	c.log.Info("Created a new database with the default servers and guest accounts", "listeners", len(d.Listeners), "accounts", accounts)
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
	return c.srv.SetAccounts(l.Name, l.Proto, as)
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
		c.log.Error("Could not start the server", "listener", l.Name, "addr", l.Addr, "err", err)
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
	c.log.Info("Added a server", "listener", l.Name, "proto", l.Proto, "addr", l.Addr)
	if l.Enabled {
		c.open(ctx, l)
	}
	return c.Listener(ctx, l.ID)
}

// UpdateListener replaces a listener. A running one is closed, with its
// connections, and opened again with the new settings.
//
// enabled nil keeps whether it is on as stored, read under the same lock as
// the update: a settings save never undoes the switch flipped just before.
func (c *Control) UpdateListener(ctx context.Context, l model.Listener, enabled *bool) (ListenerView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.updateListener(ctx, l, enabled)
}

func (c *Control) updateListener(ctx context.Context, l model.Listener, enabled *bool) (ListenerView, error) {
	old, err := c.st.Listener(ctx, l.ID)
	if err != nil {
		return ListenerView{}, err
	}
	l.Enabled = old.Enabled
	if enabled != nil {
		l.Enabled = *enabled
	}
	// A server's type is chosen when it is added: its accounts and
	// settings are the protocol's. Another protocol is another server.
	if l.Proto != old.Proto {
		return ListenerView{}, invalid(fmt.Errorf("a server keeps its type (%s): add a %s server instead", old.Proto, l.Proto))
	}
	if err := c.checkListener(ctx, &l); err != nil {
		return ListenerView{}, err
	}
	if err := c.st.UpdateListener(ctx, l); err != nil {
		return ListenerView{}, err
	}
	c.log.Info("Changed a server", "listener", l.Name, "proto", l.Proto, "addr", l.Addr, "enabled", l.Enabled)
	// A rename and nothing else: the running listener takes the new name
	// in place, its connections go on.
	renamed := old
	renamed.Name = l.Name
	if old.Name != l.Name && sameListener(renamed, l) {
		if c.srv.Rename(old.Name, l.Name) {
			return c.Listener(ctx, l.ID)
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
					return ListenerView{}, rerr
				}
				c.errMu.Lock()
				delete(c.openErr, l.ID)
				c.errMu.Unlock()
				return ListenerView{}, invalid(fmt.Errorf("not applied, it still runs as before: %w", err))
			}
		}
	}
	return c.Listener(ctx, l.ID)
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

// ---- accounts

// AccountView is an account as the admin UI sees it: never a hash, its
// password's or a secret attribute's.
type AccountView struct {
	model.Account
	HasPassword bool `json:"has_password"`
	CanLogIn    bool `json:"can_log_in"`
	// Attrs are its protocol's attributes (plugin.AccountSpec) but the
	// secrets; SecretsSet names the secret ones that are set.
	Attrs      json.RawMessage `json:"attrs,omitempty"`
	SecretsSet []string        `json:"secrets_set,omitempty"`
}

func accountView(a model.Account, proto string) AccountView {
	v := AccountView{Account: a, HasPassword: a.Password != "", CanLogIn: a.CanLogIn()}
	v.Attrs, v.SecretsSet = accountSpec(proto).PublicAttrs(a.Attrs)
	return v
}

// accountSpec is the account attributes of a protocol; nil for none.
func accountSpec(proto string) *plugin.AccountSpec {
	info, _ := plugin.Protocols.Info(proto)
	return info.Account
}

// Accounts returns every account.
func (c *Control) Accounts(ctx context.Context) ([]AccountView, error) {
	ls, err := c.st.Listeners(ctx)
	if err != nil {
		return nil, err
	}
	proto := map[int64]string{}
	for _, l := range ls {
		proto[l.ID] = l.Proto
	}
	as, err := c.st.Accounts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]AccountView, len(as))
	for i, a := range as {
		out[i] = accountView(a, proto[a.Listener])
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
		out[i] = accountView(a, l.Proto)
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
	return accountView(a, l.Proto), nil
}

// NewAccount is what the admin UI sends to create an account: the
// password in clear, hashed here.
type NewAccount struct {
	Name           string          `json:"name"`
	Password       string          `json:"password"`
	Guest          bool            `json:"guest"`
	Keys           []string        `json:"keys"`
	Backend        string          `json:"backend"`
	BackendOptions json.RawMessage `json:"backend_options"`
	Term           string          `json:"term"`
	// Attrs are its protocol's attributes (plugin.AccountSpec), secret
	// ones in clear, hashed here.
	Attrs json.RawMessage `json:"attrs"`
}

// CreateAccount validates, stores and activates an account.
func (c *Control) CreateAccount(ctx context.Context, listener int64, n NewAccount) (AccountView, error) {
	a := model.Account{Listener: listener, Name: n.Name, Guest: n.Guest, Backend: n.Backend, BackendOptions: n.BackendOptions, Term: strings.TrimSpace(n.Term)}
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
	c.mu.Lock()
	defer c.mu.Unlock()
	l, err := c.st.Listener(ctx, listener)
	if err != nil {
		return AccountView{}, err
	}
	if a.Attrs, err = accountSpec(l.Proto).MergeAttrs(nil, n.Attrs, secret.Hash); err != nil {
		return AccountView{}, invalid(err)
	}
	a.Normalize()
	c.srv.NormalizeAccount(l.Proto, &a)
	if err := invalid(c.srv.CheckAccount(l.Proto, a)); err != nil {
		return AccountView{}, err
	}
	a, err = c.st.CreateAccount(ctx, a)
	if err != nil {
		return AccountView{}, err
	}
	c.log.Info("Added an account", "account", a.Name, "listener", l.Name)
	return accountView(a, l.Proto), c.reloadAccounts(ctx, listener)
}

// AccountChange is what the admin UI sends to change an account's
// settings; the password and keys have their own calls. A field left out
// keeps its stored value, so a rename does not resend the backend.
type AccountChange struct {
	Name           *string          `json:"name"`
	Guest          *bool            `json:"guest"`
	Backend        *string          `json:"backend"`
	BackendOptions *json.RawMessage `json:"backend_options"`
	Term           *string          `json:"term"`
	// Attrs change its protocol's attributes: the plain ones given
	// replace the stored ones (one left out goes back to its default); a
	// secret left out is kept, null or "" clears it, a string (in clear)
	// sets it (plugin.AccountSpec.MergeAttrs).
	Attrs *json.RawMessage `json:"attrs"`
}

// UpdateAccount changes an account's name, guest flag, backend and
// attributes. Making an account a guest removes its password.
func (c *Control) UpdateAccount(ctx context.Context, id int64, ch AccountChange) (AccountView, error) {
	return c.changeAccount(ctx, id, func(a *model.Account, proto string) error {
		if ch.Attrs != nil {
			attrs, err := accountSpec(proto).MergeAttrs(a.Attrs, *ch.Attrs, secret.Hash)
			if err != nil {
				return err
			}
			a.Attrs = attrs
		}
		if ch.Term != nil {
			a.Term = strings.TrimSpace(*ch.Term)
		}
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
	return c.changeAccount(ctx, id, func(a *model.Account, _ string) error {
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
	return c.changeAccount(ctx, id, func(a *model.Account, _ string) error {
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
	c.log.Info("Removed an account", "account", a.Name)
	return c.reloadAccounts(ctx, a.Listener)
}

// changeAccount loads an account, applies edit, validates the result,
// stores it with write and reloads the account table.
func (c *Control) changeAccount(ctx context.Context, id int64, edit func(a *model.Account, proto string) error, write func(model.Account) error) (AccountView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	a, err := c.st.Account(ctx, id)
	if err != nil {
		return AccountView{}, err
	}
	l, err := c.st.Listener(ctx, a.Listener)
	if err != nil {
		return AccountView{}, err
	}
	if err := edit(&a, l.Proto); err != nil {
		return AccountView{}, invalid(err)
	}
	a.Normalize()
	c.srv.NormalizeAccount(l.Proto, &a)
	if err := invalid(c.srv.CheckAccount(l.Proto, a)); err != nil {
		return AccountView{}, err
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
		out = append(out, k)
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
	as, err := c.st.Accounts(ctx)
	if err != nil {
		return Overview{}, err
	}
	o := Overview{Started: c.started, Listeners: len(ls), Accounts: len(as)}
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
