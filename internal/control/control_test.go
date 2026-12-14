package control_test

import (
	"context"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/nebuloss/pipelette/internal/control"
	_ "github.com/nebuloss/pipelette/internal/plugins"
	"github.com/nebuloss/pipelette/internal/server"
	"github.com/nebuloss/pipelette/internal/store"
)

// The defaults a new database gets must all be valid servers and
// accounts: a fresh install has to start cleanly.
func TestSeedIsValid(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, _, err := store.Open(ctx, filepath.Join(dir, "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	srv := server.New(slog.New(slog.DiscardHandler), server.Options{StateDir: dir})
	defer srv.Shutdown()
	ctl := control.New(st, srv, slog.New(slog.DiscardHandler))
	if err := ctl.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	listeners, _ := st.Listeners(ctx)
	if len(listeners) == 0 {
		t.Fatal("no default servers")
	}
	n := 0
	for _, l := range listeners {
		if err := srv.Check(l); err != nil {
			t.Errorf("default server %s: %v", l.Name, err)
		}
		as, _ := st.AccountsOf(ctx, l.ID)
		if err := srv.SetAccounts(l.Name, l.Proto, as); err != nil {
			t.Errorf("default server %s accounts: %v", l.Name, err)
		}
		n += len(as)
	}
	if n == 0 {
		t.Error("no default account")
	}
}
