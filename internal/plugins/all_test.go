package plugins_test

import (
	"testing"

	_ "github.com/nebuloss/pipelette/internal/plugins"
	"github.com/nebuloss/pipelette/internal/plugintest"
)

func TestRegistries(t *testing.T) { plugintest.CheckRegistries(t) }
