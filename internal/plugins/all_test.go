package plugins_test

import (
	"testing"

	"github.com/nebuloss/pipelette/internal/plugin"
	_ "github.com/nebuloss/pipelette/internal/plugins"
	"github.com/nebuloss/pipelette/internal/plugintest"
	"github.com/nebuloss/pipelette/internal/term"
)

func TestRegistries(t *testing.T) { plugintest.CheckRegistries(t) }

// Every backend says what it lands in, and the terminal types it suits
// are built in.
func TestLandings(t *testing.T) {
	infos := plugin.Backends.Infos()
	if len(infos) == 0 {
		t.Fatal("no backend registered")
	}
	titles := map[string]string{}
	for _, b := range infos {
		l := b.Landing
		if l == nil {
			t.Errorf("backend %s: no landing", b.Name)
			continue
		}
		if err := l.Validate(); err != nil {
			t.Errorf("backend %s: %v", b.Name, err)
		}
		if other, dup := titles[l.Title]; dup {
			t.Errorf("backends %s and %s share the title %q", other, b.Name, l.Title)
		}
		titles[l.Title] = b.Name
		for _, name := range l.Terms {
			if _, ok := term.Profiles.Info(name); !ok {
				t.Errorf("backend %s: terminal type %q is not built in", b.Name, name)
			}
		}
	}
}

// What a protocol says it carries natively is a device it can carry.
func TestNativeDevices(t *testing.T) {
	for _, p := range plugin.Protocols.Infos() {
		for _, d := range p.Native {
			if d == plugin.DeviceStream {
				t.Errorf("protocol %s: lists the stream, which every protocol carries", p.Name)
			}
		}
		if !p.Carries(plugin.DeviceStream) {
			t.Errorf("protocol %s: does not carry the stream", p.Name)
		}
	}
}
