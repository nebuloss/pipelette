package charmode

import (
	"context"

	"github.com/nebuloss/pipelette/internal/form"
)

// Character mode is the form terminal of every stream session form.Open
// binds no other device to.
func init() {
	form.RegisterDevice(form.DeviceChar, func(_ context.Context, b form.Binding) (form.Terminal, error) {
		return New(b.S, b.Profile, Options{Match: b.Match, EscTimeout: b.Options.EscTimeout}), nil
	})
}
