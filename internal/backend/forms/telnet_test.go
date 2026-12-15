package forms_test

import (
	"encoding/json"
	"testing"

	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/plugin"
	_ "github.com/nebuloss/pipelette/internal/plugins"
	"github.com/nebuloss/pipelette/internal/plugintest"

	"github.com/nebuloss/pipelette/internal/backend/forms"
)

func TestOptionsDescribed(t *testing.T) {
	_, info, err := plugin.Backends.Lookup("forms")
	if err != nil {
		t.Fatal(err)
	}
	plugintest.CheckFields(t, info, forms.Options{})
}

func TestBadOptions(t *testing.T) {
	for _, o := range []string{`{"fallback_term":"nosuch"}`, `{"esc_timeout_ms":-1}`} {
		if err := plugintest.Prepare(t, model.Listener{Proto: "telnet", Backend: "forms", BackendOptions: json.RawMessage(o)}); err == nil {
			t.Errorf("%s accepted", o)
		}
	}
}

// The forms backend behind telnet, in character mode on a vt100: the
// menu, the fields panel with a field typed and sent, back with ESC 3
// (PF3), sign off.
func TestOverTelnet(t *testing.T) {
	addr := plugintest.Start(t, model.Listener{
		Proto: "telnet", Backend: "forms", Term: "vt100",
		Options: json.RawMessage(`{"offer":[],"login":false,"user":"test"}`),
	})["telnet"]
	c := plugintest.Dial(t, addr)
	c.Expect("PIPELETTE VT100 FORMS MENU")
	c.Expect("Return select    F3 sign off    Ctrl-L redraw")
	c.Send("1\r\n")
	c.Expect("FIELDS")
	c.Send("hello\r\n")
	c.Expect(`F1 = "hello"`)
	c.Expect("Return")
	c.Send("\x1b3")
	c.Expect("FORMS MENU")
	c.Send("4\r")
	c.Expect("vt100 (exact match)")
	c.Send("\x1bOR") // F3 on a vt100
	c.Expect("FORMS MENU")
	c.Send("x\r")
	c.ExpectClosed()
}
