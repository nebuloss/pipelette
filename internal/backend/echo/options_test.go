package echo_test

import (
	"testing"

	"github.com/nebuloss/pipelette/internal/backend/echo"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/plugintest"
)

func TestOptionsDescribed(t *testing.T) {
	_, info, err := plugin.Backends.Lookup("echo")
	if err != nil {
		t.Fatal(err)
	}
	plugintest.CheckFields(t, info, echo.Options{})
}
