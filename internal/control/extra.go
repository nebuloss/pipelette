package control

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/server"
	"github.com/nebuloss/pipelette/internal/store"
)

// ---- Settings: limits

// settingMaxConns keys the global connection limit in the settings table.
const settingMaxConns = "max_conns"

// Limits are the global limits and what they count now.
type Limits struct {
	// MaxConns: connections at most, every server together (admin
	// terminals and proxied connections included); a server's own
	// max_conns applies as well.
	MaxConns int `json:"max_conns"`
	// Conns are open now, every server together.
	Conns int `json:"conns"`
}

// Limits returns the global limits, live.
func (c *Control) Limits() Limits {
	open, max := c.srv.Conns()
	return Limits{MaxConns: max, Conns: open}
}

// loadLimits applies the stored limits to the server; none stored, the
// defaults.
func (c *Control) loadLimits(ctx context.Context) error {
	v, ok, err := c.st.Setting(ctx, settingMaxConns)
	if err != nil {
		return err
	}
	n := model.DefaultMaxConnsAll
	if ok {
		if n, err = strconv.Atoi(v); err != nil || model.CheckMaxConnsAll(n) != nil {
			c.log.Warn("The stored global connection limit is not valid: using the default", "value", v, "default", model.DefaultMaxConnsAll)
			n = model.DefaultMaxConnsAll
		}
	}
	c.srv.SetMaxConns(n)
	return nil
}

// SetMaxConns sets the global connection limit: stored, then applied at
// once. Lowered under what is open, nothing is closed: new connections
// are refused until fewer are open.
func (c *Control) SetMaxConns(ctx context.Context, n int) (Limits, error) {
	if err := model.CheckMaxConnsAll(n); err != nil {
		return Limits{}, invalid(err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.st.SetSetting(ctx, settingMaxConns, strconv.Itoa(n)); err != nil {
		return Limits{}, err
	}
	c.srv.SetMaxConns(n)
	c.log.Info("Set the connections at most, all servers together", "max_conns", n)
	return c.Limits(), nil
}

// ---- Settings: extensions turned on and off

// lister is the registry of a kind, or nil.
func lister(kind string) plugin.Lister {
	for _, l := range plugin.AllListers() {
		if l.Kind() == kind {
			return l
		}
	}
	return nil
}

// loadSwitches applies the stored switches to the registries.
func (c *Control) loadSwitches(ctx context.Context) error {
	off, err := c.st.ExtensionsOff(ctx)
	if err != nil {
		return err
	}
	for _, l := range plugin.AllListers() {
		l.SetOff(off[l.Kind()])
	}
	return nil
}

// SetExtension turns an extension on or off, everywhere at once. The
// servers a transport, protocol or backend serves are opened again with
// it: turned off, they show why they stopped; turned on, they start.
// Other kinds (shell commands, telnet options, terminals, screens) apply
// to the next session. Transports and character sets have no switch.
func (c *Control) SetExtension(ctx context.Context, kind, name string, on bool) error {
	// The transport has no switch: plain TCP is the only one, and turning
	// it off would only stop every server.
	if kind == plugin.Transports.Kind() {
		return invalid(errors.New("transports are always on"))
	}
	// Nor the character sets: a server's set is what its clients are
	// set to, and the session layer has no "off" to fall back to.
	if kind == plugin.Charsets.Kind() {
		return invalid(errors.New("character sets are always on"))
	}
	l := lister(kind)
	if l == nil {
		return invalid(fmt.Errorf("unknown kind %q", kind))
	}
	if _, ok := l.Info(name); !ok {
		return invalid(fmt.Errorf("unknown %s %q", kind, name))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	off := l.Off()
	// Already so: nothing to do. Opening its servers again would close
	// every connection they have.
	if slices.Contains(off, name) != on {
		return nil
	}
	if err := c.st.SetExtension(ctx, kind, name, on); err != nil {
		return err
	}
	if on {
		off = remove(off, name)
	} else {
		off = append(remove(off, name), name)
	}
	l.SetOff(off)
	c.log.Info("Turned an extension on or off", "kind", kind, "name", name, "on", on)

	ls, err := c.st.Listeners(ctx)
	if err != nil {
		return err
	}
	for _, li := range ls {
		uses := (kind == plugin.Protocols.Kind() && li.Proto == name) ||
			(kind == plugin.Backends.Kind() && li.Backend == name)
		if !uses || !li.Enabled {
			continue
		}
		if on {
			c.open(ctx, li)
		} else {
			c.close(li)
			c.errMu.Lock()
			c.openErr[li.ID] = fmt.Sprintf("%s %s is turned off in Settings", kind, name)
			c.errMu.Unlock()
		}
	}
	return nil
}

func remove(list []string, name string) []string {
	out := list[:0:0]
	for _, n := range list {
		if n != name {
			out = append(out, n)
		}
	}
	return out
}

// ---- API tokens

// Tokens lists the API tokens, without their secrets.
func (c *Control) Tokens(ctx context.Context) ([]store.Token, error) { return c.st.Tokens(ctx) }

// AddToken creates an API token; the secret is returned once.
func (c *Control) AddToken(ctx context.Context, name, scope string) (store.Token, string, error) {
	name = strings.TrimSpace(name)
	if err := store.CheckToken(name, scope); err != nil {
		return store.Token{}, "", invalid(err)
	}
	t, secret, err := c.st.AddToken(ctx, name, scope)
	if err == nil {
		c.log.Info("Added an API token", "token", name, "scope", scope)
	}
	return t, secret, err
}

// DeleteToken revokes an API token.
func (c *Control) DeleteToken(ctx context.Context, id int64) error {
	err := c.st.DeleteToken(ctx, id)
	if err == nil {
		c.log.Info("Revoked an API token", "id", id)
	}
	return err
}

// tokenTouches limits last-use writes to one a minute per token.
var tokenTouches sync.Map // id -> time.Time

// TokenBySecret is the token of a Bearer secret, its use recorded.
func (c *Control) TokenBySecret(ctx context.Context, secret string) (store.Token, error) {
	t, err := c.st.TokenBySecret(ctx, secret)
	if err != nil {
		return t, err
	}
	now := time.Now()
	if last, ok := tokenTouches.Load(t.ID); !ok || now.Sub(last.(time.Time)) > time.Minute {
		tokenTouches.Store(t.ID, now)
		_ = c.st.TouchToken(ctx, t.ID, now)
	}
	return t, nil
}

// ---- the connection log

// record writes a finished connection (server.Options.OnConn).
func (c *Control) record(sc server.Conn) {
	if sc.ListenerID == 0 {
		return
	}
	conn := connOf(sc)
	if err := c.st.AddConnection(context.Background(), conn); err != nil {
		c.log.Warn("Could not record the connection", "err", err)
	}
}

func connOf(sc server.Conn) store.Connection {
	conn := store.Connection{Listener: sc.ListenerID, Started: sc.Started, Ended: sc.Ended, Remote: sc.Remote, Via: "network",
		User: sc.User, In: sc.In, Out: sc.Out, Outcome: "closed", Error: sc.Err, ProxyID: sc.ProxyID, ReachedID: sc.ReachedID}
	switch {
	case sc.Admin:
		conn.Via = "admin"
	case sc.ProxyID != 0:
		conn.Via = "proxy"
	}
	switch {
	case sc.Refused && sc.Limit == server.LimitAll:
		conn.Outcome, conn.Error = "refused", "connections at most, all servers together, reached"
	case sc.Refused:
		conn.Outcome, conn.Error = "refused", "max_conns reached"
	case sc.Ended.IsZero():
		conn.Outcome = "open"
	case sc.Err != "":
		conn.Outcome = "error"
	}
	return conn
}

// Connections is the connection log: the open connections first, then the
// latest ended, newest first; of one server (listener > 0) or all.
func (c *Control) Connections(ctx context.Context, listener int64, limit int) ([]store.Connection, error) {
	if limit <= 0 || limit > store.KeepConnections {
		limit = 200
	}
	ls, err := c.st.Listeners(ctx)
	if err != nil {
		return nil, err
	}
	out := []store.Connection{}
	for _, l := range ls {
		if listener > 0 && l.ID != listener {
			continue
		}
		open := c.srv.OpenConns(l.Name)
		for i := len(open) - 1; i >= 0; i-- {
			out = append(out, connOf(open[i]))
		}
	}
	past, err := c.st.Connections(ctx, listener, limit)
	if err != nil {
		return nil, err
	}
	return append(out, past...), nil
}

// ---- the admin API's log

// RecordAPI writes one admin API call to the log.
func (c *Control) RecordAPI(r store.APIRequest) {
	if err := c.st.AddAPIRequest(context.Background(), r); err != nil {
		c.log.Warn("Could not record the API call", "err", err)
	}
}

// APIRequests returns the latest admin API calls, newest first.
func (c *Control) APIRequests(ctx context.Context, limit int) ([]store.APIRequest, error) {
	if limit <= 0 || limit > store.KeepAPIRequests {
		limit = 200
	}
	return c.st.APIRequests(ctx, limit)
}

// IDOf is the row id of the server or account (kind) with this UID.
func (c *Control) IDOf(ctx context.Context, kind store.Kind, uid string) (int64, error) {
	return c.st.IDOf(ctx, kind, uid)
}
