package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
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
	if len(ssh) != 2 || ssh["ann"].Password != "h" || ssh["ann"].Backend != "menu" || len(ssh["ann"].Keys) != 1 || !ssh["bob"].Open() {
		t.Errorf("ssh: %+v", ssh)
	}
	if legacy := names(11); len(legacy) != 1 || !legacy["bob"].Open() {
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

// openAt makes a database at schema version v with what qs insert,
// then opens it: the later migrations run.
func openAt(t *testing.T, v int, qs ...string) *Store {
	t.Helper()
	ctx := context.Background()
	file := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", "file:"+file+"?_pragma=foreign_keys(ON)")
	if err != nil {
		t.Fatal(err)
	}
	names, _ := fs.Glob(migrations, "res/migrations/*.sql")
	sort.Strings(names)
	var all []string
	for _, f := range names[:v] {
		b, err := migrations.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, string(b))
	}
	all = append(all, fmt.Sprintf(`PRAGMA user_version = %d`, v))
	for _, q := range append(all, qs...) {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(q, err)
		}
	}
	db.Close()
	s, _, err := Open(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// checkMigrated compares account names and listeners' options with
// what the migrations should make of them.
func checkMigrated(t *testing.T, s *Store, accounts map[int64]string, options map[int64]string) {
	t.Helper()
	ctx := context.Background()
	for id, w := range accounts {
		a, err := s.Account(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if a.Name != w {
			t.Errorf("account %d: %q, want %q", id, a.Name, w)
		}
		if a.Backend == "mpe" && a.BackendOptions != nil {
			t.Errorf("account %d keeps mpe options %s", id, a.BackendOptions)
		}
	}
	for id, w := range options {
		l, err := s.Listener(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if string(l.Options) != w {
			t.Errorf("listener %d: options %s, want %s", id, l.Options, w)
		}
		if l.Backend == "mpe" && l.BackendOptions != nil {
			t.Errorf("listener %d keeps mpe options %s", id, l.BackendOptions)
		}
	}
}

// A database of migration 009: the accounts of an NS/VT server become
// MPE users, USER.ACCOUNT (010), then the user alone (011); the mpe
// emulation loses its account and group options.
func TestMigrateMPEAccounts(t *testing.T) {
	s := openAt(t, 9,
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
	checkMigrated(t, s, map[int64]string{
		1: "TEST",
		2: "U2", // TEST again once in upper case
		3: "MANAGER",
		4: "U4",
		5: "ANN",
		6: "bob", // telnet: unchanged
	}, map[int64]string{
		1: ``,
		2: `{"login":false,"account":"OPS"}`, // 012: the account OPS
		3: ``,
		4: `{"login":false,"account":"GUEST"}`,
	})
}

// A database of migration 010 (NS/VT accounts USER.ACCOUNT with
// attributes): the accounts become the user alone, a user taken twice
// Un; the attributes go; the "user" option is the user alone. The dev
// container's servers 8, 10 and 11, each with a guest USER.PIPELINE,
// get a USER.
func TestMigrateMPEOneAccount(t *testing.T) {
	s := openAt(t, 10,
		`INSERT INTO listeners (id, uid, name, enabled, proto, transport, addr, backend, backend_options, term, max_conns, options) VALUES
			(1, 'u1', 'vt', 1, 'hpvt', 'tcp', ':1570', '', '', 'hp2392', 32, '{"echo":"client"}'),
			(4, 'u4', 'vt-guest', 1, 'hpvt', 'tcp', ':1573', 'mpe', '', 'hp2392', 32, '{"login":false,"user":"OPS.DEV","echo":"server"}'),
			(5, 'u5', 'tn', 1, 'telnet', 'tcp', ':23', '', '', 'vt100', 32, ''),
			(8, 'u8', 'vt8', 1, 'hpvt', 'tcp', ':1574', '', '', 'hp2392', 32, ''),
			(10, 'u10', 'vt10', 1, 'hpvt', 'tcp', ':1575', 'mpe', '', 'hp2392', 32, ''),
			(11, 'u11', 'vt11', 1, 'hpvt', 'tcp', ':1576', 'forms', '', 'hp2392', 32, '')`,
		`INSERT INTO accounts (id, uid, listener_id, name, password, guest, backend, backend_options, attrs) VALUES
			(1, 'a1', 1, 'MANAGER.SYS', 'h', 0, '', '', '{"account_password":"x","home_group":"BIG"}'),
			(2, 'a2', 1, 'MANAGER.PIPELINE', 'h', 0, '', '', ''),
			(3, 'a3', 1, 'TEST.PIPELINE', 'h', 0, '', '', ''),
			(4, 'a4', 1, 'U2.PIPELINE', 'h', 0, '', '', ''),
			(5, 'a5', 5, 'bob.x', 'h', 0, '', '', ''),
			(13, 'a13', 8, 'USER.PIPELINE', '', 1, '', '', ''),
			(14, 'a14', 10, 'USER.PIPELINE', '', 1, '', '', ''),
			(15, 'a15', 11, 'USER.PIPELINE', '', 1, '', '', '')`)
	checkMigrated(t, s, map[int64]string{
		1:  "MANAGER",
		2:  "U2", // MANAGER again
		3:  "TEST",
		4:  "U4", // U2, taken on the way
		5:  "bob.x",
		13: "USER", 14: "USER", 15: "USER",
	}, map[int64]string{
		1:  `{"echo":"client"}`,
		4:  `{"login":false,"echo":"server","account":"OPS"}`, // 012: the account OPS
		5:  ``,
		8:  ``,
		10: ``,
		11: ``,
	})
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM pragma_table_info('accounts') WHERE name = 'attrs'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("attrs column left: %d %v", n, err)
	}
}

// A database of migration 011: guests become accounts without a password
// (keys dropped); an account that could not log in gets a random
// password; the "user" of a login-off telnet, raw or NS/VT server
// becomes an account of that server, found or made without a password.
// The dev container's guests (guest on ssh 1; echo, menu, shell on
// telnet 3 and ssh 4; USER on NS/VT 8, 10, 11) stay open.
func TestMigrateAccountsNameAndPassword(t *testing.T) {
	ctx := context.Background()
	const h = "pbkdf2-sha256$10$c2FsdA$aGFzaA"
	s := openAt(t, 11,
		`INSERT INTO listeners (id, uid, name, enabled, proto, transport, addr, backend, backend_options, term, max_conns, options) VALUES
			(1, 'u1', 'ssh', 1, 'ssh', 'tcp', ':22', '', '', 'vt100', 32, ''),
			(3, 'u3', 'telnet', 1, 'telnet', 'tcp', ':23', '', '', 'vt100', 32, '{"banner":"hi"}'),
			(4, 'u4', 'ssh-legacy', 1, 'ssh', 'tcp', ':2222', '', '', 'vt100', 32, ''),
			(8, 'u8', 'vt8', 1, 'hpvt', 'tcp', ':1570', '', '', 'hp2392', 32, ''),
			(10, 'u10', 'vt10', 1, 'hpvt', 'tcp', ':1571', 'mpe', '', 'hp2392', 32, ''),
			(11, 'u11', 'vt11', 1, 'hpvt', 'tcp', ':1572', 'forms', '', 'hp2392', 32, ''),
			(20, 'u20', 'raw-menu', 1, 'raw', 'tcp', ':5002', 'menu', '', 'vt100', 32, '{"login":false}'),
			(21, 'u21', 'raw-ann', 1, 'raw', 'tcp', ':5003', '', '', 'vt100', 32, '{"login":false,"user":"ann","echo":true}'),
			(22, 'u22', 'tn-bad', 1, 'telnet', 'tcp', ':2323', '', '', 'vt100', 32, '{"user":"no body","login":false}'),
			(23, 'u23', 'vt-off', 1, 'hpvt', 'tcp', ':1573', '', '', 'hp2392', 32, '{"login":false,"user":"mgr"}'),
			(24, 'u24', 'vt-off2', 1, 'hpvt', 'tcp', ':1574', '', '', 'hp2392', 32, '{"login":false}')`,
		`INSERT INTO accounts (id, uid, listener_id, name, password, guest, backend, backend_options) VALUES
			(1, 'a1', 1, 'guest', '', 1, 'menu', ''),
			(2, 'a2', 3, 'echo', '', 1, 'echo', ''),
			(3, 'a3', 3, 'menu', '', 1, 'menu', ''),
			(4, 'a4', 3, 'shell', '', 1, '', ''),
			(5, 'a5', 4, 'echo', '', 1, 'echo', ''),
			(6, 'a6', 4, 'menu', '', 1, 'menu', ''),
			(7, 'a7', 4, 'shell', '', 1, '', ''),
			(8, 'a8', 8, 'USER', '', 1, '', ''),
			(9, 'a9', 10, 'USER', '', 1, '', ''),
			(10, 'a10', 11, 'USER', '', 1, '', ''),
			(11, 'a11', 1, 'test', '`+h+`', 0, '', ''),
			(12, 'a12', 1, 'keys', '', 0, '', ''),
			(13, 'a13', 1, 'nothing', '', 0, '', ''),
			(14, 'a14', 4, 'guestkey', '', 1, '', ''),
			(15, 'a15', 21, 'ann', '`+h+`', 0, 'echo', ''),
			(16, 'a16', 23, 'MGR', '', 0, '', '')`,
		`INSERT INTO account_keys (account_id, line) VALUES (12, 'ssh-ed25519 AAAA k'), (14, 'ssh-ed25519 AAAA g')`)
	for _, id := range []int64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 14} {
		a, err := s.Account(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if !a.Open() {
			t.Errorf("guest %d %s: not open (password %q, %d keys)", id, a.Name, a.Password, len(a.Keys))
		}
	}
	if a, _ := s.Account(ctx, 11); a.Password != h {
		t.Errorf("test's password changed: %q", a.Password)
	}
	if a, _ := s.Account(ctx, 12); a.Password != "" || len(a.Keys) != 1 {
		t.Errorf("key-only account changed: %+v", a)
	}
	// Could not log in: still cannot, with a real hash nobody knows.
	for _, id := range []int64{13, 16} {
		a, _ := s.Account(ctx, id)
		if a.Open() || a.Password == "" || a.Password[0] == '!' {
			t.Errorf("account %d %s opened: %q", id, a.Name, a.Password)
		}
		if err := a.Validate(); err != nil {
			t.Errorf("account %d: %v", id, err)
		}
	}
	checkMigrated(t, s, nil, map[int64]string{
		1:  ``,
		3:  `{"banner":"hi"}`,
		20: `{"login":false,"account":"guest"}`,
		21: `{"login":false,"echo":true,"account":"ann"}`,
		22: `{"login":false,"account":"guest"}`,
		23: `{"login":false,"account":"MGR"}`,
		24: `{"login":false,"account":"GUEST"}`,
	})
	// The accounts the options name: found (ann, MGR, with their
	// password) or made without a password.
	for l, want := range map[int64]string{20: "guest", 21: "ann", 22: "guest", 23: "MGR", 24: "GUEST"} {
		as, err := s.AccountsOf(ctx, l)
		if err != nil {
			t.Fatal(err)
		}
		if len(as) != 1 || as[0].Name != want || as[0].UID == "" {
			t.Errorf("server %d: accounts %+v, want %s", l, as, want)
			continue
		}
		if open := as[0].Open(); open != (want != "ann" && want != "MGR") {
			t.Errorf("server %d: %s open %v", l, want, open)
		}
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM pragma_table_info('accounts') WHERE name = 'guest'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("guest column left: %d %v", n, err)
	}
}

// A database of migration 014: each server's one address becomes its
// list of one (015), and the list round-trips.
func TestMigrateAddrs(t *testing.T) {
	ctx := context.Background()
	s := openAt(t, 14,
		`INSERT INTO listeners (id, uid, name, enabled, proto, transport, addr, backend, backend_options, term, max_conns, options) VALUES
			(1, 'u1', 'tn', 1, 'telnet', 'tcp', ':2323', '', '', 'vt100', 32, ''),
			(2, 'u2', 'lo', 1, 'raw', 'tcp', '127.0.0.1:9000', '', '', 'vt100', 32, '')`)
	for id, want := range map[int64]string{1: ":2323", 2: "127.0.0.1:9000"} {
		l, err := s.Listener(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if l.Addr != want || len(l.Addrs) != 1 || l.Addrs[0] != want {
			t.Errorf("listener %d: addr %q addrs %q, want %q", id, l.Addr, l.Addrs, want)
		}
	}
	l, _ := s.Listener(ctx, 1)
	l.Addrs = []string{":2323", "127.0.0.1:23"}
	if err := s.UpdateListener(ctx, l); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Listener(ctx, 1)
	if got.Addr != ":2323" || len(got.Addrs) != 2 || got.Addrs[1] != "127.0.0.1:23" {
		t.Errorf("after update: addr %q addrs %q", got.Addr, got.Addrs)
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM pragma_table_info('listeners') WHERE name = 'addr'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("addr column left: %d %v", n, err)
	}
}

// A global setting has no value until set; set again, it is replaced,
// and it survives reopening.
func TestSettings(t *testing.T) {
	ctx := context.Background()
	s, file := open(t)
	if v, ok, err := s.Setting(ctx, "max_conns"); err != nil || ok || v != "" {
		t.Fatalf("unset: %q %v %v", v, ok, err)
	}
	for _, v := range []string{"10", "300"} {
		if err := s.SetSetting(ctx, "max_conns", v); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	s2, _, err := Open(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if v, ok, err := s2.Setting(ctx, "max_conns"); err != nil || !ok || v != "300" {
		t.Errorf("after reopening: %q %v %v", v, ok, err)
	}
}

// A database of migration 015 gets the settings table (016), empty; its
// servers keep their max_conns as stored, 32 included.
func TestMigrateSettings(t *testing.T) {
	ctx := context.Background()
	s := openAt(t, 15,
		`INSERT INTO listeners (id, uid, name, enabled, proto, transport, addrs, backend, backend_options, term, max_conns, options) VALUES
			(1, 'u1', 'tn', 1, 'telnet', 'tcp', '[":2323"]', '', '', 'vt100', 32, ''),
			(2, 'u2', 'raw', 1, 'raw', 'tcp', '[":9000"]', '', '', 'vt100', 0, '')`)
	if _, ok, err := s.Setting(ctx, "max_conns"); err != nil || ok {
		t.Errorf("max_conns set by the migration: %v %v", ok, err)
	}
	for id, want := range map[int64]int{1: 32, 2: 0} {
		l, err := s.Listener(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if l.MaxConns != want {
			t.Errorf("listener %d: max_conns %d, want %d", id, l.MaxConns, want)
		}
	}
	if err := s.SetSetting(ctx, "max_conns", "64"); err != nil {
		t.Fatal(err)
	}
}
