package raw_test

import (
	"testing"

	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/plugintest"
	"github.com/nebuloss/pipelette/internal/proto/raw"
)

func TestOptionsDescribed(t *testing.T) {
	_, info, err := plugin.Protocols.Lookup("raw")
	if err != nil {
		t.Fatal(err)
	}
	plugintest.CheckFields(t, info, raw.Options{})
}
