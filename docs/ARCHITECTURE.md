# Architecture: protocols, terminal devices, applications

pipelette emulates a host. What a client sees is the product of three
independent things, and the code keeps them in three layers:

```
 applications   shell (POSIX)   mpe (HP MPE)   echo   menu   progress   forms
 (backends)          │              │            │      │        │         │
                     └──── stream device ────────┴──────┴────────┘   form terminal
 devices             session + termio.Driver             form.Terminal
                     (ldisc by default)                  (3270, 5250, HP block,
                                                           character-mode forms)
 wire                telnet  ssh  raw  hpvt  ...         tn3270  tn5250  hpvt
 (protocols)                                             (records: termio.Channel)
```

- **Wire** (`internal/proto/*`, `internal/transport/*`): how bytes and
  records travel, negotiations, authentication when the protocol has its
  own. A protocol knows nothing of what runs behind it.
- **Devices**: what the host's programs see of the terminal, independent
  of the wire. Two kinds, as on the real hosts:
  - the **stream device**: a byte stream plus a terminal driver
    (`internal/session`, `internal/ldisc`, `internal/termio`);
  - the **form terminal**: a block-mode terminal that shows a whole
    screen of fields and sends them back with one key
    (`internal/form`).
- **Applications** (`internal/backend/*`): the shell, the MPE command
  interpreter, the echo, menu and progress backends, the forms test application.
  They use only the device interfaces, never a protocol, so every
  application runs on every protocol that can carry its device.

A dependency only points down: applications import devices, devices
import nothing above them, protocols implement device interfaces. A
protocol never imports a backend; it calls `plugin.Env.RunBackend`.

## Terminal types and device binding

Three things decide what a session is, and each is known in one place:

| What | Known by | Registry |
|---|---|---|
| the **wire**: bytes, records, negotiation | the protocol | `plugin.Protocols` |
| the **terminal type**: what the client is | its entry, and nothing else | `term.Profiles` |
| the **application**: what runs | the backend, by the device it needs (`Landing.Device`) | `plugin.Backends` |

**Every terminal type is one entry in `term.Profiles`**, whatever its
kind: vt220 and xterm (terminfo), hp2392, IBM-3279-2-E, IBM-3477-FC, the
IBM-3812-1 printer. An entry says its **device class** and, for a block
terminal, its block facts (`Profile.Device()`, a `term.Device`:
`plugin.TerminalMeta`, in the catalog as `terminal`):

- `stream`: a character terminal (terminfo capabilities, drawing, key
  decoding). An HP terminal with format mode and block mode is a stream
  terminal whose entry also names its block family (`"block":
  {"family": "hp"}` in `profiles.json`).
- `block`: a terminal that exchanges whole screens of fields (IBM 3270,
  IBM 5250): family, the TERM it announces, model, default and alternate
  screens, colour, extended attributes (3270 `-E`), dynamic size
  (IBM-DYNAMIC), DBCS (`term.Block`, `plugin.BlockMeta`). It has no
  terminfo: its entries are in `term/res/profiles/ibm.json`, and its
  profile draws nothing (no capability, no feature, no key).
- `printer`: an IBM 3287 or 5250 printer: family and model.

Code never recognises a terminal type by its name: no regular expression
or prefix on TERM outside `term`. The server's block modes, the web
terminal and the admin UI's pickers all ask `term.Lookup` and read the
class and family. `Lookup` finds a block or printer type by its exact
name only (the "-suffix" fallback lands on stream entries alone); code
that draws asks `term.LookupStream` or `term.StreamNames`, which never
give a block type. `term.IBMNamed` says whether an unknown TERM follows
IBM's naming (a 5250 printer type the server does not know is refused
with "device not valid", RFC 2877). A new model is one data entry in
`term/res/profiles/`.

**Binding** puts the three together in one function per device, not in
the protocol and not in the application:

- the protocol provides channels: a stream always (the session); a
  record channel when the wire carries a block terminal's records
  (`termio.Channel`, given to the session with `SetChannel`: telnet EOR
  records, TN3270E headers stripped); NS/VT's native reads are the
  stream device's `termio.Driver`;
- the terminal type gives the class and family (for a record channel,
  the type the wire agreed, `Channel.Wire().Type`: TN3270E's device
  type);
- `form.Open(ctx, session, form.Options)` returns the session's form
  terminal: the 3270 or 5250 device (`form/ibm3270`, `form/ibm5250`) for
  a block terminal on a record channel, `form/hpblock` for a stream
  terminal of block family `hp` (going on in `form/charmode` when the
  terminal refuses block reads), else `form/charmode`. Each device
  registers itself for its family (`form.RegisterDevice`), so form
  imports none of them. Open keeps the terminal for the session until
  `form.Close`: a sign-on and the application after it share it. No
  other code chooses a form terminal.
- The backend is chosen as for any session (`Env.RunBackend`: the
  listener's, else the account's). On a session with a record channel,
  an application whose device is not `form` (a shell on a 3270) is
  replaced by the forms application (`model.FormBackend`), and the log
  says so; the server's runBackend does it.

So the 3270 and 5250 support is split in two: the **wire** part stays in
telnet (`proto/telnet/tn3270`, `.../tn5250`: BINARY, EOR, TERMINAL-TYPE,
TN3270E headers and device-type negotiation, RFC 4777 automatic sign-on
and the Startup Response Record, the printer sessions, the record
channel), the **device** part is a `form.Terminal` (`form/ibm3270`,
`form/ibm5250`: data stream, fields, query replies, code page, keys,
IND$FILE) that knows nothing of telnet. `telnet.ServeBlock` joins them:
the session gets the channel, the user signs on (login off: the
listener's account; RFC 4777's user; else the forms application's
sign-on panel, `form.SignOn`), and `Env.RunBackend` runs the backend on
the same form terminal. Any form application then runs on every form
terminal.

**The web terminal mirrors this.** `admin/termclient` has the same three
layers on the client side (`client.go`):

- client protocols, registered by name (`RegisterProtocol`: telnet, ssh,
  raw, hpvt): each gives a stream (`ClientProtocol.Stream`) and, where
  the wire has one, a record channel (`RecordProtocol.Records`, telnet
  only: BINARY and EOR records, TN3270E framing, `telnetrec.go`). NS/VT
  is a stream: its client edits the host's reads for a character
  terminal. The protocol does the negotiation; what a device has to
  tell it (terminal type, a device type for TN3270E, environment values
  for NEW-ENVIRON) is an `Identity`, so the protocol knows no family;
- client devices, registered by class and block family
  (`RegisterDevice`) and chosen from `term.Lookup`, never by protocol
  name: `stream` passes the session through to xterm.js (with
  character-set translation), any stream type included (hp2392 too:
  there is no HP block device); `block` of family 3270 or 5250 runs that
  display on the record channel and draws it through `term/canvas`;
- `Run` binds them: the protocol of the server, the device of the TERM.
  A device that needs records on a protocol without them, or a type
  with no device (a printer), is refused (`termclient.Check`, which the
  API calls before connecting);
- the admin UI offers the terminal types from the same registry, grouped
  by family, and filters them by what the server's emulation can run on.

A new terminal kind on the web terminal is one client device registered
for its class and family; a new protocol, one client protocol
(docs/EXTENDING.md, "The web terminal").

## The stream device

`session.Session` is the stream device: Read and Write through the line
discipline (`ldisc`, POSIX termios emulated on the server), size, TERM,
environment, events. That is all a POSIX program needs.

The session also carries the server's character set: backends write and
read UTF-8, the session encodes after the line discipline and decodes
before it, so the wire carries the set's bytes whatever the protocol.

Some terminals edit lines themselves (HP terminals over NS/VT: the host
asks for "a line of at most 80 bytes, echo on", and the client sends the
finished line). `internal/termio` describes those requests independently
of the wire:

```go
package termio

// ReadOpts is one read request, as MPE's FREAD and FCONTROL make it.
type ReadOpts struct {
	Max        int           // bytes; 0: the driver's default
	Echo       bool          // the terminal (or the server) echoes
	Edited     bool          // a line edited by the terminal; false: bytes as typed
	Terminator byte          // 0: CR ends an edited line
	Timeout    time.Duration // 0: none
	Binary     bool          // no special character at all (FCONTROL 27)
	Block      bool          // a block-mode read: DC1/DC2/DC1 (2392A table 6-3), ends at
	                         // Terminator (RS, kept in the data); ErrBlockRefused if the
	                         // terminal does not take it
}

// Driver is what a protocol that reads records natively provides.
type Driver interface {
	ReadRecord(ctx context.Context, o ReadOpts) (Record, error)
	WriteRecord(data []byte, cc CarriageControl) error
}

type Record struct {
	Data   []byte
	Reason Reason // ended by: CR, terminator, count, timeout, break
}
```

`session.ReadRecord` and `session.WriteRecord` use the protocol's
driver when it registered one (`session.Params.Driver`), else
`termio.Stream`, which implements the same requests on the line
discipline (server echo, server-side editing, a timer). An application
written for record I/O (the MPE interpreter) therefore runs unchanged on
telnet and SSH, and gets the terminal's own line editing on NS/VT.

`termio.CarriageControl` is MPE's carriage control (space before, space
after, none: prompts), turned into CR/LF for streams and sent as is in
NS/VT write requests.

## The form terminal

```go
package form

type Terminal interface {
	Caps() Caps                       // Family, Name, size, colours, highlights, key Labels
	Show(s *Screen) error             // a laid out panel, the cursor field, the message
	Read(ctx context.Context) (Reply, error)
	Facts() []Fact                    // {Var, Label, Value}: what the "Terminal" panel shows
}

type Reply struct {
	Key    Key               // Enter, PF1..PF24, PA1..PA3, Clear, SysReq, Help, RollUp...
	Cursor Pos
	Fields map[string]string // by field name; only those the terminal sent
	Raw    string            // the key as the terminal named it, for the "Keys" panel
	Data   []byte            // the bytes received, for the "Keys" panel
	Extra  map[string]string // terminal-specific details (AID in hex, flags)
}
```

Panels are files (`form.Panel`, the ISPF-like format of the former
`telnet/blockpanel`): attribute characters declare text and input fields
with abstract attributes (protected, high, hidden, numeric, colour,
highlight); each terminal maps them to what it has. A panel set may
override a panel for one family (`panels/5250/menu.txt` before
`panels/menu.txt`), a family's `attrs.txt` adds to the shared attributes,
a family's message wins over the shared one (`5250.signon-refused`), and
key labels are variables named after the keys (`&PF3`, `&ENTER`), so one
panel serves every terminal.

Implementations:

| Terminal | Package | Carried by |
|---|---|---|
| IBM 3270 | `form/ibm3270` | a record channel: TN3270, TN3270E (`proto/telnet/tn3270`) |
| IBM 5250 | `form/ibm5250` | a record channel: TN5250 (`proto/telnet/tn5250`) |
| HP 2392/700-92 block mode (format mode, VPLUS-style) | `form/hpblock` | any stream device through `termio` block reads: natively on NS/VT, DC1/DC2 handshake on a byte stream |
| Character-mode forms | `form/charmode` | any stream device with a terminal profile: fields edited on the server |

The forms application (`backend/forms`: sign-on, menu, fields, colours,
keys, terminal, screen panels) is written once against `form.Terminal`.
Panels may name key labels (`key PF3 Exit`), which HP terminals show on
their soft keys. A terminal whose kind changes mid-session (an HP
terminal refusing block mode) returns `form.ErrChanged` from Read, and
the application lays out and shows the panel again. Which form terminal
a session gets is decided in one place, `form.Open` (above). The forms
application registers its sign-on (`form.RegisterSignOn`), which a block
terminal's protocol runs before the backend (`form.SignOn`), so it
never imports a backend. Device features hook in without the
application knowing the device: a terminal that is a `form.Hooker`
gives `form.Hooks{Command, Vars}` (the 3270 device adds `IND$FILE` to
the command line); printer sessions and automatic sign-on stay in their
protocol, before the application (5250 automatic sign-on hands it the
user). Character-mode keys the terminal lacks have
fallbacks from BSD tn3270's map3270 (ESC digit, Ctrl-F nn, Ctrl-P n,
Ctrl-L for Clear), as data in `form/charmode/res/keys.json`.

## Shared helper libraries

Code that two emulations need is a library of its own, below both, never
copied and never imported sideways from one emulation into another:

| Library | What | Used by |
|---|---|---|
| `form` | panel files, layout, variables, abstract attributes and keys; the binding (`Open`, `RegisterDevice`) | every form terminal, the forms application, protocols with a record channel |
| `form/fieldedit` | a screen of fields edited on the server: cursor moves between fields, insert/delete, typed-character rules (numeric, length) | `form/charmode`, which `form/hpblock` falls back to when the terminal refuses block reads |
| `catalog` | message catalogs in `res/text/`: keys, `{name}` arguments, a test that every key used exists and every key defined is used | every package with user-visible text |
| `cli` | a command interpreter's skeleton: command table with abbreviations, argument splitting, help from the catalog, history | `backend/shell`, `backend/mpe` |
| `termio` | record reads and carriage control over a stream; the block terminal's record channel (`Channel`, `Wire`) | MPE interpreter, `form/hpblock`, any protocol with native reads; `form/ibm3270`, `form/ibm5250` and the telnet block modes |
| `term`, `term/screen` | terminfo profiles, drawing, key decoding | menu, shell editor, `form/charmode` |
| `hp` | HP terminal escape sequences and replies: display enhancements, `ESC & a` addressing and sensing, user keys and labels, terminal ID and status, `ESC & k` modes and `ESC & s` straps, the block-transfer handshake (2392A table 6-3), format-mode fields with the 2394A edit checks, block data splitting | `form/hpblock`, the menu's HP tests |
| `proto/hpvt/vtwire` | NS/VT messages both ways | hpvt (host), admin/termclient (the web terminal's client) |
| `charset` | character set tables, encode and decode, byte descriptions | session, screens, menu, shell, echo, admin terminal, telnet CHARSET |
| `ibm/ebcdic`, `ibm/scs` | EBCDIC code pages, SCS printer stream | `form/ibm3270`, `form/ibm5250` (displays), tn3270 and tn5250 (printers, RFC 4777 password substitutes) |
| `vfs`, `kermit`, `pattern` | files, Kermit, test patterns | shell, MPE, FTP, SFTP, chargen |

A helper has no knowledge of who uses it: no protocol, backend or
listener types in its API.

## Landings

Every backend registers a `plugin.Landing`: its title and phrase for the
admin UI, its group (`shell`, `full-screen`, `forms`, `diagnostic`, in
that display order), what it emulates, its device (`stream`, `record`,
`form`), its own logon if it implements `Greeter`, and the terminal
types it suits. The Backends registry refuses a backend without one, so
a new emulation appears in the admin UI with no UI change. A protocol
lists in `Info.Native` the devices it carries natively beyond the
stream; any other device the server emulates on the stream
(`termio.Stream`, `form/charmode`).

The admin UI calls the backend chosen for a session its **application**
(the API keeps `backend`). It states only what a protocol does
natively, by what the user observes: "Lines edited by the terminal (HP
NS/VT)" for a record device the protocol lists in `Native`, "Native
block mode" for a form device; everything else is pipelette's and goes
unsaid. Every terminal type has a family (`plugin.TerminalFamilies`, a
fixed ordered set, given in `profiles.json`). Applications (by group)
and terminal types (by family) are chosen in one modal picker,
`CatalogPicker`.

A server is four choices in the UI, in this order: **protocol**,
**bindings** (a port on an interface each), **terminal**,
**application** (`features/servers/setup.tsx`): the New server dialog's
four steps, and the first card of its Overview, each with a Change
opening the same section in a dialog (`setup-dialog.tsx`). A server has
no Settings page: its Overview edits everything, a dialog per part (the
four choices, the application's settings, the connection: transport
settings and its own limit), and `/servers/<uid>#<part>` opens one. The Terminal is one picker
(`domain/server-terminal.ts`): the client's type (with the fallback type
for clients that do not say, where the protocol reports one,
`ServerMeta.ReportsTerm`), a fixed type (`term_force`), or on telnet the
IBM 3270 or 5250 displays (its option `ibm`, with the code page). The
Application picker is filtered by what the Terminal can run, by the
landing's device: IBM displays (a block terminal) are offered only the
`form` applications; a stream terminal every one. An account's
application is changed in its Application settings dialog
(`EmulationModal`: application, its settings, the account's terminal
type, the server's or a specific one, and character set); the
new-account and new-session dialogs use the same sections
(`EmulationSections`).

Every protocol registers a `plugin.ServerMeta` (`Info.Server`): its
title for people ("Telnet", "HP NS/VT"), its group (`terminal`, `file`,
`proxy`, `service`, in that display order, `plugin.ServerGroups`), the
usual test port a new server is offered, whether its sessions run an
emulation, whether the protocol reports the client's terminal type
(telnet TERMINAL-TYPE, SSH pty-req), and the terminal type a new server
starts with when it never does (NS/VT: hp2392). The Protocols registry
refuses a protocol without it, so a new protocol appears in the New
server dialog (a `CatalogPicker` by group) and under its title
everywhere with no UI change.

## Logon

A protocol without authentication of its own asks for a logon. The
dialog belongs to the host being emulated, not to the protocol: if the
listener's backend implements `plugin.Greeter`

```go
type Greeter interface {
	Logon(ctx context.Context, s *session.Session, users *auth.Users) (auth.User, error)
}
```

it runs the dialog (the forms sign-on panel); otherwise `login.Prompt`
(getty and login(1)) does. NS/VT runs MPE's logon itself
(`internal/mpe`, shared with the mpe backend), whatever the emulation:
the identity reaches the backend as `mpe.*` session facts.

An account is a name and an optional password (SSH keys where the
protocol takes them); without a password it logs on without one
(`auth.User.Open`), with keys and no password only by key. Each protocol
with accounts describes them (`Info.Account`, from `res/account.json`:
the name's label, help, example and check, the password's wording and
what having none means, keys, its logon); the admin UI draws the account
screens from it alone. NS/VT's accounts are plain accounts whose name is
an MPE user (stored upper case) of the host's one account, PIPELINE,
group PUB. With login off, telnet, raw and NS/VT run every connection as
the account their `account` option names (`login.As`). The one path is
`plugin.Env.Logon`, which every protocol without authentication calls.
The identity reaches the backend's Run as session facts, since Run gets
a fresh backend instance.

On NS/VT, the host keeps at most one read open and never aborts one: a
new request replaces it, and a late completion's keys become type-ahead,
used once. Character mode (a count-1 read, for POSIX backends) is sent
only while a stream reader waits; a record read sends exactly the
requested read. On streams, `termio.Stream` keeps raw input after the
first record read, so keys typed between reads are not edited twice;
the interrupt key typed during output then acts at the next read.

## Source and resource tree

- One package, one job; the layer is visible in the path:
  `proto/` and `transport/` (wire), `session`, `ldisc`, `termio`, `form`
  (devices), `backend/` (applications), `term/` (terminal knowledge:
  terminfo profiles, drawing, sequence parsing), `ibm/` (EBCDIC, SCS:
  codecs that are not telnet's), then the server's own packages
  (`server`, `control`, `store`, `admin`, `plugin`, ...).
- **Every file a package embeds is under its `res/` directory**, and
  every `//go:embed` directive points into it.
  Inside `res/`, by kind: `options.json` (the extension's options, read
  by the admin UI), `text/` (messages), `panels/`, `profiles/`,
  `screens/`, `seed/`, `migrations/`... Test fixtures are in
  `testdata/`. The one exception is `admin/webdist/`, which is build
  output, not a source.
