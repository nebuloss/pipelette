# Extending pipelette

pipelette grows by extensions. A session is three things, each known in
one place (docs/ARCHITECTURE.md, "Terminal types and device binding"):
the **protocol** (the wire), the **terminal type** (what the client is)
and the **application** (the backend); binding puts them together. The
rule: **a new extension is one new package plus one line in
`internal/plugins/all.go`; nothing in the core changes.** If it needs a
core change, that is a design change: its own commit, every existing
extension updated, and an entry in `DECISIONS.md`. Terminal types, test
screens and character sets are usually pure data.

The recipes below say, for each kind, the files to add, the
registration, the resources, the tests and the docs. What every
extension shares (metadata, options, accounts, the rules, the test kit)
comes after them.

| Kind | Registry | Registration (from `init`) | Recipe |
|---|---|---|---|
| transport | `plugin.Transports` | `plugin.Transports.Register(info, t)` | as a protocol, without a session |
| protocol | `plugin.Protocols` | `plugin.Protocols.Register(info, New)` | [A protocol](#a-protocol) |
| telnet block mode | `telnet.BlockModes` | `telnet.RegisterBlockMode(info, telnet.BlockMode{...})` | [A protocol](#a-protocol) |
| telnet option | `telnet.Options` | `telnet.Register(info, opt)`, one file in `internal/proto/telnet/opts/` | as a protocol's part |
| terminal type | `term.Profiles` | data in `internal/term/res/profiles/`; a Go type: `term.Register(p)` | [A terminal type](#a-terminal-type) |
| form device | form's devices | `form.RegisterDevice(family, open)` | [A form device](#a-form-device-a-new-block-family) |
| application | `plugin.Backends` | `plugin.Backends.Register(info, factory)` | [An application](#an-application) |
| shell command | `shell.Commands` | `shell.Register(name, run)` | the shell's `res/` texts and tests |
| web terminal protocol | termclient's protocols | `termclient.RegisterProtocol(name, p)` | [The web terminal](#the-web-terminal-a-client-protocol-or-device) |
| web terminal device | termclient's devices | `termclient.RegisterDevice(class, family, d)` | [The web terminal](#the-web-terminal-a-client-protocol-or-device) |
| test screen | `screens.Registry` | data in `internal/screens/res/screens/` | [A test screen](#a-test-screen) |
| character set | `plugin.Charsets` | data in `internal/charset/res/sets/` | [A character set](#a-character-set) |

Packages that offer their own extension points (`telnet.BlockModes`, the
telnet option registry) create a `plugin.NewRegistry` and call
`plugin.AddLister` so `pipelette list` shows it.

**The generated matrix** (`internal/matrix`) opens a real session for
every protocol that runs terminal sessions, one terminal type of each
kind (device class, block family, extended 3270) and every application,
all read from the registries, through the web terminal's client. A new
protocol, terminal kind or application is tested against all the others
with no line of test to write; make it pass.

## A protocol

**Files:** `internal/proto/<name>/<name>.go`, `res/options.json`
(`options_test.go`), `res/account.json` if it signs people in,
`CONFORMANCE.md` (from `docs/templates/`), tests.

**Registration:**

```go
func init() {
    plugin.Protocols.Register(plugin.Info{
        Name:     "rlogin",                       // config key
        Summary:  "BSD rlogin",                   // one line
        Specs:    []plugin.Spec{{ID: "RFC 1282", Title: "BSD Rlogin"}},
        Maturity: plugin.Experimental,            // stable once CONFORMANCE.md is green
        Options:  plugin.MustFields(optionsJSON),
        Auth:     []plugin.AuthMethod{plugin.AuthPassword},
        Account:  plugin.MustAccountForm(accountJSON, nil),
        Server: &plugin.ServerMeta{Title: "rlogin", Group: plugin.ServeTerminal, Port: 5130,
            Emulation: true, ReportsTerm: true},
    }, New)
}
```

`ServerMeta` says what its connections are, and the admin UI and the
matrix go by it, never by the name: `Group` (terminal, file, proxy,
service), `Emulation` (its connections are terminal sessions running a
backend; false for FTP, the small services, the proxies), `ReportsTerm`
(the wire tells the client's TERM: telnet TTYPE, SSH pty-req; false: the
server's `term` is the session's), `Term` (the type a new server starts
with when the wire never says: NS/VT's hp2392), `Terminal` (the web
terminal has a client for it, below).

**What it does** (`New(opts, env)` returns a `plugin.Handler`):

- creates the session with `env.NewSession`, giving it a writer that
  applies the wire's framing, feeds client bytes with `s.Input`, reports
  what it negotiated (`SetTerm`, `SetSize`, `SetSpeed`, `SetEnv`,
  `Break`, `Signal`, `SetFact` for display), and configures the line
  discipline from it (`s.LD().SetModes`, `SetServerEcho`), never by
  hand-echoing;
- signs the user in: its own authentication, or `env.Logon` (the getty
  prompt, or the backend's own dialog when it is a `plugin.Greeter`);
- calls `env.RunBackend`.

**The channels it provides.** A session is always a **stream** (bytes
through the line discipline). Two more are optional:

- **native record reads** (a terminal that edits lines itself, NS/VT):
  the session's `session.Params.Driver`, a `termio.Driver`; list
  `plugin.DeviceRecord` in `Info.Native`;
- a **record channel** for a block terminal (3270, 5250): a
  `termio.Channel` (`ReadRecord`, `WriteRecord`, `Wire`), given with
  `s.SetChannel` before `env.RunBackend`. `Wire().Type` is the terminal
  type the wire agreed; `form.Open` binds the device of its family to
  the channel, and the server's runBackend replaces an application that
  is no form application by the forms one. Never test a terminal type's
  name: ask `term.Lookup` for its class and family. In telnet this is a
  **block mode** (`telnet.RegisterBlockMode`: `Match` once the
  negotiation settled, `Serve` doing the wire's part and ending in
  `c.ServeBlock`, which sets the channel, signs on and runs the backend;
  see `proto/telnet/tn3270`).

**Tests:** `plugintest.Start` and `plugintest.Dial` (specification
examples first, then the behaviour end to end, then fuzzing of every
parser); `options_test.go`. With `Emulation` true the matrix runs every
terminal kind and application on it once `Terminal` is true and the web
terminal has its client; until then the matrix skips it, saying so.

**Docs:** `docs/CONFIGURATION.md` (its options), the protocol tables in
`README.md` and `AGENTS.md`, `internal/control/res/defaults.json` if a
fresh install should offer a server of it, `docs/TESTING.md` for the
manual checks with real clients.

## A terminal type

Every terminal type is one entry in `term.Profiles`, whose class
(`stream`, `block`, `printer`) and block facts (`plugin.TerminalMeta`)
choose the device everywhere. Nothing else changes for a type of a kind
that exists already.

### A character terminal (terminfo)

1. Export the terminfo entry unchanged from ncurses:
   `infocmp -1 -x wy60 > internal/term/res/profiles/wy60.ti`, and keep the
   provenance comment the other files have.
   No ncurses entry? Write one in terminfo source from the terminal's
   manual or what its emulator accepts, with a header comment giving the
   sources and what is left out (see `t27.ti`, `v103.ti`). Attributes
   that take a screen cell are `xmc#1` with an `sgr`; check the file with
   `tic -c` on dev-build.
2. Add its entry to `internal/term/res/profiles/profiles.json`: the
   documents it follows (`specs`), `maturity`, its `family` (required:
   one of `plugin.TerminalFamilies`, the heading the admin UI lists it
   under; `other` when no maker's fits), `utf8`, its identification
   (`query` and a regular expression for the `reply`), `extra`
   capabilities for features terminfo has no name for (`XDHLT`, `XDWL`,
   `XALN`, `XEOM`...), and a `note` saying what a partial entry leaves
   out. An HP terminal with format mode and block mode adds
   `"block": {"family": "hp"}`: it stays a stream terminal, and the
   forms run on it in HP block mode (`form/hpblock`).
3. `go test ./internal/term ./internal/screens`: every screen is drawn on
   every terminal type, so a broken capability shows up at once.

A terminal whose language is not ECMA-48-like (SUPDUP's %TD codes) can be
a Go type implementing `term.Profile`, registered with `term.Register`.

### A block display model (3270, 5250)

One entry in `types` of `internal/term/res/profiles/ibm.json`: `term`
(as the terminal announces it, upper case; its lower-case form is the
registry name), `"class": "block"`, `summary`, and `block`: `family`
(`3270` or `5250`), `model`, `rows` and `cols` (the default screen),
`alt_rows` and `alt_cols` (the alternate one, if any), `color`,
`extended` (3270 `-E`: extended attributes, query, TN3270E), `dynamic`
(IBM-DYNAMIC), `dbcs`. No code: the telnet block modes, the form devices,
the web terminal and the admin UI's pickers all read it. Test:
`go test ./internal/term` (`TestBlockEntries`, `TestBlockScreens`,
`TestBlockLookup`).

### A printer

An entry of `"class": "printer"` in `ibm.json`, with `block.family` and
`block.model` and no screen. What a printer session does is the wire's
(a 3287 test page in `proto/telnet/tn3270`, a 5250 print job in
`proto/telnet/tn5250`): a printer of an existing family is the entry
alone; a new family needs its printer session there. The web terminal
has no printer device (`termclient.Check` refuses one), so the matrix
lists printer types as refused and does not open them.

## A form device (a new block family)

A block family is a data stream no existing device speaks. It is the one
terminal kind that touches the core: the family is a constant
(`plugin.BlockFamily`, accepted by `TerminalMeta.Validate`) with an
admin UI heading (`plugin.Family`, `blockHeadings` in `term/block.go`).
Record it in DECISIONS.md. Then:

1. **The device**, `internal/form/<family>/`: a `form.Terminal` (`Caps`,
   whose `Family` chooses the panel overrides; `Show`; `Read`; `Facts`;
   optionally `form.Closer` and `form.Hooker`) on the record channel
   (`b.Channel.ReadRecord`, `WriteRecord`; the listener's settings in
   `b.Wire.Settings`). It knows nothing of the wire. Register it from
   `init`: `form.RegisterDevice(string(plugin.BlockXxx), open)`, where
   `open(ctx, b form.Binding)` builds it; blank-import the package in
   `internal/plugins/all.go`. Its data stream builder and decoder are
   its own; code the web terminal's device shares with it goes in a
   helper library below both (`internal/ibm/...`).
2. **The types**: entries of the family in `term/res/profiles/` (as
   `ibm.json`'s).
3. **The wire**: a protocol that gives a record channel when it sees a
   type of the family (`term.Lookup`, class and family), as telnet's
   block modes do.
4. **The applications**: the forms application's panels work as they
   are; a family's own versions of panels go in a subdirectory named
   after `Caps.Family` of its `res/panels/` (`form.Load`).
5. **The web terminal**: a client device for it (below), or the matrix
   and the admin UI refuse the family's types.
6. **Tests:** the device on a fake `termio.Channel` (data stream in,
   records out, from the reference manual's examples), end to end through
   `plugintest.Start`, `CONFORMANCE.md`; the matrix opens it with every
   application once a type and the client device exist.
7. **Docs:** docs/ARCHITECTURE.md (the devices), the layout in
   `AGENTS.md`.

## An application

**Files:** `internal/backend/<name>/<name>.go`, `res/options.json`
(`options_test.go`), its texts and data in `res/`, tests.

**Registration:**

```go
func init() {
    plugin.Backends.Register(plugin.Info{
        Name: "echo", Summary: "echoes input unchanged, or as a hex dump",
        Reference: "built-in test tool", Maturity: plugin.Stable,
        Options: plugin.MustFields(optionsJSON),
        Landing: &plugin.Landing{Title: "Echo", Phrase: "echo",
            Group: plugin.GroupDiagnostic, Device: plugin.DeviceStream},
    }, factory)
}
```

`Landing` is required: how the admin UI names it, its `Group`, what it
`Emulates`, the terminal `Terms` it suits, `Logon` (the name of its own
logon dialog, when it is a `plugin.Greeter`), and **`Device`, the device
it uses**:

- `stream`: `s.Read`, `s.Write`, `s.Events()`; draw through the
  session's terminal type (`term.LookupStream`, its writer), change line
  discipline flags the way a program calls tcsetattr (save, change,
  restore);
- `record`: `s.ReadRecord(ctx, termio.ReadOpts{...})` and
  `s.WriteRecord`: native on a protocol with a `termio.Driver`, emulated
  on the stream elsewhere;
- `form`: `form.Open(ctx, s, form.Options{...})` gives the session's
  form terminal, whatever it is (3270, 5250, HP block mode, character
  mode); lay panels out with `form.Lay` and `Show` them.

On a block terminal only a `form` application runs: any other is
replaced by the forms application (`model.FormBackend`) and the log
says so. The backend only knows `*session.Session`; no protocol imports
it.

**Its settings: the manifest.** `res/options.json` is the application's
settings manifest, and the only thing to write for its settings to
appear in the admin UI: the server's Overview gets an **Application
settings** card (the settings not at their default, each as its
`short` name, else its `label`, and its value, a choice by its
`choice_info` title) with Edit opening the form in a dialog; the
Settings page, the New session dialog and each account's Application
settings draw the same form (`OptionsForm`). Give a field a `section`
("Terminal", "Formats") to group a long form under headings: a
section's fields are consecutive, the unnamed group first, an advanced
field has none (it is folded under Advanced). Give it a `short` (24
characters at most) when its label is long for a summary line.
`plugin.MustFields` checks both. An application without settings has
no file: the card says "No settings" and offers no Edit; its
`options_test.go` checks that it has no fields and refuses any option
(`internal/backend/mpe`).

**Tests:** the application through `plugintest.Start` with
`Backend: "<name>"` and `Conn.ExpectScreen` (`Emulate` for the size and
character set); `options_test.go`. The matrix runs it on every protocol
and terminal kind at once: it must draw a first screen or prompt (a
`GroupDiagnostic` one is sent a word first), and end cleanly when the
terminal goes. `internal/plugins` checks the landing (`TestLandings`).

**Docs:** `docs/CONFIGURATION.md` (`backend_options`), the tables in
`README.md` and `AGENTS.md`, `docs/TESTING.md` for the manual checks.

## The web terminal: a client protocol or device

The admin UI's terminal (`internal/admin/termclient`) has the server's
layers on the client side (docs/ARCHITECTURE.md, "The web terminal
mirrors this"), registered from `init` in that package:

- **A client protocol** for a server protocol it should open: a
  `ClientProtocol` (`Stream(ctx, conn, t Term) error`: relay the
  terminal over the connection, negotiating as a character terminal),
  also a `RecordProtocol` (`Records(conn, id Identity) Records`) if the
  wire carries records. Register it under the server protocol's name,
  `RegisterProtocol("name", p)`, and set `Terminal: true` in that
  protocol's `ServerMeta` (`TestCatalogSaysWhichProtocolsTheTerminalOpens`
  checks both agree). Whatever a device has to say during the
  negotiation (its TERM, a device type, environment values) comes from
  its `Identity`; never test the terminal type or family in a protocol.
  The protocol joins the scripted `TestMatrix` (`matrix_test.go`, its
  sign-in in `signIn`) and the generated matrix by itself.
- **A client device** for a kind of terminal type:
  `RegisterDevice(class, family, ClientDevice{Records: ..., Run: ...})`.
  `Run(ctx, ch Channels, t Term, p term.Profile)` uses `ch.Stream` or
  `ch.Records(Identity{...})`; set `Records` when it needs the record
  channel, so a protocol without one is refused before connecting
  (`Check`). The device is chosen by the type's class and family (then
  the class alone). Draw through `term/canvas` so only changes are sent,
  and draw the client's own notes faint (SGR 2), as the SSH host key is:
  the matrix tells them from the host's text that way. Test it end to end
  against the real server (`plugintest.Start`, as `tn3270_test.go`), and
  add its rows to `termclient/CONFORMANCE.md`.

## What every extension does

**Metadata.** Register from `init` with complete metadata
(`plugin.Info`): `Name` (the config key, lower case), `Summary`, `Specs`
(no specification? leave it empty and say what you follow in
`Reference`), `Maturity`. Registration panics on incomplete metadata.

**Options are yours.** The core passes the listener's `options`
(`transport_options`, `backend_options`) untouched. Decode them with
`plugin.DecodeOptions(raw, &opts)`: strict, unknown fields are errors,
and the values already in `opts` are the defaults. Validate everything
in the constructor: the admin UI refuses a server whose handler cannot
be built, and `pipelette check-config` catches mistakes in the database.

**Describe them for the admin UI** in a `res/options.json` next to the
code, a list of `plugin.Field` (name, label, type, help, default,
choices, `advanced`, `show_if`, `choice_info`, `section`, `short`), embedded and passed as
`Options: plugin.MustFields(optionsJSON)` in the `Info`. The UI draws
the settings form from it. Add an `options_test.go` calling
`plugintest.CheckFields(t, info, Options{})`, which fails when the file
and the struct disagree. Labels and help are texts: they live in the
file, not in Go. A choice the reader must understand to make gets
`choice_info`: a title and a sentence for each choice, in the order of
`choices`; the form then shows the choices as cards, `help` as a
secondary line under them for the protocol's details.

**Accounts.** A protocol that signs people in lists the methods its
accounts use in `Auth` (`plugin.AuthPassword`, `plugin.AuthPublicKey`).
Each server of the protocol checks `env.Users`, its own accounts, and
the admin UI offers its accounts only those methods. No `Auth`: the
protocol's servers have no accounts. An account is a name and an
optional password (and SSH keys where `AuthPublicKey` is accepted).
Without a password it logs on without one (`auth.User.Open`: ask for
none where the protocol can say so, take any password where the client
sends one anyway); with keys and no password, only a key signs it in.
A protocol with `Auth` describes its accounts in a `res/account.json`
and passes it as `Account: plugin.MustAccountForm(accountJSON, check)`:
the name's label, help and example; the password's label, help and
`none`, what an account without one does on this protocol, said
plainly; `keys` (label, help) exactly when it takes keys; the name of
its own logon dialog, if any. `check(name)` (or nil) validates a name
and returns it as it is stored (NS/VT: an MPE user, upper case). The
admin API stores names that way and refuses others; the admin UI draws
an account's list, page and new-account dialog from the form alone. A
protocol whose login can be switched off names the account its
connections then run as in an option of type `account` (`login.CheckOff`,
`login.As`): the admin refuses an account the server does not have, and
keeps that one from being removed or renamed. A protocol whose settings
can let anyone through says when in the form's `unused_if`, in
`show_if`'s form (a proxy's `{"auth": "none"}`): the Accounts page then
says that nobody is asked to sign in and the accounts go unused, and why.

**A proxy** (group `plugin.ServeProxy`) adds `Proxy:
plugin.MustProxyMeta(proxyJSON)` to its `ServerMeta`, from a
`res/proxy.json`: `client_type`, the proxy type to pick in the client as
PuTTY names it ("HTTP", "SOCKS 5"), and an optional plain `note`. Its
tunnels go through `env.Reach` only; the admin UI draws the proxy's
Overview (what it reaches, the client setting) from that.

**Nothing reaches the host.** No `os/exec`, no PTY, no host files (use
`s.Files()`), no outgoing connections. No cryptography of your own: only
the standard library and `golang.org/x/crypto`.

**CONFORMANCE.md** next to the code, from
`docs/templates/CONFORMANCE.md`: one row per MUST / SHOULD (for a
terminal: per control function), its status and the test proving it.

**The test kit** (`internal/plugintest`):

- `plugintest.Start(t, model.Listener{...})` runs a real server on
  loopback with the accounts `test`/`secret`, `guest` (no password), and
  `echo` (whose backend is echo), named as the protocol stores names when
  they have a form of their own (`plugintest.AccountName`: `TEST` on
  NS/VT);
- `plugintest.Dial` gives a scripted client (`Send`, `Expect`,
  `ExpectScreen`, `ExpectClosed`);
- `plugintest.Prepare` checks option validation;
- `plugintest.NewServer` and `SetUsers` for tests that open listeners
  themselves (the web terminal's, the matrix).

**Then** the blank import in `internal/plugins/all.go`, its options in
`docs/CONFIGURATION.md`, a row in the tables of `README.md` and
`AGENTS.md`, and `make verify` on dev-build (`scripts/remote.sh`), which
runs the matrix with the rest.

## Data-only extensions

No resource is written in Go source (see DECISIONS.md): texts, seeded
files, terminal types and screens are files embedded at build time.
Terminal types are above ([A terminal type](#a-terminal-type)).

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
