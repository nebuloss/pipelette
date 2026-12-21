package hpblock

import (
	"context"

	"github.com/nebuloss/pipelette/internal/form"
)

// form.Open binds this device to a stream terminal whose entry names the
// block family hp.
func init() {
	form.RegisterDevice(form.DeviceHP, func(ctx context.Context, b form.Binding) (form.Terminal, error) {
		t := New(ctx, b.S, Options{Profile: b.Profile.Info().Name})
		if id := t.ID(); id != "" {
			b.S.SetFact("forms.terminal_id", id)
		}
		return t, nil
	})
}
