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
		Options: json.RawMessage(`{"offer":[],"login":false,"account":"test"}`),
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

// The forms on an HP 2392A over telnet: the terminal ID, the sign-on
// panel as the logon (plugin.Greeter), block reads with the DC1/DC2/DC1
// handshake (2392A table 6-3), the fields separated by GS and ended by
// RS, f3 (ESC r RS) to go back and sign off.
func TestHPBlockOverTelnet(t *testing.T) {
	addr := plugintest.Start(t, model.Listener{
		Proto: "telnet", Backend: "forms", Term: "hp2392",
		Options: json.RawMessage(`{"offer":[]}`),
	})["telnet"]
	c := plugintest.Dial(t, addr)
	c.Expect("\x1b*s^\x11")
	c.Send("2392A\r\n")
	block := func(data string) {
		t.Helper()
		c.Expect("\x1bb") // the end of a Show: the keyboard unlocked
		c.Expect("\x11")  // the read is open
		c.Send("\x12")
		c.Expect("\x1bh\x1bc\x11")
		c.Send(data)
	}
	c.Expect("HP 2392A SIGN-ON")
	c.Expect("\x1b&f2a3k10d2LDisconnect\x1br") // f3's label: the panel's key line
	block("wrong\x1dpassword\x1e")
	c.Expect("Sign-on refused")
	block("test\x1d" + plugintest.Password + "\x1e")
	c.Expect("HP 2392A FORMS MENU")
	block("4\x1e")
	c.Expect("Terminal ID     2392A")
	c.Expect("DC1/DC2/DC1 handshake on the stream")
	block("\x1br\x1e")
	c.Expect("FORMS MENU")
	block("\x1br\x1e")
	c.ExpectClosed()
}

// A terminal that is no HP block-mode terminal (it types keys when the
// block read opens): the forms go on in character mode, and say so.
func TestHPBlockFallback(t *testing.T) {
	addr := plugintest.Start(t, model.Listener{
		Proto: "telnet", Backend: "forms", Term: "hp2392",
		Options: json.RawMessage(`{"offer":[],"login":false,"account":"test"}`),
	})["telnet"]
	c := plugintest.Dial(t, addr)
	c.Expect("\x1b*s^\x11")
	c.Send("2392A\r\n")
	c.Expect("FORMS MENU")
	c.Expect("\x11")
	c.Send("4\r\n")
	// Block and format mode off, the screen cleared; the menu again in
	// character mode, which takes the keys typed.
	c.Expect("\x1bX\x1b&k0B")
	c.Expect("HP2392 FORMS MENU")
	c.Expect("block mode refused: character mode")
	c.Send("\x1br\r") // f3 on an hp2392 in character mode
	c.Expect("FORMS MENU")
	c.Send("x\r")
	c.ExpectClosed()
}
