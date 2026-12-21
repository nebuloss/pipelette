package termclient_test

import (
	"testing"

	"github.com/nebuloss/pipelette/internal/admin/termclient"
	"github.com/nebuloss/pipelette/internal/plugin"
	_ "github.com/nebuloss/pipelette/internal/plugins"
)

// The catalog's "terminal" (ServerMeta.Terminal), which the admin UI
// reads, says exactly which protocols this package has a client for.
func TestCatalogSaysWhichProtocolsTheTerminalOpens(t *testing.T) {
	for _, info := range plugin.Protocols.Infos() {
		got := info.Server != nil && info.Server.Terminal
		if want := termclient.Supports(info.Name); got != want {
			t.Errorf("%s: server.terminal %v, termclient.Supports %v", info.Name, got, want)
		}
	}
	for _, p := range termclient.Protocols() {
		if _, ok := plugin.Protocols.Info(p); !ok {
			t.Errorf("termclient.Protocols names %s, which is no protocol", p)
		}
	}
}
