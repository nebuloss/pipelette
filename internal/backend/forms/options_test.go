package forms_test

import (
	"testing"

	"github.com/nebuloss/pipelette/internal/backend/forms"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/plugintest"
)

// res/options.json, the settings manifest, and Options agree.
func TestOptionsDescribed(t *testing.T) {
	_, info, err := plugin.Backends.Lookup("forms")
	if err != nil {
		t.Fatal(err)
	}
	plugintest.CheckFields(t, info, forms.Options{})
}
