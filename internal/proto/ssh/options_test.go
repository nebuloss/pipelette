package ssh_test

import (
	"testing"

	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/plugintest"
	"github.com/nebuloss/pipelette/internal/proto/ssh"
)

func TestOptionsDescribed(t *testing.T) {
	_, info, err := plugin.Protocols.Lookup("ssh")
	if err != nil {
		t.Fatal(err)
	}
	plugintest.CheckFields(t, info, ssh.Options{})
}
