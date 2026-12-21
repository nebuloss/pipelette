# Extending pipelette

pipelette grows by extensions: transports, protocols, backends, shell
commands, telnet options, terminal types and test screens. Terminal types
and test screens are usually pure data (see "Data-only extensions" below). The rule: **a new extension is one new package plus one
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
   | terminal type | `term.Profiles` (via `term.Register`) | `term.Profile`; usually data, see below |
   | test screen | `screens.Registry` (via `screens.Register`) | `*screens.Screen`; usually data, see below |

   Packages that offer their own extension points (like the telnet option
   registry) create a `plugin.NewRegistry` and call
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

   **Accounts:** a protocol that signs people in lists the methods its
   accounts use in `Auth` (`plugin.AuthPassword`, `plugin.AuthPublicKey`).
   Each server of the protocol checks `env.Users`, its own accounts, and
   the admin UI offers its accounts only those methods. No `Auth`: the
   protocol's servers have no accounts.

   **Accounts:** an account is a name and an optional password (and SSH
   keys where `AuthPublicKey` is accepted). Without a password it logs
   on without one (`auth.User.Open`: ask for none where the protocol can
   say so, take any password where the client sends one anyway); with
   keys and no password, only a key signs it in. A protocol with `Auth`
   describes its accounts in a `res/account.json` and passes it as
   `Account: plugin.MustAccountForm(accountJSON, check)`: the name's
   label, help and example; the password's label, help and `none`, what
   an account without one does on this protocol, said plainly; `keys`
   (label, help) exactly when it takes keys; the name of its own logon
   dialog, if any. `check(name)` (or nil) validates a name and returns
   it as it is stored (NS/VT: an MPE user, upper case). The admin API
   stores names that way and refuses others; the admin UI draws an
   account's list, page and new-account dialog from the form alone.
   A protocol whose login can be switched off names the account its
   connections then run as in an option of type `account`
   (`login.CheckOff`, `login.As`): the admin refuses an account the
   server does not have, and keeps that one from being removed or
   renamed. A protocol whose settings can let anyone through says when
   in the form's `unused_if`, in `show_if`'s form (a proxy's
   `{"auth": "none"}`): the Accounts page then says that nobody is
   asked to sign in and the accounts go unused, and why.

   **A proxy** (group `plugin.ServeProxy`) adds `Proxy:
   plugin.MustProxyMeta(proxyJSON)` to its `ServerMeta`, from a
   `res/proxy.json`: `client_type`, the proxy type to pick in the client
   as PuTTY names it ("HTTP", "SOCKS 5"), and an optional plain `note`.
   Its tunnels go through `env.Reach` only; the admin UI draws the
   proxy's Overview (what it reaches, the client setting) from that.

3. **Options are yours.** The core passes the listener's `options`
   (`transport_options`, `backend_options`) untouched. Decode them with
   `plugin.DecodeOptions(raw, &opts)`: strict, unknown fields are errors,
   and the values already in `opts` are the defaults. Validate everything
   in the constructor: the admin UI refuses a server whose handler cannot
   be built, and `pipelette check-config` catches mistakes in the
   database.

   **Describe them for the admin UI** in a `res/options.json` next to the
   code, a list of `plugin.Field` (name, label, type, help, default,
   choices, `advanced`, `show_if`, `choice_info`), embedded and passed as
   `Options: plugin.MustFields(optionsJSON)` in the `Info`. The UI draws
   the server's settings form from it. Add an `options_test.go` calling
   `plugintest.CheckFields(t, info, Options{})`, which fails when the file
   and the struct disagree. Labels and help are texts: they live in the
   file, not in Go. A choice the reader must understand to make gets
   `choice_info`: a title and a sentence for each choice, in the order
   of `choices`; the form then shows the choices as cards, `help` as a
   secondary line under them for the protocol's details.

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
     loopback with the accounts `test`/`secret`, `guest` (no password),
     and `echo`
     (whose backend is echo), named as the protocol stores names when
     they have a form of their own (`plugintest.AccountName`: `TEST` on
     NS/VT);
   - `plugintest.Dial` gives a scripted client (`Send`, `Expect`,
     `ExpectClosed`);
   - `plugintest.Prepare` checks option validation;
   - examples from the specification first, then the protocol's
     behaviour end to end, then fuzzing of every parser you own
     (`func FuzzXxx(f *testing.F)`).

9. **Add the blank import** to `internal/plugins/all.go`, its options to
   `docs/CONFIGURATION.md`, and a row to the tables in `README.md` and
   `AGENTS.md`. If a fresh install should offer it, add a server to
   `internal/control/res/defaults.json` (what a new database starts with).

## The web terminal

The admin UI's terminal (`internal/admin/termclient`) has its own two
registries, filled from `init` in that package (docs/ARCHITECTURE.md,
"The web terminal mirrors this"):

- **A client protocol** for a server protocol the terminal should open:
  a type with `Stream(ctx, conn, t Term) error` (relay the terminal over
  the connection, negotiating as a character terminal), plus
  `Records(conn, id Identity) Records` if the wire carries records.
  Register it under the server protocol's name,
  `RegisterProtocol("name", p)`, and set `Terminal: true` in that
  protocol's `ServerMeta` (`TestCatalogSaysWhichProtocolsTheTerminalOpens`
  checks both agree). Add it to the matrix test (`matrix_test.go`).
  Whatever a device has to say during the negotiation comes from its
  `Identity`; never test the terminal type or family in a protocol.
- **A client device** for a kind of terminal type:
  `RegisterDevice(class, family, ClientDevice{Records: ..., Run: ...})`.
  `Run(ctx, ch Channels, t Term, p term.Profile)` uses `ch.Stream` or
  `ch.Records(Identity{...})`; set `Records` when it needs the record
  channel, so a protocol without one is refused before connecting. The
  device is chosen by the type's class and family (then the class
  alone), so a new kind is this one registration and its entries in
  `term/res/profiles/`. Test it end to end against the real server
  (`plugintest.Start`, as `tn3270_test.go`), and add its rows to
  `termclient/CONFORMANCE.md`.

## Data-only extensions

No resource is written in Go source (see DECISIONS.md): texts, seeded
files, terminal types and screens are files embedded at build time.

### A terminal type

1. Export the terminfo entry unchanged from ncurses:
   `infocmp -1 -x wy60 > internal/term/res/profiles/wy60.ti`, and keep the
   provenance comment the other files have.
   No ncurses entry? Write one in terminfo source from the terminal's
   manual or what its emulator accepts, with a header comment giving the
   sources and what is left out (see `t27.ti`, `v103.ti`). Attributes
   that take a screen cell are `xmc#1` with an `sgr`; check the file with
   `tic -c` on dev-build.
2. Add its entry to `internal/term/res/profiles/profiles.json`: the documents
   it follows (`specs`), `maturity`, its `family` (required: one of
   `plugin.TerminalFamilies`, the heading the admin UI lists it under;
   `other` when no maker's fits), `utf8`, its identification (`query`
   and a regular expression for the `reply`), `extra` capabilities for
   features terminfo has no name for (`XDHLT`, `XDWL`, `XALN`, `XEOM`...),
   and a `note` saying what a partial entry leaves out.
3. `go test ./internal/term ./internal/screens`: every screen is drawn on
   every terminal type, so a broken capability shows up at once.

A terminal whose language is not ECMA-48-like (SUPDUP's %TD codes) can be
a Go type implementing `term.Profile`, registered with `term.Register`.

### A test screen

Add `internal/screens/res/screens/<id>.json`:

```json
{
  "id": "my-screen",
  "title": "What it tests",
  "description": ["One line per row under the title."],
  "order": 130,
  "requires": ["colors-8"],
  "specs": [{ "id": "ECMA-48 8.3.117", "title": "SGR" }],
  "ops": [
    { "op": "header" },
    { "op": "move", "row": 3, "col": 2 },
    { "op": "attr", "attr": { "bold": true, "fg": 1, "bg": "#202020" } },
    { "op": "text", "text": "bold red on dark grey" },
    { "op": "reset" },
    { "op": "text_file", "src": "my-text.txt", "row": 5, "col": 0 },
    { "op": "generate", "name": "palette", "row": 10, "col": 2, "args": { "from": 0, "count": 16 } }
  ]
}
```

- Operations: `header`, `clear`, `move`, `text`, `text_file` (from
  `internal/screens/res/text/`), `attr`, `reset`, `charset` (`ascii`,
  `line-drawing`, `uk`), `line_size`, `scroll_region`,
  `reset_scroll_region`, `scroll_up`, `scroll_down`, `insert_line`,
  `delete_line`, `insert_char`, `delete_char`, `save_cursor`,
  `restore_cursor`, `show_cursor`, `hide_cursor`, `fill`, `bell`,
  `clear_eol`, `clear_eos`, `generate`.
- Negative rows and columns count from the bottom and the right.
- `requires` uses the feature names of `internal/term/screen`
  (`colors-8`, `colors-256`, `truecolor`, `line-drawing`, `line-size`,
  `scroll-region`, `insert-delete`, `utf-8`, `alignment`,
  `national-charsets`, `soft-labels` (programmable soft key labels:
  terminfo `pln` and `smln`), ...).
- Generators (`palette`, `cube256`, `ramp`, `acs`, `box`, `ruler`,
  `chargen`, and for the session's character set `charset_table`,
  `charset_sample`, `line_modes`) are the only code; a new one goes in
  `internal/screens/generate.go`.
- Text is written as Unicode: the session translates it to the server's
  character set. A character the set lacks goes out as `?`, so a screen
  meant for every set keeps to ASCII or says what a `?` means. A
  generator that depends on the set reads it from its context
  (`DrawIn(w, screen, set)`; `Draw` is UTF-8).

The menu lists the screen at the next start; the tests draw it on every
terminal type.

### A character set

A single-byte set is a table in `internal/charset/res/sets/<id>.txt`
and an entry in `internal/charset/res/sets.json`.

1. Put the mapping file in a fresh directory: the Unicode Consortium's
   (`https://www.unicode.org/Public/MAPPINGS/`, Format A: `0xBB 0xUUUU
   # NAME`), or glibc's charmap (`localedata/charmaps/`) when unicode.org
   has none. Run `scripts/gen-charsets.py SRC_DIR internal/charset/res/sets`
   (add the file to its `SETS` first; `res/README.md` has the
   download commands): it writes the table with a
   header naming its source.
2. Add the set to `sets.json`: `id` (lower case, as stored), `name` as
   PuTTY's "Remote character set" lists it, `title`, `group` (one of the
   file's `groups`), `aliases` (other names clients send, the names
   PuTTY for Windows shows), `table`, and the `spec` it follows.
3. `go test ./internal/charset/`: every byte round-trips, aliases
   resolve, and names are unique. The catalog, the admin UI's picker,
   telnet CHARSET and the screens pick the set up from there.

Bytes 0x00-0x7F are never translated; a set whose 0x80-0x9F are C1
controls (ISO 8859, HP ROMAN8, DEC MCS) is recognised from its table and
passes them unchanged. Multi-byte sets other than UTF-8 are not handled.
