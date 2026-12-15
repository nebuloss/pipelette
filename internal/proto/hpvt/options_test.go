package hpvt_test

import (
	"testing"

	"github.com/nebuloss/pipelette/internal/mpe"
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

// res/account.json describes the attributes internal/mpe decodes.
func TestAccountDescribed(t *testing.T) {
	_, info, err := plugin.Protocols.Lookup("hpvt")
	if err != nil {
		t.Fatal(err)
	}
	if info.Account == nil {
		t.Fatal("no account attributes")
	}
	plugintest.CheckFields(t, plugin.Info{Name: "hpvt account", Options: info.Account.Fields}, mpe.Attrs{})
}
