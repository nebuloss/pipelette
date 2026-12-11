package tcp_test

import (
	"testing"

	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/plugintest"
	"github.com/nebuloss/pipelette/internal/transport/tcp"
)

func TestOptionsDescribed(t *testing.T) {
	_, info, err := plugin.Transports.Lookup("tcp")
	if err != nil {
		t.Fatal(err)
	}
	plugintest.CheckFields(t, info, tcp.Options{})
}
