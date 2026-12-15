package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/nebuloss/pipelette/internal/model"
)

func open(t *testing.T) (*Store, string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "p.db")
	s, created, err := Open(context.Background(), file)
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Error("a new file is not reported created")
	}
	t.Cleanup(func() { s.Close() })
	return s, file
}

func TestReopenKeepsData(t *testing.T) {
	ctx := context.Background()
	s, file := open(t)
	l := model.Listener{Name: "ssh", Enabled: true, Proto: "ssh", Addr: ":22", Transport: "tcp", Term: "vt100", MaxConns: 32,
		Options: []byte(`{"algorithms":"legacy"}`)}
	l, err := s.CreateListener(ctx, l)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	s2, created, err := Open(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if created {
		t.Error("reopened file reported created")
	}
	got, err := s2.Listener(ctx, l.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "ssh" || !got.Enabled || string(got.Options) != `{"algorithms":"legacy"}` || got.BackendOptions != nil {
		t.Errorf("got %+v", got)
	}
}

func TestListenerCRUD(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)
	a, err := s.CreateListener(ctx, model.Listener{Name: "a", Proto: "raw", Addr: ":1", Transport: "tcp", Term: "vt100"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateListener(ctx, model.Listener{Name: "a", Proto: "raw", Addr: ":2", Transport: "tcp", Term: "vt100"}); !errors.Is(err, ErrConflict) {
		t.Errorf("duplicate name: %v", err)
	}
	a.Addr = ":3"
	if err := s.UpdateListener(ctx, a); err != nil {
		t.Fatal(err)
	}
	ls, _ := s.Listeners(ctx)
	if len(ls) != 1 || ls[0].Addr != ":3" {
		t.Errorf("listeners: %+v", ls)
	}
	if err := s.DeleteListener(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteListener(ctx, a.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second delete: %v", err)
	}
	if _, err := s.Listener(ctx, a.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("get deleted: %v", err)
	}
	if err := s.UpdateListener(ctx, a); !errors.Is(err, ErrNotFound) {
		t.Errorf("update deleted: %v", err)
	}
}

func TestAccountsAndKeys(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)
	l, err := s.CreateListener(ctx, model.Listener{Name: "ssh", Enabled: true, Proto: "ssh", Addr: ":22", Transport: "tcp", Term: "vt100", MaxConns: 32})
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.CreateAccount(ctx, model.Account{Listener: l.ID, Name: "u", Password: "h", Keys: []model.Key{{Line: "k1"}}})
	if err != nil {
		t.Fatal(err)
	}
	if a.ID == 0 || a.Keys[0].ID == 0 {
		t.Errorf("ids not set: %+v", a)
	}
	k2, err := s.AddKey(ctx, a.ID, "k2")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddKey(ctx, a.ID, "k2"); !errors.Is(err, ErrConflict) {
		t.Errorf("duplicate key: %v", err)
	}
	if _, err := s.AddKey(ctx, 999, "k"); !errors.Is(err, ErrNotFound) {
		t.Errorf("key of no account: %v", err)
	}
	if err := s.SetPassword(ctx, a.ID, "h2"); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Account(ctx, a.ID)
	if got.Password != "h2" || len(got.Keys) != 2 {
		t.Errorf("account: %+v", got)
	}
	if err := s.DeleteKey(ctx, a.ID, k2.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteKey(ctx, a.ID+1, a.Keys[0].ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("key of another account deleted: %v", err)
	}
	if err := s.DeleteAccount(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	all, _ := s.Accounts(ctx)
	if len(all) != 0 {
		t.Errorf("accounts left: %+v", all)
	}
	var n int
	s.db.QueryRow(`SELECT count(*) FROM account_keys`).Scan(&n)
	if n != 0 {
		t.Errorf("%d keys left after the account went", n)
	}
}

// A database of migration 002 (accounts per server type, servers with a
// selection): each account is copied into the servers of its type that
// let it in, keys included.
func TestMigrateAccountsPerServer(t *testing.T) {
	ctx := context.Background()
	file := filepath.Join(t.TempDir(), "v2.db")
	db, err := sql.Open("sqlite", "file:"+file+"?_pragma=foreign_keys(ON)")
	if err != nil {
		t.Fatal(err)
	}
	var qs []string
	for _, f := range []string{"res/migrations/001_init.sql", "res/migrations/002_accounts_per_type.sql"} {
		b, err := migrations.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		qs = append(qs, string(b))
	}
	qs = append(qs, `PRAGMA user_version = 2`,
		`INSERT INTO accounts (id, proto, name, password, guest, backend) VALUES
			(1, 'ssh', 'ann', 'h', 0, 'menu'), (2, 'ssh', 'bob', '', 1, ''), (3, 'telnet', 'ann', 'h2', 0, '')`,
		`INSERT INTO account_keys (account_id, line) VALUES (1, 'k1')`,
		`INSERT INTO listeners (id, name, enabled, proto, transport, addr, term, max_conns, accounts_only, accounts) VALUES
			(10, 'ssh', 1, 'ssh', 'tcp', ':22', 'vt100', 32, 0, '[]'),
			(11, 'ssh-legacy', 1, 'ssh', 'tcp', ':2222', 'vt100', 32, 1, '[2]'),
			(12, 'telnet', 1, 'telnet', 'tcp', ':23', 'vt100', 32, 0, '[]'),
			(13, 'echo', 1, 'echo', 'tcp', ':7', 'vt100', 32, 0, '[]')`)
	for _, q := range qs {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(q, err)
		}
	}
	db.Close()

	s, _, err := Open(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	names := func(id int64) map[string]model.Account {
		as, err := s.AccountsOf(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]model.Account{}
		for _, a := range as {
			out[a.Name] = a
		}
		return out
	}
	ssh := names(10)
	if len(ssh) != 2 || ssh["ann"].Password != "h" || ssh["ann"].Backend != "menu" || len(ssh["ann"].Keys) != 1 || !ssh["bob"].Guest {
		t.Errorf("ssh: %+v", ssh)
	}
	if legacy := names(11); len(legacy) != 1 || !legacy["bob"].Guest {
		t.Errorf("ssh-legacy (only bob selected): %+v", legacy)
	}
	if tel := names(12); len(tel) != 1 || tel["ann"].Password != "h2" || len(tel["ann"].Keys) != 0 {
		t.Errorf("telnet: %+v", tel)
	}
	if len(names(13)) != 0 {
		t.Error("accounts on echo")
	}
	// Names are unique per server; a server takes its accounts with it.
	if _, err := s.CreateAccount(ctx, model.Account{Listener: 10, Name: "ann"}); !errors.Is(err, ErrConflict) {
		t.Errorf("second ann on ssh: %v", err)
	}
	if _, err := s.CreateAccount(ctx, model.Account{Listener: 13, Name: "ann"}); err != nil {
		t.Errorf("ann on another server: %v", err)
	}
	if err := s.DeleteListener(ctx, 10); err != nil {
		t.Fatal(err)
	}
	var n int
	s.db.QueryRow(`SELECT count(*) FROM account_keys`).Scan(&n)
	if len(names(10)) != 0 || n != 0 {
		t.Errorf("ssh's accounts or keys left: %d keys", n)
	}
}
