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
