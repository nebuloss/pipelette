package store

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"path/filepath"
	"sort"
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

// A database of migration 009: the accounts of an NS/VT server become
// MPE users, USER.ACCOUNT, of the account its mpe emulation named
// (PIPELINE by default), with its home group; the mpe emulation loses
// its account and group options; an NS/VT server's user without logon
// is USER.ACCOUNT too.
func TestMigrateMPEAccounts(t *testing.T) {
	ctx := context.Background()
	file := filepath.Join(t.TempDir(), "v9.db")
	db, err := sql.Open("sqlite", "file:"+file+"?_pragma=foreign_keys(ON)")
	if err != nil {
		t.Fatal(err)
	}
	names, _ := fs.Glob(migrations, "res/migrations/*.sql")
	sort.Strings(names)
	var qs []string
	for _, f := range names[:9] {
		b, err := migrations.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		qs = append(qs, string(b))
	}
	qs = append(qs, `PRAGMA user_version = 9`,
		`INSERT INTO listeners (id, uid, name, enabled, proto, transport, addr, backend, backend_options, term, max_conns, options) VALUES
			(1, 'u1', 'vt', 1, 'hpvt', 'tcp', ':1570', '', '', 'hp2392', 32, ''),
			(2, 'u2', 'vt-mpe', 1, 'hpvt', 'tcp', ':1571', 'mpe', '{"account":"dev","group":"work"}', 'hp2392', 32, '{"login":false,"user":"ops"}'),
			(3, 'u3', 'tn', 1, 'telnet', 'tcp', ':23', 'mpe', '{"account":"dev"}', 'vt100', 32, ''),
			(4, 'u4', 'vt-bad', 1, 'hpvt', 'tcp', ':1572', '', '', 'hp2392', 32, '{"login":false,"user":"no body"}')`,
		`INSERT INTO accounts (id, uid, listener_id, name, password, guest, backend, backend_options) VALUES
			(1, 'a1', 1, 'test', 'h', 0, '', ''),
			(2, 'a2', 1, 'TEST', 'h', 0, '', ''),
			(3, 'a3', 1, 'manager.sys', 'h', 0, '', ''),
			(4, 'a4', 1, 'jean-pierre', '', 1, 'mpe', '{"account":"x1","group":"g1"}'),
			(5, 'a5', 2, 'ann', 'h', 0, '', ''),
			(6, 'a6', 3, 'bob', 'h', 0, 'mpe', '{"group":"work"}')`)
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
	want := map[int64][2]string{
		1: {"TEST.PIPELINE", ""},
		2: {"U2.PIPELINE", ""}, // TEST again once in upper case
		3: {"MANAGER.SYS", ""},
		// Its own mpe options apply: the server forces no emulation.
		4: {"U4.X1", `{"home_group":"G1"}`},
		5: {"ANN.DEV", `{"home_group":"WORK"}`},
		6: {"bob", ""}, // telnet: unchanged
	}
	for id, w := range want {
		a, err := s.Account(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if a.Name != w[0] || string(a.Attrs) != w[1] {
			t.Errorf("account %d: %q %s, want %q %s", id, a.Name, a.Attrs, w[0], w[1])
		}
		if a.Backend == "mpe" && a.BackendOptions != nil {
			t.Errorf("account %d keeps mpe options %s", id, a.BackendOptions)
		}
	}
	for id, w := range map[int64][2]string{
		1: {``, ``},
		2: {`{"login":false,"user":"OPS.DEV"}`, ``},
		3: {``, ``},
		4: {`{"login":false}`, ``},
	} {
		l, err := s.Listener(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if string(l.Options) != w[0] || (w[1] == "" && l.BackendOptions != nil) {
			t.Errorf("listener %d: options %s, backend options %s", id, l.Options, l.BackendOptions)
		}
	}
}
