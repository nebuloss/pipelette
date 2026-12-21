package control

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/server"
)

// A server may change its protocol. The layers made the protocol, the
// terminal and the application independent (docs/ARCHITECTURE.md), so
// what a server is apart from its protocol mostly still means something
// under another one; what does not is adapted here, in one place, the
// same for a PUT with another proto and for ChangeProtocol (and its dry
// run):
//
//   - protocol options: the new protocol's defaults (the old ones are
//     another protocol's). A PUT that sends options other than the stored
//     ones sends them for the new protocol: they are taken.
//   - terminal: none where the protocol runs no emulation; the new
//     protocol's starting type where the old one ran none; a fixed type
//     where clients never say theirs (the one chosen, if one was, else the
//     protocol's starting type); the client's type, the old type as its
//     fallback, where clients say theirs and did not before; IBM displays
//     (telnet's ibm option, gone with the options): the client's type.
//   - application: cleared where the protocol runs no emulation; the
//     default (the account's choice) where the old one ran none; kept
//     otherwise (a block terminal's forms rule applies when it runs).
//   - transport, its settings, bindings, connection limit, character set,
//     name, on or off: kept. Every protocol runs on every transport: none
//     says otherwise, so nothing is reset there.
//   - accounts: kept. Each is checked against the new protocol's account
//     form; a name the protocol writes otherwise (an MPE user, upper case)
//     is stored so when nothing else is wrong and no other account has it;
//     one that still does not fit (a key where keys do not sign in, a name
//     the protocol refuses, a protocol without accounts) is kept, flagged
//     (AccountView.Problem), and not loaded: it cannot sign in until it is
//     fixed or removed.
//
// What a PUT changes itself (another term, another backend) is taken: the
// rules adapt only what is carried over from the old server.

// Change is one thing a protocol change does to a server.
type Change struct {
	// Part is what changes: protocol, options, terminal, application,
	// transport, kept (the parts kept as they are), accounts.
	Part string `json:"part"`
	// Action: "changed", "reset" (to the new protocol's default), "cleared"
	// (gone: the new protocol has none) or "kept".
	Action string `json:"action"`
	// Text says it in plain words.
	Text string `json:"text"`
}

// AccountFit is an account a protocol change touches: renamed to the form
// its new protocol writes, or kept but unable to sign in (Problem).
type AccountFit struct {
	ID   int64  `json:"id"`
	UID  string `json:"uid"`
	Name string `json:"name"`
	// Rename is the name it is stored under after the change.
	Rename string `json:"rename,omitempty"`
	// Problem says why it cannot sign in under the new protocol; it is
	// kept, flagged, until fixed or removed.
	Problem string `json:"problem,omitempty"`
}

// ProtocolChange is what changing a server's protocol does: the server
// after (in a dry run, as it would be, with its state now), what was
// adapted, and the accounts it touches.
type ProtocolChange struct {
	Server   ListenerView `json:"server"`
	DryRun   bool         `json:"dry_run"`
	Changes  []Change     `json:"changes"`
	Accounts []AccountFit `json:"accounts"`
}

// ChangeProtocol gives a server another protocol, the rest adapted (see
// above). With dryRun nothing is written: the answer is what would be.
func (c *Control) ChangeProtocol(ctx context.Context, id int64, proto string, dryRun bool) (ProtocolChange, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	l, err := c.st.Listener(ctx, id)
	if err != nil {
		return ProtocolChange{}, err
	}
	proto = strings.TrimSpace(proto)
	if proto == "" {
		return ProtocolChange{}, invalid(fmt.Errorf("proto is required"))
	}
	if proto == l.Proto {
		return ProtocolChange{}, invalid(fmt.Errorf("%s is already a %s server", l.Name, proto))
	}
	l.Proto = proto
	v, pc, err := c.update(ctx, l, nil, dryRun)
	if err != nil {
		return ProtocolChange{}, err
	}
	pc.Server = v
	return *pc, nil
}

// meta is a protocol's server metadata; zero for one not built in.
func meta(i plugin.Info) plugin.ServerMeta {
	if i.Server == nil {
		return plugin.ServerMeta{}
	}
	return *i.Server
}

// title is how people name a protocol.
func title(i plugin.Info, name string) string {
	if m := meta(i); m.Title != "" {
		return m.Title
	}
	return name
}

// ibmOption is the protocol option that makes a server serve IBM
// displays only (telnet's), with the values that do.
const ibmOption = "ibm"

// ibmFamily is "3270" or "5250" when a server's options make its
// Terminal IBM displays of that family, else "".
func ibmFamily(i plugin.Info, opts json.RawMessage) string {
	has := false
	for _, f := range i.Options {
		has = has || f.Name == ibmOption
	}
	if !has || len(opts) == 0 {
		return ""
	}
	var m map[string]any
	if json.Unmarshal(opts, &m) != nil {
		return ""
	}
	if s, _ := m[ibmOption].(string); s == "3270" || s == "5250" {
		return s
	}
	return ""
}

// adapt applies the rules to l, a server old changing its protocol to
// l.Proto, and says what it did.
func adapt(old, l model.Listener) (model.Listener, []Change) {
	oi, _ := plugin.Protocols.Info(old.Proto)
	ni, _ := plugin.Protocols.Info(l.Proto)
	om, nm := meta(oi), meta(ni)
	ot, nt := title(oi, old.Proto), title(ni, l.Proto)
	var out []Change
	add := func(part, action, format string, args ...any) {
		out = append(out, Change{Part: part, Action: action, Text: fmt.Sprintf(format, args...)})
	}
	add("protocol", "changed", "%s instead of %s", nt, ot)

	// Options: another protocol's mean nothing to it.
	ibm := ibmFamily(oi, old.Options)
	if bytes.Equal(canonJSON(l.Options), canonJSON(old.Options)) {
		l.Options = nil
		if len(old.Options) > 0 {
			add("options", "reset", "%s settings dropped: %s starts at its defaults", ot, nt)
		} else {
			add("options", "reset", "%s starts at its defaults", nt)
		}
	}

	// Terminal.
	start := nm.Term
	if start == "" {
		start = model.DefaultTerm
	}
	norm := func(t string) string {
		if t == "" {
			return model.DefaultTerm
		}
		return t
	}
	if norm(l.Term) == norm(old.Term) && l.TermForce == old.TermForce {
		switch {
		case !nm.Emulation:
			l.Term, l.TermForce = model.DefaultTerm, false
			if om.Emulation {
				add("terminal", "cleared", "none: %s connections are not terminal sessions", nt)
			}
		case !om.Emulation:
			l.Term, l.TermForce = start, false
			if nm.ReportsTerm {
				add("terminal", "reset", "the client's terminal type, %s when it does not say", start)
			} else {
				add("terminal", "reset", "%s for every session: %s clients never say theirs", start, nt)
			}
		case !nm.ReportsTerm:
			// The one type there is: the one chosen, if one was.
			fixed := ibm == "" && (old.TermForce || !om.ReportsTerm)
			l.TermForce = false
			if fixed {
				add("terminal", "kept", "%s for every session: %s clients never say theirs", norm(l.Term), nt)
			} else {
				l.Term = start
				what := "the client's terminal type"
				if ibm != "" {
					what = "IBM " + ibm + " displays"
				}
				add("terminal", "reset", "%s for every session instead of %s: %s clients never say theirs", start, what, nt)
			}
		case ibm != "":
			l.TermForce = false
			add("terminal", "reset", "the client's terminal type instead of IBM %s displays (%s's alone), %s when it does not say", ibm, ot, norm(l.Term))
		case !om.ReportsTerm:
			l.TermForce = false
			add("terminal", "changed", "the client's terminal type, %s when it does not say: %s clients say theirs", norm(l.Term), nt)
		default:
			add("terminal", "kept", "as it was")
		}
	}

	// Application.
	if !nm.Emulation {
		if l.Backend != "" && om.Emulation {
			add("application", "cleared", "none: %s connections run no application", nt)
		}
		l.Backend, l.BackendOptions = "", nil
	} else if !om.Emulation && l.Backend == old.Backend {
		l.Backend, l.BackendOptions = "", nil
		if len(ni.Auth) > 0 {
			add("application", "reset", "the account's choice (%s unless it says otherwise)", model.DefaultBackend)
		} else {
			add("application", "reset", "the default (%s)", model.DefaultBackend)
		}
	} else if l.Backend == old.Backend {
		if l.Backend == "" {
			add("application", "kept", "the account's choice")
		} else {
			add("application", "kept", "%s, with its settings", l.Backend)
		}
	}

	add("transport", "kept", "%s, with its settings: every protocol runs on it", strings.ToUpper(norm2(l.Transport, model.DefaultTransport)))
	add("kept", "kept", "name, bindings, connection limit, character set, on or off")
	return l, out
}

func norm2(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// accountPlan is what a protocol change does to a server's accounts.
type accountPlan struct {
	fits    []AccountFit
	renames []model.Account // with their new name
	olds    []model.Account // as they were, to put back
}

// planAccounts checks a server's accounts against the protocol proto.
func (c *Control) planAccounts(ctx context.Context, id int64, proto string) (accountPlan, []Change, error) {
	var p accountPlan
	as, err := c.st.AccountsOf(ctx, id)
	if err != nil || len(as) == 0 {
		return p, nil, err
	}
	info, _ := plugin.Protocols.Info(proto)
	t := title(info, proto)
	if len(info.Auth) == 0 {
		for _, a := range as {
			p.fits = append(p.fits, AccountFit{ID: a.ID, UID: a.UID, Name: a.Name, Problem: fmt.Sprintf("%s servers have no accounts: kept, unused", t)})
		}
		return p, []Change{{Part: "accounts", Action: "kept", Text: fmt.Sprintf("%d kept, unused: %s servers have no accounts", len(as), t)}}, nil
	}
	taken := map[string]bool{}
	for _, a := range as {
		taken[a.Name] = true
	}
	bad := 0
	for _, a := range as {
		n := a
		c.srv.NormalizeAccount(proto, &n)
		err := c.srv.CheckAccount(proto, n)
		if err == nil && n.Name != a.Name && taken[n.Name] {
			err = fmt.Errorf("%s writes its name %q, and another account has that name", t, n.Name)
		}
		switch {
		case err != nil:
			bad++
			p.fits = append(p.fits, AccountFit{ID: a.ID, UID: a.UID, Name: a.Name, Problem: err.Error()})
		case n.Name != a.Name:
			taken[n.Name] = true
			p.fits = append(p.fits, AccountFit{ID: a.ID, UID: a.UID, Name: a.Name, Rename: n.Name})
			p.renames = append(p.renames, n)
			p.olds = append(p.olds, a)
		}
	}
	text := fmt.Sprintf("all %d kept", len(as))
	if len(p.renames) > 0 {
		text += fmt.Sprintf(", %d renamed as %s writes them", len(p.renames), t)
	}
	if bad > 0 {
		text += fmt.Sprintf("; %d cannot sign in until fixed or removed", bad)
	}
	return p, []Change{{Part: "accounts", Action: "kept", Text: text}}, nil
}

// renameAccounts stores accounts under their names in as.
func (c *Control) renameAccounts(ctx context.Context, as []model.Account) error {
	for _, a := range as {
		if err := c.st.UpdateAccount(ctx, a); err != nil {
			return err
		}
	}
	return nil
}

// accountProblem says why an account cannot sign in on a server of
// protocol proto; "" when it can.
func (c *Control) accountProblem(proto string, a model.Account) string {
	if err := c.srv.CheckAccount(proto, a); err != nil {
		return err.Error()
	}
	return ""
}

// viewOf is a listener as it would be, with the state of the one stored
// under its name now.
func (c *Control) viewOf(l model.Listener) ListenerView {
	running := map[string]server.Status{}
	for _, st := range c.srv.Running() {
		running[st.Name] = st
	}
	return c.view(l, running)
}
