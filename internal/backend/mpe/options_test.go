package mpe_test

import (
	"encoding/json"
	"testing"

	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/plugintest"
)

// The mpe application has no settings (its users are the server's
// accounts): no manifest, so the UI says "No settings", and any option
// is refused.
func TestNoOptions(t *testing.T) {
	_, info, err := plugin.Backends.Lookup("mpe")
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Options) != 0 {
		t.Errorf("mpe describes options: %+v", info.Options)
	}
	if err := plugintest.Prepare(t, model.Listener{Name: "t", Proto: "hpvt", Addr: "127.0.0.1:0", Backend: "mpe", BackendOptions: json.RawMessage(`{"account":"X"}`)}); err == nil {
		t.Error("an option accepted")
	}
}
