package control_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nebuloss/pipelette/internal/control"
	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/server"
	"github.com/nebuloss/pipelette/internal/store"
)

type fixture struct {
	t   *testing.T
	ctx context.Context
	st  *store.Store
	srv *server.Server
	ctl *control.Control
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	st, _, err := store.Open(ctx, filepath.Join(dir, "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	srv := server.New(slog.New(slog.DiscardHandler), server.Options{StateDir: dir})
	t.Cleanup(srv.Shutdown)
	ctl := control.New(st, srv, slog.New(slog.DiscardHandler))
	if err := ctl.Load(ctx); err != nil {
		t.Fatal(err)
	}
	return &fixture{t, ctx, st, srv, ctl}
}

// server adds a running server on a free port of loopback.
func (f *fixture) server(l model.Listener) control.ListenerView {
	f.t.Helper()
	l.Enabled = true
	l.Addr = "127.0.0.1:0"
	v, err := f.ctl.CreateListener(f.ctx, l)
	if err != nil {
		f.t.Fatal(err)
	}
	return v
}

func (f *fixture) account(listener int64, n control.NewAccount) control.AccountView {
	f.t.Helper()
	a, err := f.ctl.CreateAccount(f.ctx, listener, n)
	if err != nil {
		f.t.Fatal(err)
	}
	return a
}

func (f *fixture) change(id int64, proto string, dry bool) control.ProtocolChange {
	f.t.Helper()
	pc, err := f.ctl.ChangeProtocol(f.ctx, id, proto, dry)
	if err != nil {
		f.t.Fatalf("to %s: %v", proto, err)
	}
	return pc
}

func changeOf(pc control.ProtocolChange, part string) (control.Change, bool) {
	for _, c := range pc.Changes {
		if c.Part == part {
			return c, true
		}
	}
	return control.Change{}, false
}

const testKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl test"

// Options start at the new protocol's defaults; the parts every protocol
// has are kept; a dry run says the same as the change and writes nothing.
func TestProtocolOptionsResetDryRun(t *testing.T) {
	f := newFixture(t)
	v := f.server(model.Listener{Name: "t", Proto: "telnet", Options: json.RawMessage(`{"banner":"hello\n","linemode":true}`),
		Backend: "menu", Term: "vt220", TermForce: true, Charset: "iso-8859-1", MaxConns: 7})
	dry := f.change(v.ID, "ssh", true)
	if !dry.DryRun || dry.Server.Proto != "ssh" || len(dry.Server.Options) != 0 {
		t.Errorf("dry run: %+v", dry)
	}
	if stored, _ := f.st.Listener(f.ctx, v.ID); stored.Proto != "telnet" || len(stored.Options) == 0 {
		t.Errorf("a dry run wrote: %+v", stored)
	}
	pc := f.change(v.ID, "ssh", false)
	if pc.DryRun || len(pc.Changes) != len(dry.Changes) {
		t.Errorf("apply %+v, dry %+v", pc.Changes, dry.Changes)
	}
	s := pc.Server
	if s.Proto != "ssh" || len(s.Options) != 0 || s.Backend != "menu" || s.Term != "vt220" || !s.TermForce ||
		s.Charset != "iso-8859-1" || s.MaxConns != 7 || s.Name != "t" || s.Transport != "tcp" || s.Addrs[0] != v.Addrs[0] || !s.Enabled {
		t.Errorf("after: %+v", s)
	}
	if s.State != control.Running {
		t.Errorf("not running: %s %s", s.State, s.Error)
	}
	if c, ok := changeOf(pc, "options"); !ok || c.Action != "reset" {
		t.Errorf("options: %+v", pc.Changes)
	}
	if _, err := f.ctl.ChangeProtocol(f.ctx, v.ID, "ssh", false); err == nil {
		t.Error("ssh to ssh accepted")
	}
	if _, err := f.ctl.ChangeProtocol(f.ctx, v.ID, "nope", true); err == nil {
		t.Error("unknown protocol accepted")
	}
}

// A PUT with another proto applies the same rules; options it sends that
// are not the stored ones are the new protocol's, and taken.
func TestProtocolPut(t *testing.T) {
	f := newFixture(t)
	v := f.server(model.Listener{Name: "t", Proto: "telnet", Options: json.RawMessage(`{"banner":"hello\n"}`)})
	l := v.Listener
	l.Proto = "raw"
	got, err := f.ctl.UpdateListener(f.ctx, l, nil)
	if err != nil || len(got.Options) != 0 || got.Proto != "raw" {
		t.Fatalf("carried over: %+v %v", got, err)
	}
	l = got.Listener
	l.Proto, l.Options = "telnet", json.RawMessage(`{"linemode":true}`)
	got, err = f.ctl.UpdateListener(f.ctx, l, nil)
	if err != nil || string(got.Options) != `{"linemode":true}` {
		t.Fatalf("sent: %s %v", got.Options, err)
	}
}

// The terminal: none without an emulation, the starting type after one,
// a fixed type where clients never say, the client's where they do, the
// client's instead of IBM displays.
func TestProtocolTerminal(t *testing.T) {
	f := newFixture(t)
	// The client's type on telnet: on NS/VT, its starting type.
	v := f.server(model.Listener{Name: "a", Proto: "telnet"})
	s := f.change(v.ID, "hpvt", false).Server
	if s.Term != "hp2392" || s.TermForce {
		t.Errorf("telnet to hpvt: %s %v", s.Term, s.TermForce)
	}
	// NS/VT's one type: on telnet the fallback of the client's.
	pc := f.change(v.ID, "telnet", false)
	if s := pc.Server; s.Term != "hp2392" || s.TermForce {
		t.Errorf("hpvt to telnet: %s %v", s.Term, s.TermForce)
	}
	if c, _ := changeOf(pc, "terminal"); c.Action != "changed" {
		t.Errorf("hpvt to telnet: %+v", c)
	}
	// A fixed type stays the one type where clients never say.
	v = f.server(model.Listener{Name: "b", Proto: "ssh", Term: "vt220", TermForce: true})
	if s := f.change(v.ID, "raw", false).Server; s.Term != "vt220" || s.TermForce {
		t.Errorf("ssh fixed to raw: %s %v", s.Term, s.TermForce)
	}
	// IBM displays are telnet's: the client's type elsewhere.
	v = f.server(model.Listener{Name: "c", Proto: "telnet", Options: json.RawMessage(`{"ibm":"3270"}`), Backend: "forms"})
	pc = f.change(v.ID, "ssh", false)
	if s := pc.Server; s.TermForce || len(s.Options) != 0 || s.Backend != "forms" {
		t.Errorf("ibm to ssh: %+v", s.Listener)
	}
	if c, _ := changeOf(pc, "terminal"); c.Action != "reset" || !strings.Contains(c.Text, "IBM 3270") {
		t.Errorf("ibm to ssh: %+v", c)
	}
	// No emulation: no terminal, no application.
	v = f.server(model.Listener{Name: "d", Proto: "telnet", Backend: "menu", Term: "vt220", TermForce: true})
	pc = f.change(v.ID, "chargen", false)
	if s := pc.Server; s.Backend != "" || len(s.BackendOptions) != 0 || s.TermForce || s.Term != model.DefaultTerm {
		t.Errorf("to chargen: %+v", s.Listener)
	}
	for _, part := range []string{"terminal", "application"} {
		if c, _ := changeOf(pc, part); c.Action != "cleared" {
			t.Errorf("to chargen, %s: %+v", part, c)
		}
	}
	// And back: the new protocol's start, the default application.
	pc = f.change(v.ID, "hpvt", false)
	if s := pc.Server; s.Backend != "" || s.Term != "hp2392" || s.TermForce {
		t.Errorf("chargen to hpvt: %+v", s.Listener)
	}
	if c, _ := changeOf(pc, "application"); c.Action != "reset" {
		t.Errorf("chargen to hpvt: %+v", c)
	}
}

// Accounts are kept: renamed where the new protocol writes the name
// otherwise, flagged (and not loaded) where they do not fit.
func TestProtocolAccounts(t *testing.T) {
	f := newFixture(t)
	v := f.server(model.Listener{Name: "s", Proto: "ssh"})
	guest := f.account(v.ID, control.NewAccount{Name: "guest"})
	keyed := f.account(v.ID, control.NewAccount{Name: "kim", Keys: []string{testKey}})
	long := f.account(v.ID, control.NewAccount{Name: "much-too-long-for-mpe", Password: "pw"})
	if n := f.srv.Users("s").Len(); n != 3 {
		t.Fatalf("%d loaded", n)
	}

	// Telnet takes no keys: kim is kept, flagged, not loaded.
	pc := f.change(v.ID, "telnet", false)
	if len(pc.Accounts) != 1 || pc.Accounts[0].ID != keyed.ID || !strings.Contains(pc.Accounts[0].Problem, "keys") {
		t.Errorf("to telnet: %+v", pc.Accounts)
	}
	as, _ := f.ctl.AccountsOf(f.ctx, v.ID)
	if len(as) != 3 {
		t.Fatalf("accounts: %+v", as)
	}
	for _, a := range as {
		if (a.Problem != "") != (a.ID == keyed.ID) {
			t.Errorf("%s: problem %q", a.Name, a.Problem)
		}
	}
	if n := f.srv.Users("s").Len(); n != 2 {
		t.Errorf("%d loaded on telnet", n)
	}
	// An edit that keeps its problem is taken; one that adds one is not.
	if _, err := f.ctl.SetPassword(f.ctx, keyed.ID, "pw"); err != nil {
		t.Errorf("password of a flagged account: %v", err)
	}
	bad := "two words"
	if _, err := f.ctl.UpdateAccount(f.ctx, keyed.ID, control.AccountChange{Name: &bad}); err == nil {
		t.Error("a new problem accepted")
	}
	a, _ := f.ctl.Account(f.ctx, keyed.ID)
	if _, err := f.ctl.DeleteKey(f.ctx, keyed.ID, a.Keys[0].ID); err != nil {
		t.Fatal(err)
	}
	if a, _ := f.ctl.Account(f.ctx, keyed.ID); a.Problem != "" {
		t.Errorf("fixed, still flagged: %q", a.Problem)
	}
	if n := f.srv.Users("s").Len(); n != 3 {
		t.Errorf("%d loaded once fixed", n)
	}

	// NS/VT: MPE users, upper case; a name MPE cannot have is flagged.
	dry := f.change(v.ID, "hpvt", true)
	if a, _ := f.ctl.Account(f.ctx, guest.ID); a.Name != "guest" {
		t.Errorf("a dry run renamed: %+v", a)
	}
	pc = f.change(v.ID, "hpvt", false)
	if len(pc.Accounts) != len(dry.Accounts) {
		t.Errorf("apply %+v, dry %+v", pc.Accounts, dry.Accounts)
	}
	fits := map[int64]control.AccountFit{}
	for _, a := range pc.Accounts {
		fits[a.ID] = a
	}
	if g := fits[guest.ID]; g.Rename != "GUEST" || g.Problem != "" {
		t.Errorf("guest: %+v", g)
	}
	if k := fits[keyed.ID]; k.Rename != "KIM" {
		t.Errorf("kim: %+v", k)
	}
	if l := fits[long.ID]; l.Problem == "" {
		t.Errorf("long name: %+v", l)
	}
	if a, _ := f.ctl.Account(f.ctx, guest.ID); a.Name != "GUEST" || a.Problem != "" {
		t.Errorf("guest stored: %+v", a)
	}

	// No accounts at all: every one kept, unused, none loaded.
	pc = f.change(v.ID, "echo", false)
	if len(pc.Accounts) != 3 {
		t.Errorf("to echo: %+v", pc.Accounts)
	}
	if as, _ := f.ctl.AccountsOf(f.ctx, v.ID); len(as) != 3 || as[0].Problem == "" {
		t.Errorf("on echo: %+v", as)
	}
	if v, _ := f.ctl.Listener(f.ctx, v.ID); v.State != control.Running {
		t.Errorf("echo: %s %s", v.State, v.Error)
	}
	// Back on telnet: they sign in again.
	f.change(v.ID, "telnet", false)
	if n := f.srv.Users("s").Len(); n != 3 {
		t.Errorf("%d loaded back on telnet", n)
	}
}

// Two accounts that one protocol writes the same: the second is flagged,
// not renamed.
func TestProtocolAccountsCollide(t *testing.T) {
	f := newFixture(t)
	v := f.server(model.Listener{Name: "t", Proto: "telnet"})
	f.account(v.ID, control.NewAccount{Name: "GUEST"})
	low := f.account(v.ID, control.NewAccount{Name: "guest"})
	pc := f.change(v.ID, "hpvt", false)
	if len(pc.Accounts) != 1 || pc.Accounts[0].ID != low.ID || pc.Accounts[0].Rename != "" || pc.Accounts[0].Problem == "" {
		t.Errorf("collision: %+v", pc.Accounts)
	}
}
