package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nebuloss/pipelette/internal/store"
)

// token add prints a secret the store knows; list shows it; remove
// revokes it.
func TestTokenCommand(t *testing.T) {
	dir := t.TempDir()
	conf := filepath.Join(dir, "p.yaml")
	if err := os.WriteFile(conf, []byte("state_dir: "+dir+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	flags := []string{"-config", conf}
	if err := token(append([]string{"add", "agent"}, flags...), &bytes.Buffer{}); err == nil {
		t.Fatal("added without a database")
	}
	st, _, err := store.Open(context.Background(), dbFile(dir))
	if err != nil {
		t.Fatal(err)
	}
	st.Close()

	var out bytes.Buffer
	if err := token(append([]string{"add", "agent", "-scope", "full"}, flags...), &out); err != nil {
		t.Fatal(err)
	}
	secret := strings.TrimSpace(out.String())
	st, _, _ = store.Open(context.Background(), dbFile(dir))
	tk, err := st.TokenBySecret(context.Background(), secret)
	st.Close()
	if err != nil || tk.Name != "agent" || tk.Scope != "full" {
		t.Fatalf("secret %q: %+v %v", secret, tk, err)
	}
	if err := token(append([]string{"add", "agent"}, flags...), &bytes.Buffer{}); err == nil {
		t.Error("duplicate added")
	}
	if err := token(append([]string{"add", "bad name"}, flags...), &bytes.Buffer{}); err == nil {
		t.Error("bad name added")
	}
	out.Reset()
	token(append([]string{"list"}, flags...), &out)
	if !strings.Contains(out.String(), "agent") || !strings.Contains(out.String(), "full") {
		t.Errorf("list: %q", out.String())
	}
	if err := token(append([]string{"remove", "agent"}, flags...), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if err := token(append([]string{"remove", "agent"}, flags...), &bytes.Buffer{}); err == nil {
		t.Error("removed twice")
	}
}
