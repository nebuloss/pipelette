package hpvt_test

import (
	"testing"

	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/plugintest"
	"github.com/nebuloss/pipelette/internal/proto/hpvt"
)

func TestOptionsDescribed(t *testing.T) {
	_, info, err := plugin.Protocols.Lookup("hpvt")
	if err != nil {
		t.Fatal(err)
	}
	plugintest.CheckFields(t, info, hpvt.Options{})
}

// res/account.json names the accounts: MPE users of PIPELINE.
func TestAccountName(t *testing.T) {
	_, info, err := plugin.Protocols.Lookup("hpvt")
	if err != nil {
		t.Fatal(err)
	}
	if info.AccountName == nil || info.AccountName.Example != "MANAGER" {
		t.Fatalf("account name %+v", info.AccountName)
	}
	if n, err := info.CheckAccountName("manager"); err != nil || n != "MANAGER" {
		t.Errorf("manager: %q %v", n, err)
	}
	for _, bad := range []string{"MANAGER.SYS", "1A", "TOOLONGNAME"} {
		if _, err := info.CheckAccountName(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
