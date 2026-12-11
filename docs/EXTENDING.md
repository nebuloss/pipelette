# Extending pipelette

pipelette grows by extensions: transports, protocols, backends, shell
commands, and later telnet options, SSH handlers, terminal profiles and
test screens. The rule: **a new extension is one new package plus one
line in `internal/plugins/all.go`; nothing in the core changes.** If it
needs a core change, that is a design change: its own commit, every
existing extension updated, and an entry in `DECISIONS.md`.

## The steps

1. **Pick the registry** (`internal/plugin`):

   | Kind | Registry | Value registered |
   |---|---|---|
   | transport | `plugin.Transports` | `plugin.Transport` (opens a `net.Listener`) |
   | protocol | `plugin.Protocols` | `plugin.Protocol` (builds a `plugin.Handler` from options) |
   | backend | `plugin.Backends` | `plugin.BackendFactory` (builds a `plugin.Backend`) |
   | shell command | `shell.Commands` (via `shell.Register`) | `shell.Command` |
   | telnet option | `telnet.Options` (via `telnet.Register`, one file in `internal/proto/telnet/opts/`) | `telnet.Option` (code, offer/accept policy, per-connection `telnet.Handler`) |

   Packages that offer their own extension points (a future telnet option
   registry, for instance) create a `plugin.NewRegistry` and call
   `plugin.AddLister` so `pipelette list` shows it.

2. **Register from `init`** with complete metadata:

   ```go
   func init() {
       plugin.Protocols.Register(plugin.Info{
           Name:     "rlogin",                       // config key
           Summary:  "BSD rlogin",                   // one line
           Specs:    []plugin.Spec{{ID: "RFC 1282", Title: "BSD Rlogin"}},
           Maturity: plugin.Experimental,            // stable once CONFORMANCE.md is green
       }, New)
   }
   ```

   No specification exists? Leave `Specs` empty and say what you follow
   in `Reference`. Registration panics on incomplete metadata.

3. **Options are yours.** The core passes the listener's `options`
   (`transport_options`, `backend_options`) untouched. Decode them with
   `config.Decode(raw, &opts)`: strict, unknown fields are errors, and the
   values already in `opts` are the defaults. Validate everything in the
   constructor, so `pipelette check-config` catches mistakes.

4. **A protocol** creates the session with `env.NewSession`, giving it a
   writer that applies the protocol's framing, feeds client bytes with
   `s.Input`, reports what it negotiated (`SetTerm`, `SetSize`,
   `SetSpeed`, `SetEnv`, `Break`, `Signal`, and `SetFact` for display),
   authenticates (its own way, or `login.Prompt`), then calls
   `env.RunBackend`. It configures the line discipline from what was
   negotiated (`s.LD().SetModes`, `SetServerEcho`), never by hand-echoing.

5. **A backend** only knows `*session.Session`: read, write, react to
   `s.Events()`. It changes line discipline flags the way a program calls
   tcsetattr (save, change flags, restore), keeping the client's special
   characters.

6. **Nothing reaches the host.** No `os/exec`, no PTY, no host files
   (use `s.Files()`), no outgoing connections. No cryptography of your
   own: only the standard library and `golang.org/x/crypto`.

7. **Write `CONFORMANCE.md`** next to the code from
   `docs/templates/CONFORMANCE.md`: one row per MUST / SHOULD (for a
   terminal: per control function), its status and the test proving it.

8. **Test with the kit** (`internal/plugintest`):
   - `plugintest.Start(t, config.Listener{...})` runs a real server on
     loopback with the accounts `test`/`secret`, `guest`, and `echo`
     (whose backend is echo);
   - `plugintest.Dial` gives a scripted client (`Send`, `Expect`,
     `ExpectClosed`);
   - `plugintest.Prepare` checks option validation;
   - examples from the specification first, then the protocol's
     behaviour end to end, then fuzzing of every parser you own
     (`func FuzzXxx(f *testing.F)`).

9. **Add the blank import** to `internal/plugins/all.go`, an example to
   `pipelette.example.json`, and a row to the tables in `README.md` and
   `AGENTS.md`.
