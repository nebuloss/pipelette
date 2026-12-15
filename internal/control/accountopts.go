package control

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/plugin"
)

// accountOptions are a listener's protocol options of type account (the
// account a login-off telnet, raw or NS/VT server runs as), by option
// name, those set only.
func accountOptions(l model.Listener) map[string]string {
	info, ok := plugin.Protocols.Info(l.Proto)
	if !ok || len(l.Options) == 0 {
		return nil
	}
	var opts map[string]any
	if json.Unmarshal(l.Options, &opts) != nil {
		return nil
	}
	out := map[string]string{}
	for _, f := range info.Options {
		if f.Type != plugin.FieldAccount {
			continue
		}
		if v, ok := opts[f.Name].(string); ok && v != "" {
			out[f.Name] = v
		}
	}
	return out
}

// checkAccountOptions refuses an option of type account that names no
// account of the listener: a new server has none yet, so its login is
// switched off once it has the account.
func (c *Control) checkAccountOptions(ctx context.Context, l model.Listener) error {
	opts := accountOptions(l)
	if len(opts) == 0 {
		return nil
	}
	have := map[string]bool{}
	if l.ID != 0 {
		as, err := c.st.AccountsOf(ctx, l.ID)
		if err != nil {
			return err
		}
		for _, a := range as {
			have[a.Name] = true
		}
	}
	for opt, name := range opts {
		if !have[name] {
			return invalid(fmt.Errorf("%s: %q is not one of this server's accounts: add it first, then choose it", opt, name))
		}
	}
	return nil
}

// accountInUse refuses to remove or rename the account an option of the
// listener names (with login off, every connection runs as it): another
// account is chosen in the server's settings first.
func accountInUse(l model.Listener, name, verb string) error {
	for opt, v := range accountOptions(l) {
		if v == name {
			return fmt.Errorf("%s runs every connection as %s (its %q setting, login off): choose another account there before this one is %s", l.Name, name, opt, verb)
		}
	}
	return nil
}
