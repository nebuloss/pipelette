package shell_test

import (
	"testing"

	"github.com/nebuloss/pipelette/internal/backend/shell"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/plugintest"
)

func TestOptionsDescribed(t *testing.T) {
	_, info, err := plugin.Backends.Lookup("shell")
	if err != nil {
		t.Fatal(err)
	}
	plugintest.CheckFields(t, info, shell.Options{})
}
