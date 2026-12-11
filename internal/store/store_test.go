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
	a, err := s.CreateAccount(ctx, model.Account{Proto: "ssh", Name: "u", Password: "h", Keys: []model.Key{{Line: "k1"}}})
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

// A database from before accounts had a server type: each account
// becomes one per type that had accounts, its keys kept on SSH only.
func TestMigrateAccountsPerType(t *testing.T) {
	ctx := context.Background()
	file := filepath.Join(t.TempDir(), "v1.db")
	db, err := sql.Open("sqlite", "file:"+file+"?_pragma=foreign_keys(ON)")
	if err != nil {
		t.Fatal(err)
	}
	v1, err := migrations.ReadFile("migrations/001_init.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{string(v1), `PRAGMA user_version = 1`,
		`INSERT INTO accounts (id, name, password, guest, backend) VALUES (7, 'ann', 'h', 0, 'menu')`,
		`INSERT INTO account_keys (account_id, line) VALUES (7, 'k1')`} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(q, err)
		}
	}
	db.Close()

	s, created, err := Open(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if created {
		t.Error("an old database reported created")
	}
	all, err := s.Accounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]model.Account{}
	for _, a := range all {
		got[a.Proto] = a
	}
	if len(all) != 3 || len(got) != 3 {
		t.Fatalf("accounts: %+v", all)
	}
	for proto, a := range got {
		keys := 0
		if proto == "ssh" {
			keys = 1
		}
		if a.Name != "ann" || a.Password != "h" || a.Backend != "menu" || len(a.Keys) != keys {
			t.Errorf("%s: %+v", proto, a)
		}
	}
	// The name is unique per type only.
	if _, err := s.CreateAccount(ctx, model.Account{Proto: "ssh", Name: "ann"}); !errors.Is(err, ErrConflict) {
		t.Errorf("second ssh ann: %v", err)
	}
	if _, err := s.CreateAccount(ctx, model.Account{Proto: "rlogin", Name: "ann"}); err != nil {
		t.Errorf("rlogin ann: %v", err)
	}
}
