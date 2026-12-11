package telnet_test

import (
	"testing"

	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/plugintest"
	"github.com/nebuloss/pipelette/internal/proto/telnet"
)

func TestOptionsDescribed(t *testing.T) {
	_, info, err := plugin.Protocols.Lookup("telnet")
	if err != nil {
		t.Fatal(err)
	}
	plugintest.CheckFields(t, info, telnet.Config{})
}
