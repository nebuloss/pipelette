# Decisions

Every deviation from PLAN.md and MODULES.md, and every choice they leave
open, with the reason. Newest first.

## A server may change its protocol; only what it has is shown (2026-12-21)

Replaces "A server keeps its type" (2026-12-14), which refused another
`proto` because a server's accounts and options were its protocol's.
That held while a protocol owned the whole server. Since the layers
(docs/ARCHITECTURE.md; "One terminal-type layer", "A server is four
choices") made the protocol, the terminal and the application
independent, most of a server means the same under another protocol:
its bindings, limit, transport, character set, application and
accounts. What does not is adapted, in one place, control/protocol.go
(`adapt`, `planAccounts`), for `POST /api/listeners/{id}/protocol` and a
`PUT` with another `proto` alike:

- **Options** start at the new protocol's defaults: another protocol's
  mean nothing to it. A PUT whose options differ from the stored ones
  sent them for the new protocol, so they are taken.
- **Terminal and application** follow the metadata (`ServerMeta`):
  without an emulation, none (term back to vt100, backend cleared);
  after a protocol without one, the new one's starting type and the
  default application, as a new server gets; where clients never say
  their type, a fixed one (the one chosen if one was, else the starting
  type); where they say after a protocol where they did not, the old
  type as the fallback; telnet's IBM displays (its option `ibm`, gone
  with the options) become the client's type. A backend is otherwise
  kept: the forms rule of server.runBackend covers a block terminal.
- **Transport** is kept: no protocol declares a transport it cannot run
  on, so "TLS only where the protocol supports it" has nothing to check;
  a per-protocol list can come with the first protocol that needs one.
- **Accounts are kept, never deleted.** Each is checked against the new
  protocol's account form (`CheckAccount`). A name the protocol writes
  otherwise (NS/VT's upper-case MPE users) is renamed when that is all
  that is wrong and the name is free. One that still does not fit (keys
  where they do not sign in, a name MPE refuses, a protocol without
  accounts) is kept and flagged, not deleted: the admin decides, and a
  change back restores it. The flag is computed, not stored
  (`AccountView.problem`: CheckAccount against the server's protocol
  now), so no migration and nothing to keep in step; `setAccounts`
  loads only the accounts that fit, so the others cannot sign in and do
  not stop the rest from loading (SetAccounts refuses a whole table with
  one bad account). An edit of a flagged account is refused only for a
  problem it did not have, so it can be fixed in steps (a password set
  while its keys are still there, then the keys removed).
- **A dry run** (`?dry_run=1`) runs the same code and the same checks,
  then answers without writing: the server as it would be, `changes`
  (part, action changed/reset/cleared/kept, text) and the `accounts`
  renamed or unfit. The UI shows it before Save: the dialog decides
  nothing.
- A protocol change whose server then opens on no binding is undone, the
  account renames with it, as any refused change.

**Only what a server's protocol has is shown**, decided by the catalog's
metadata, never a protocol's name: without `server.emulation` (FTP, the
proxies, the small services) no Terminal or Application tile, no
Application settings card, no Sessions page, and New server drops those
two steps; without `server.terminal`, no New session; without accounts
(`auth` and `account`), no Accounts page, unless accounts are kept from
a former protocol, then listed unused, to remove; without protocol
options, no Settings on the Protocol tile; on FTP and the proxies an
account has no application. The Protocol tile's **Change protocol** is
always there.

## Bindings, and no Settings page on a server (2026-12-21)

- **"Binding", not "port".** The second of a server's four choices is
  its bindings: the (interface, port) pairs it listens on
  (`model.Listener.Addrs`). "Port" named half of each, and once a server
  could have several, "Ports" read as several numbers on one interface.
  The UI says binding everywhere (the Setup tile, the New server step,
  the dialog, "Add a binding", "Remove this binding", the Status card,
  the save and check messages) and shows one as port on interface: "2323
  on all interfaces", "23 on 127.0.0.1 (loopback)" (`Address.label`,
  which `Server.where` joins). The API keeps `addr`/`addrs`: renaming a
  field breaks every client for a word; its descriptions say bindings.
- **No Settings page on a server.** The Overview's dialogs edited every
  part but two (the transport's settings and the server's own limit) and
  removing it; the page was a second way to the same fields, with its
  own draft, and the Overview had to send its buttons there while that
  draft held unsaved changes. The page, its draft (`useServerDraft`) and
  `ServerEditor` are gone. What it alone had went to a **Server** card on
  the Overview, after Application settings: the transport and its
  changed settings, the server's limit, a **Connection** dialog
  (transport settings, the limit under Advanced) and **Remove server**,
  confirmed. Its name and switch stay in the header, where they are read.
- **Old links land.** `settings` is no longer a server page, so
  `canonical` sends `/servers/<uid>/settings` to the Overview, keeping the
  hash; the Overview opens the dialog a hash names (`#bindings`,
  `#protocol`, `#terminal`, `#application`, `#app-settings`,
  `#connection`; the old `#port` is the bindings) and drops the hash when
  it is closed. Links elsewhere (an account's "login is off" note) name
  the dialog (`serverDialogHref`).

## One connection limit for all servers (2026-12-21)

"Max connections" was each server's own, 32 by default: twenty servers
could take 640 connections, while what they share, the container's
memory, file descriptors and CPU, is one. Now:

- **A global limit**, "Connections at most, all servers together",
  default 256 (1 to 100000), edited in Settings, Limits, applied at once:
  `server.Server` keeps one counter that every listener's `take` books
  before its own slots, and gives back when the connection ends (or when
  its own slots refuse it). Admin terminals (`Connect`) and both ends of
  a proxy's tunnel count: each holds a connection's resources. Lowered
  under what is open, nothing is closed; new ones wait for room.
- **Stored in a key/value table, `settings`** (migration 016): the first
  global setting that is a value rather than a switch. A key not stored
  has its default, so a database from before needs no row; a stored value
  out of range is logged and the default used. API: `GET`/`PUT
  /api/limits` (`{max_conns, conns}`), its own resource rather than a
  generic settings endpoint: each setting has its own validation, and
  the answer carries what it counts now.
- **The per-server value stays, optional**: `max_conns` 0 means no limit
  of its own (no slots channel at all); Normalize no longer turns 0 into
  32, and new servers start with 0. Stored values are left as they are:
  a server saved with 32 keeps 32, since the admin may have meant it. It
  stays because it tests something the global one cannot: how a client
  handles a refusal, without starving the other servers; and it keeps one
  client's reconnect loop from taking every place. In the UI it moved
  under Advanced (Connection), "No limit of its own" or a number.
- A refusal says which limit: the log record's `limit` (`all` or
  `server`), the connection log's error, `server.ErrAllFull` or
  `ErrFull` (the admin terminal's 409 message). Both count in the
  server's Refused. The Overview's Status shows the server's open count
  against its limit and the global one, with every server's open total.

## A server on several addresses (2026-12-21)

A server listens on any number of (interface, port) pairs at once:
`model.Listener.Addrs`, "host:port" each.

- **API:** `addrs` is the list; `addr` stays, always its first, so the
  clients and scripts that post `addr` alone (scripts/interop.sh, the
  recipes) get one address as before. Both sent and disagreeing are
  refused rather than one silently winning: a client that read a server
  and changed `addr` only would otherwise lose its change.
- **Storage:** migration 015 replaces the `addr` column by `addrs`, a
  JSON array (`json_array(addr)` for every stored server). A list in one
  column, not a table: it is read and written with its server, never
  queried by address.
- **Validation:** two addresses of one server may not overlap, by the
  port check's rule (same port, the same host or either on every
  interface; moved to `model.HostsOverlap`). Overlap with other servers
  stays advice from the port check, as before: Save does not refuse it.
- **Running:** one net listener per address, all feeding the one
  handler, max_conns slots and counters. Replacing a server reopens all
  its addresses: the handler is built from the whole configuration, and
  its connections close on any change already, so reopening only what
  changed would keep nothing. Open fails, and the old server comes back,
  only when no address opens.
- **Partly open:** a server with some addresses open and others not
  (permission denied below 1024, in use) runs on those that opened, in
  the new state **`partial`**, not `failed`: it accepts connections, so
  it counts as running in the overview (with its own `partial` count),
  and the Overview's Status says which addresses are not open and why
  (`listening`, per address: `bound` or `error`). An accept loop dying
  on one address makes that address's error the same way. A server on
  none is `failed`.
- The proxies reach a server by any of its ports; the port check takes
  one address and treats every address of the edited server as its own;
  sessions say the address they came in on (`local`).
- **UI:** the Port section (New server, Settings, the Overview's dialog)
  is a list of rows, port and interface, each with its own live check;
  rows of one server that overlap are flagged in the form. The servers
  list, still sorted by the first port, shows every port.

## Editing from the Overview, the settings manifest (2026-12-21)

- Each of the Overview's four choices opens its section in a dialog
  (`SetupDialog`), the same component Settings and New server draw, on a
  copy of the stored server, saved from the dialog; the protocol's
  button opens its settings, the protocol itself being kept. A refused
  save stays in the dialog with why; a save that leaves the server not
  listening everywhere says so before the dialog is closed. While the
  Settings page holds unsaved changes, the buttons lead there as before:
  two drafts of one server would each undo the other's save.
- An **Application settings** card on the Overview lists the server's
  application and its settings not at their default, with Edit opening
  them alone in a dialog. Accounts already had theirs (Application
  settings on the account's page), which now benefits from the same
  summary.
- The manifest is each extension's `res/options.json` (`[]plugin.Field`):
  no second description. It gained `section` (a heading grouping
  consecutive fields in the form; none on an advanced field, which is
  under Advanced) and `short` (the name in a summary line, at most 24
  characters), both checked by `MustFields`; a summary says a choice by
  its `choice_info` title. Progress, the one application with many
  settings, groups them in Terminal and Formats; menu, forms and
  progress give their long labels a short name. Every application with
  settings has its manifest and an `options_test.go` (forms' check moved
  there); mpe, without settings, has a test that it describes none and
  refuses any.

## Step 4: recipes per extension, a generated test matrix (2026-12-21)

- docs/EXTENDING.md is one recipe per kind (protocol and the channels it
  gives, terminal type: terminfo, block model, printer; form device;
  application; web terminal client protocol and device), each with its
  files, registration, resources, tests and docs; the shared rules come
  after.
- **The matrix is `internal/matrix`**, a package with only a test: it
  imports every extension and the web terminal's client, which no
  extension package may. Its dimensions come from the registries:
  protocols whose `ServerMeta.Emulation` is set (the others are skipped
  by that metadata), one terminal type per kind of `term.Profiles`
  (class, block family, extended 3270: `model.DefaultTerm` for the plain
  character terminal, else the first by name), every backend.
- **The client is `admin/termclient`**, the one client of every terminal
  protocol pipelette has; a protocol it has no client for
  (`ServerMeta.Terminal` false) is skipped with that reason. Sessions are
  opened as the admin terminal opens them (`server.Connect`, an
  `auth.SignedInAddr` with the account): signed in already, so the check
  is generic. The sign-ins are each protocol's own tests and the
  scripted `TestMatrix` of termclient.
- What is valid is the binding's: `termclient.Check` (a block display on
  a protocol without records, a printer: refused, listed), and the
  server's runBackend (an application that is no form application on a
  block terminal: the forms run, the log says so; checked from the
  session's `backend` fact and the log).
- Each session must draw a word (three letters) on the host's rows: a
  block display's own screen, not the operator line the client draws
  below; not the client's own notes, which are faint (vtscreen now keeps
  SGR 2 per cell). A diagnostic application (`GroupDiagnostic`) is sent a
  word first, as it draws nothing on its own. Then the record channel is
  there exactly for a block terminal, the terminal's end ends the
  session ("Session closed"), and nothing is logged at ERROR.
- No server metadata says which protocols give a block terminal a
  record channel (telnet's block modes do; `Info.Native` lists NS/VT's
  record and form devices, not telnet's 3270): the matrix takes the web
  terminal's binding (`RecordProtocol`) for it.
- The matrix found no failing combination. `make verify` around it
  showed two races, fixed: the echo backend's hex mode printed its intro
  before taking the input from the wire, so a client typing as soon as
  it read it had its first bytes decoded through the character set
  (`TestRawEchoHexShowsWireBytes`, 15 failures in 600 runs under load,
  none after); the SSH test's gated connection let a read already
  waiting through, so the server's close reached the client
  (`TestRequestsAfterExit`, a test-only race).

## Step 3: the web terminal as layers over the terminal-type registry (2026-12-21)

- `admin/termclient` has the server's three layers (`client.go`):
  client protocols registered by name (`RegisterProtocol`: telnet, ssh,
  raw, hpvt), client devices registered by class and block family
  (`RegisterDevice`: stream; block 3270 and 5250), and `Run`, which binds
  the protocol of the server to the device of `term.Lookup`'s class and
  family. `Protocols()` and `Supports` come from the registry, so the
  catalog test (`ServerMeta.Terminal`) checks the registrations.
- A protocol always gives a stream; a `RecordProtocol` also opens a
  record channel (`Records`: Run, Recv, Text, Send, DeviceName). Only
  telnet has one. NS/VT's reads are records, but the client edits them
  for a character terminal, and the only device that would take them is
  HP block mode, which the web terminal does not do: NS/VT is a stream.
- Telnet's record negotiation (BINARY, EOR, TTYPE, TN3270E with its
  header and sequence numbers, NEW-ENVIRON) moved out of the 3270 and
  5250 displays into the record channel (`telnetrec.go`). What a
  display has to say goes in an `Identity`: the terminal type, a device
  type (the 3270 asks TN3270E with it; the 5250 names none, so TN3270E
  is refused as before), an environment (the 5250's USER, KBDTYPE,
  CODEPAGE, CHARSET; the 3270 gives none, so NEW-ENVIRON is refused as
  before). The channel knows no family.
- The lookup is (class, family), then (class, ""): hp2392, a stream
  type of block family hp, gets the character terminal, as before.
- Two behaviours changed on purpose, both on paths the UI never offered:
  a block display on a protocol without records (SSH, raw, NS/VT) used
  to open a character session announcing the IBM TERM, and a printer
  type used to be a character terminal; both are now refused, by the
  API before connecting (`termclient.Check`, 400) and by `Run`.
- The admin UI already took the displays from the registry, grouped by
  family and filtered by the telnet server's `ibm` option and the block
  modes on; only the wording changed ("IBM 3270", "IBM 5250" next to
  "Character terminal").
- 3270 address encoding and the order and command codes are still
  defined twice (here and in the server's 3270): sharing them as a
  helper library below both waits for the server's move to
  `form/ibm3270`, done in parallel.

## Step 2: device binding (2026-12-21)

- **The record channel is `termio.Channel`** (ReadRecord, WriteRecord,
  Wire), on the session (`session.SetChannel`, `Channel`): termio is
  below session and form, so neither imports the other's types for it,
  and the channel needs no form type. `Wire()` is what the device is
  told of the wire: the agreed terminal type (TN3270E's device type),
  the wire's own Terminal-panel lines (MODE, FUNCS, LU), and the
  listener's settings for the device (`code_page`, `ind_file`) by name.
  Settings by name keep the channel generic; the two names are
  documented on `termio.Wire`. No per-record metadata: the TN3270E
  header is the wire's (stripped, added, responses and SYSREQ logged
  there, as before), and the 3270 display only writes 3270 data.
- **The 5250 GDS header (RFC 1205) is the device's**: its opcode is what
  the host asks of the display (Put/Get), its flags carry two keys
  (Attention, System Request), and nothing in it is negotiated. The
  5250 channel therefore carries the EOR records as they are; the
  telnet side imports `form/ibm5250` for the header when it writes the
  Startup Response Record's and the printer's records.
- **One binding function, `form.Open(ctx, s, form.Options)`**, devices
  registered by family (`form.RegisterDevice`: 3270, 5250, hp, char),
  since form cannot import form/hpblock or form/charmode (they import
  form). The HP-to-character-mode fallback moved with it, from
  backend/forms to form. Open keeps the session's terminal until
  `form.Close`: a sign-on (the Greeter's, a block terminal's) and the
  backend after it share one terminal, which replaces backend/forms'
  `greeted` map.
- **Block terminals go through `Env.RunBackend`**; the replacement of a
  backend that is no form application (Landing.Device not `form`) by the
  forms one, logged, is in the server's runBackend, the one place that
  chooses a backend, keyed on the session having a record channel.
  Every 3270 and 5250 session therefore logs it when nothing chose
  `forms` (the default backend is the shell), and the session gains the
  `backend` fact (`forms`).
- **Sign-on before the backend**: `telnet.ServeBlock` (login off: the
  account, `login.As`; the admin terminal's user; the user RFC 4777 signed
  on; else the forms application's sign-on, registered with
  `form.RegisterSignOn` and run by `form.SignOn`). The block terminal's
  sign-on is not `Env.Logon`: a listener whose backend is a Greeter of
  another device (MPE's HELLO) must not greet a 3270. `form.Run` and
  `form.RegisterApp` are gone: no protocol runs an application by name
  any more. With login off, an account that no longer exists now ends
  the connection, as on every other telnet session, where the block
  modes used to go on under its name.
- **Printers stay on the wire** (telnet/tn3270, telnet/tn5250): a 3287
  test page and a 5250 print job are a few records written once, with
  RFC 2355 data types (SCS-DATA, PRINT-EOJ) and RFC 2877's printer
  header, start-up codes and device names, which are telnet's; there is
  no printer device for an application to use, so a printer package
  would add a layer with one caller. The 3287's LU 3 page uses the
  device's data stream builder (`ibm3270.NewStream`).
- **IND$FILE** uses the session's file system (`session.Files`), the copy
  `Env.NewSession` makes, instead of a second copy made on first use.
- `telnet/tn3270` and `telnet/tn5250` keep aliases of the moved data
  stream names (`legacy.go`) for admin/termclient's tests, which another
  change restructures; they can import form/ibm3270 and form/ibm5250
  and the aliases go.

## Step 1: one terminal-type registry (2026-12-21)

- The IBM types are entries of `term.Profiles`, read from
  `term/res/profiles/ibm.json` (no terminfo): 3278/3279 models 2 to 5
  with and without `-E`, IBM-DYNAMIC, the 5250 displays, the printers
  IBM-3287-1, IBM-3812-1, IBM-5553-B01. Each is a profile with an empty
  terminfo entry, so the stream methods are inert without a second
  profile type: no capability, no feature, no key, a writer that writes
  text and returns `screen.ErrUnsupported` for the rest.
- The class and block facts are `plugin.TerminalMeta` / `BlockMeta`
  (aliased `term.Device`, `term.Block`) rather than types of `term`: the
  catalog (`plugin.Info.Terminal`) carries them, and plugin cannot import
  term. `plugin.Device` already names a landing's device (stream, record,
  form), hence `TerminalMeta`.
- Registry names are lower case (`ibm-3279-2-e`, as `plugin.Info`
  requires); the TERM as the terminal announces it is `Block.Term`
  (`IBM-3279-2-E`), which the UI shows and sends. Lookup ignores case.
- 3270 screens: the default is 24x80 for every model, the alternate the
  model's (none for model 2: `Block.Alternate()` then gives the
  default). The server's colour (extended attributes before the query)
  is `Color || Extended`; IBM-DYNAMIC is not marked colour, and the web
  client, which answers the Color query for it, reads `Color || Dynamic`:
  both as before. A DYNAMIC web terminal takes the largest alternate
  screen of the registry's 3270 models that fits, not a table of its own.
- The 5250 list is the union of the server's and the web client's
  expressions, which differed: the server now also takes IBM-3486-BA and
  IBM-3487-HA/HC/HG (the client already could be them). IBM-5555-B02 and
  -C02, which only the server's character class `[BCG]0[12]` matched,
  are kept as entries: a client that worked before must still work.
- `DBCS` is a block fact (5555 displays, 5553 printer), so the RFC 2877
  "host print transform makes a 3812" refusal no longer compares the
  TERM with IBM-5553-B01. An unknown `IBM-` type with printer variables
  is still a printer refused with 8903: `term.IBMNamed` is the one name
  rule, inside `term`.
- Other name rules went too: the TN3270E SCS-CTL-CODES function is for
  a device of class printer (not a TERM prefix), the web 5250's query
  reply names the entry's model, and an IBM-only telnet server tells a
  refused terminal the family's display types from the registry (all of
  them, not three examples kept in Go source).
- `Lookup` falls back by suffix to stream entries only (IBM-3279-2-X is
  unknown). `LookupStream` (menu, Progress, forms, fallback_term) and
  `StreamNames` never give a block type, so a stream session announcing
  an IBM type is "unknown" as before.
- Admin UI: the New session "Terminal" choice lists the registry's block
  displays of the families the server's `ibm` option serves (its block
  mode on), grouped by family, the screen the alternate size; the
  terminal-type pickers and `terminal` options list stream types only,
  and show a block type already set disabled, with why. The terminal
  families gain "IBM 3270" and "IBM 5250".

## One terminal-type layer, device binding in one place (2026-12-21)

Adding the IBM displays showed the layers leaking: IBM terminal types
were recognised by nine regular expressions (server block modes, TN3270E
device types, 5250 printers, the web client twice) and a displays.json,
HP block mode by a hidden profile extra; tn3270 and tn5250 were wire and
device at once and hard-wired the forms application; the form terminal
was chosen in telnet and again in backend/forms; the web client switched
on protocol names. The target, in docs/ARCHITECTURE.md ("Terminal types
and device binding"): every terminal type an entry of term.Profiles with
its device class (stream, block, printer) and block facts; one binding
function for the form terminal; tn3270 and tn5250 split into telnet wire
and form devices (form/ibm3270, form/ibm5250); the web terminal built of
client protocols and client devices chosen by the terminal type. Done in
four steps, each with `make verify` green: the registry, the binding,
the web terminal, the extension recipes and a protocol x device x
application test matrix.

## The web terminal as an IBM 3270 or 5250 display (2026-12-21)

The admin terminal can be an IBM display: termclient speaks TN3270
(classic and TN3270E, RFC 1576 and 2355) and TN5250 (RFC 1205, 2877,
4777) as a client, decodes the data streams into a screen of fields
(block.go: fields, attributes, the operator information line) and draws
it on xterm.js through term/canvas, so only changes are sent. Fields are
edited in pipelette (form/fieldedit) as on a real display, and only an
action key (Enter, PF, PA, Clear...) sends a record: the browser is a
character terminal, the keys come through charmode's key map (Shift F1
to F12 for PF13 to PF24, Ctrl-P 1..3 for PA1..PA3, Ctrl-L for Clear).
The client is written from the specifications (GA23-0059, SA21-9247) and
tested against pipelette's own servers; what it leaves out (5250 field
rules beyond protect and numeric, WEA and WDSF, GE graphics, ATTN on
3270...) is listed in termclient/CONFORMANCE.md. Its texts are in
`res/oia.json`.

## Ports checked while typed: GET /api/ports/check (2026-12-21)

A port clash was found only on Save: the server was stored, then
showed "address already in use". The server dialogs now ask, 300 ms
after typing pauses, `GET /api/ports/check?addr=&listener=&proto=`
(control.CheckPort). It answers the stored servers on that port whose
interface overlaps (the same address, or either on every interface;
`localhost` as both loopbacks, other names compared as written, no
resolver asked), whether something else on the host holds it, a reason
it cannot open otherwise, a free port to use instead and the ports held
within 10 of it.

The host is tested by listening on the address over TCP and closing at
once: a local bind, which is what the transports do (both are TCP);
nothing is sent. Only "address already in use" counts as taken, and not
when a running pipelette server (the one edited included) explains it:
a server's own port is free for it. Another failure (permission denied
below 1024, an address this machine lacks) is reported as `error`, the
port otherwise free. A server switched off on the port leaves it free
(only one can run) but is listed, with a suggestion. The suggestion is
the next port, from the typed one, that no stored server uses and that
binds now; for a port below 1024 it starts at the protocol's usual test
port (plugin.ServerMeta.Port), which needs no privilege. Port 0 is
always free. The check is advice: it races with anything opening a port
after it, so the Save-time behaviour is unchanged.

The servers list is sorted by port, each row led by its port, so the
ports used and the gaps read down the list.
## IBM hosts: telnet options ibm and code_page (2026-12-21)

A 3270 or 5250 server is telnet with block modes, not a protocol of its
own: the telnet negotiation, the accounts and the forms are the same,
and a real TN3270 server also answers other terminals. Two telnet
options say what an IBM host is: `ibm` (auto, 3270, 5250, off) picks
the block modes served, and with one family only, any other terminal is
told, in a resource text (`res/text/ibm-only.txt`), which terminal types
to use, then disconnected; `code_page` picks the EBCDIC page
(`internal/ibm/ebcdic`, 21 pages from glibc's tables) the screens and
the fields read back are in. The New server dialog lists "IBM 3270 host"
and "IBM 5250 host" beside telnet, since one looks for 3270 rather than
telnet: they are telnet with `ibm` set, and the dialog asks for the code
page. IND$FILE CUT frames and the 5250 printer's SCS job stay in 037:
their data is the transfer's or the printer's, and CUT's control
characters are defined in 037. Each block mode lists its display types
in `res/displays.json` (plugin.Display, in the catalog), so the admin
UI's New session offers them and a test checks the web terminal's
client can be every one.

## Screen updates by difference: term/canvas (2026-12-21)

The Progress-style application drew every screen from a cleared
terminal, on every key: moving the menu highlight erased and redrew
the whole screen, which blinks on a real emulator. It now draws into
`internal/term/canvas`, a copy of the screen in memory; `cursor`
sends the terminal only the cells that differ from what it shows
(curses' doupdate does the same, virtual screen against physical).
Changed cells a few apart go out as one run rather than two cursor
addresses; when more than half the screen changes, a clear is
shorter. The application keeps drawing whole screens, which stays
simple; the canvas decides what goes out. The canvas works on
screen.Writer, so it stays a helper below any full-screen backend
(the menu backend could use it too).

Tests that searched the byte stream for a sentence no longer can: a
sentence that shares its start with what was on the screen is sent
from its first different character. They read the screen instead:
`internal/term/vtscreen` is a small ECMA-48 terminal for tests (cursor
addressing, erases, SGR reverse and underline, DEC line drawing,
telnet IAC stripped, the session's character set decoded), and
`plugintest.Conn.ExpectScreen` waits for a text written on the screen
since the last Send. Checks of the bytes themselves (the line-drawing
designation, BEL) keep `Expect`.

## Progress-style application: navigation (2026-12-21)

The application's menus were hard to move around on a real terminal:
a number only moved the highlight, F4 was the only way back, and
nothing said where a screen was. Now a number runs its choice;
BACKSPACE (which edits nothing on a page or in a browse) goes back as
END-ERROR does; RETURN leaves a page or a browse with nothing to
choose; the header shows the trail when it fits; a form opens with its
keys in the message area. These are the application's choices, which a
Progress application makes for itself; the key functions and their
bindings (PROTERMCAP) are unchanged. ESC is deliberately not a back
key: every PROTERMCAP entry served uses it as the first key of chords,
and binding it would break ESC-? (HELP) and the others.

## 2026-12-18: the host character set, at the session boundary

PuTTY's Translation settings (Remote character set, UTF-8 line drawing,
poor man's lines, ambiguous width, raw copy), which the ZeeOS PuTTY
package now sets per session, can only be checked against a host that
sends a single-byte set. A server has one (`charset`, default `utf-8`),
an account may name its own. Emulations stay UTF-8: `session` translates
at the connection, after the line discipline and the watchers' mirror,
so every protocol and backend gets it at once and the admin sees
Unicode. Tables are the Unicode Consortium's mapping files, glibc's
charmaps where it has none, as files in `charset/res/sets/`; no
golang.org/x/text. What the set lacks goes out as `?`, an undefined byte
comes in as U+FFFD, both counted. Erase removes one character whatever
IUTF8: a tty in a single-byte locale has IUTF8 off and one byte a
character. Telnet CHARSET cannot change the set: the server's wins, the
client's REQUEST is accepted only if it names it. The progress backend's
`charset` option is replaced by the server's set (migration 014 moves
it). Character sets have no Settings switch. 3270/5250 block modes stay
EBCDIC (code page 037), untouched.

## 2026-12-18: Progress-style backend: PROTERMCAP keys, terminfo drawing

French agri-food ERPs run on Progress OpenEdge's character client over
telnet and SSH; the owner wants to test emulators against that kind of
application. The progress backend binds keys exactly as the PROTERMCAP
file's entries (copied into res/keys.json with their tc= chains), so an
emulator's settings show as they would against a real Progress client
(PuTTY's End key, application cursor keys, F1-F5 on a vt220). It draws
through the terminfo profiles like every emulation, not with
PROTERMCAP's is/GS/GE strings. The vt220 profile is not UTF-8, so its
text goes out in the session's charset option directly rather than
through the profile's writer. The application (a fictitious cannery) is
original: no real ERP's screens, names or data.

## 2026-12-17: proxy servers explain themselves

The owner, about the SOCKS and HTTP CONNECT pages: "its configuration
page is not good and i dont understand. is it wired to other servers?"
A proxy's Overview now says how a tunnel picks its server (by port,
whatever the host; never outside pipelette), lists every other server it
can reach by port (those not running greyed), and gives the client
setting to copy. It is drawn from protocol metadata, not protocol names:
`ServerMeta.proxy` (`res/proxy.json`: the client's proxy type as PuTTY
names it, a note), present exactly for the proxy group. A choice option
may describe its choices (`Field.choice_info`, a title and a sentence
each), which the form shows as cards with the help as a secondary line:
auth is "Anyone" / "Accounts of this server". An account form says when
its accounts go unused (`unused_if`, in show_if's form); the Accounts
page then says so rather than hiding. A tunnel's records say where it
went: the target's connection has via `proxy` and `proxy_id`, the
proxy's own `reached_id` (migration 013), and a session that came
through a proxy is listed "through <proxy>".

## 2026-12-15: secure cookie, proxied connections' local address

- **`admin.secure_cookie`** marks the sign-in cookie Secure; off by
  default, since the example serves the UI over plain HTTP on 127.0.0.1;
  on behind an HTTPS reverse proxy.
- **A connection reached through SOCKS or HTTP CONNECT has the address
  the client reached the proxy at as its local address** (with the
  server's port), not the listener's bind address: an FTP server bound
  to 0.0.0.0 announced `227 (0,0,0,0,...)` and listened for the data
  connection on every interface. It now announces and listens on the
  proxy's address. The data connection itself is not tunnelled: Reach
  reaches listeners only, so a client must open it directly.

## 2026-12-15: what uses an extension turned off stays editable

An account may name a backend that is off (its sessions fail until it is
on), and a server whose protocol or backend is off can be edited and
switched off, its options unchecked until then; creating one is refused.
Before, one such account made every account change on its server fail
after the database write, so revoked passwords and keys kept working.
Turning on an extension already on changes nothing (it used to reopen
its servers). Replacing a listener stops the old one outside the
server's lock, since a connection ending may call back into the server.
The admin UI's labels follow the rest: a server's Requests page is
Connections (path /requests kept), Settings' Backends page is Emulations.

The line discipline echoes before the reader: Input takes the output
lock before the discipline lock, so a program woken by a line writes
after its echo, as on a tty. Client-driven queues are bounded: FTP
commands during a transfer (64, then the socket), NS/VT type-ahead
(`ldisc.MaxQueued`), SSH env (64 per channel), an HTTP CONNECT request
(64 KiB, then 431).

## 2026-12-15: an account is a name and an optional password

- **An account is a name and an optional password** (and SSH keys where
  the protocol takes them), on every server; the owner: "an account is a
  user + optionally a password", "the goal is to unify account ui across
  servers". Without a password it logs on without one, as each protocol
  really does: no `Password:` after `login:` (login(1) with an empty
  password), `HELLO user.PIPELINE` without the user password prompt (MPE
  asks only for passwords that are set), SSH "none" (decided per user by
  NoClientAuthCallback) and any password, FTP 230 straight after USER
  (RFC 959 4.1.1; a later PASS gets 202), any password on SOCKS5 and HTTP
  CONNECT, the user id on SOCKS4. With keys and no password, only a key.
  The guest flag goes; this replaces "a guest is asked no password" and
  "open access" of 2026-12-11.
- **Each protocol describes its accounts** (`plugin.AccountForm`,
  `res/account.json`): the name's label, help, example and check, the
  password's label, help and what having none means, `keys` exactly when
  publickey is accepted, its logon. The admin UI draws one set of
  account screens (list, page, new-account dialog) from it, with no
  protocol knowledge: since a server keeps its protocol, its accounts may
  differ by protocol (owner).
- **Login off runs as an account.** telnet, raw and NS/VT with `login:
  false` name one of the server's accounts in `account` (field type
  `account`), required; it replaces `user` and "login off needs no
  account" (2026-12-11). The admin refuses a name the server has no
  account for, and refuses to remove or rename that account (renaming it
  in the option would reopen the server and drop its sessions).
- **Migration 012**: guests lose the flag and any keys (keys would make
  them key-only); an account that could not log in (no password, no
  keys, not a guest) gets the hash of a random password nobody knows,
  so it still cannot (a Go step after the SQL, store/after.go); a
  login-off server's `user` becomes an account of that name on that
  server, found or made without a password (`guest`, `GUEST` on NS/VT,
  for a name no account could have). The `guest` column is dropped.
- **The account screens show one way in at a time** (owner: "switching
  between open, password and key was better"): "Signs in with" Password,
  SSH key (where the protocol takes keys) or Open, as before 59258f0.
  Open is no password and no keys; saving a password removes the keys,
  adding a key removes the password, after the new way is saved; Open is
  confirmed with what it removes. The model is unchanged: an account with
  both reads as Password ("password or SSH key").

## MPE accounts (2026-12-15)

On an HP 3000 the logon belongs to the host, not to the command
interpreter: NS/VT servers own it (`internal/mpe`), whatever the
emulation, with HP's CIERR texts and the release 3.0+ prompt ("ENTER
USER (MANAGER) PASSWORD:"). The accounting structure is MPE's at its
simplest: one account, PIPELINE, without a password, whose users are the
server's accounts, group PUB. An account stays a name and a password; on
NS/VT the name is an MPE user name, stored upper case
(`plugin.AccountName`). HELLO naming another account is CIERR 1437. A
first version (3766c71) had USER.ACCOUNT names, per-user attributes
(home group, account password) and a generic secret field type; the
owner chose the simpler binding ("an account is a username and a
password so we can simply bind account to mpe and pipeline"), and it was
removed. The mpe backend has no account or group options; on other
protocols its identity is the account's name, of PIPELINE. Migration 010
made hpvt accounts USER.ACCOUNT; 011 makes them USER (duplicates Un),
drops the attrs column and turns the hpvt `user` option into the user
alone.

## The admin terminal on every protocol (2026-12-15)

The NS/VT wire format is `internal/proto/hpvt/vtwire`, shared by the
host and the admin terminal's NS/VT client (termclient/hpvt.go), which
behaves as freevt3k for a terminal that is not an HP block-mode
terminal: block mode refused (forms fall back to character mode),
Ctrl-Y the break, Backspace BS, no window size. `auth.SignedInAddr`
carries the connection's hints, `User` and now `Term`;
`plugin.Env.NewSession` takes `Term` as the client's own when the
protocol sent none, `term_force` winning: the same rule as a telnet
TTYPE. The admin terminal opens only on telnet, ssh, raw and hpvt;
other protocols get 400 and the UI does not offer them. A matrix test
runs every one of those protocols with every emulation through the
admin terminal's client.

## Protocol metadata and the New server dialog (2026-12-15)

Protocols describe themselves like backends (`plugin.ServerMeta`:
title, group, usual test port, emulation or not, whether the client
reports its terminal type, starting terminal type); the UI's lists of
ports, terminal types and names are gone. The New server dialog picks
the protocol in the grouped picker and preselects none: the first by
name was the character generator, never what anyone wanted. The
terminal type is chosen first as the client's or a fixed one, the
picker shown only for a fixed type; servers whose clients never say
(NS/VT, raw) have no such choice.

## 2026-12-15: TTerm for Linux is a target too

- **What pipelette serves is now planned against TTerm** as well as
  PuTTY: ZeeOS ships TTerm. Its modules, read from the
  2.1.2-12767 RPM, and the coverage are in docs/TTERM.md; the plan is
  PLAN.md, "TTerm coverage", milestone 6.
- **TN3270E and TN5250 move from "later" into the plan**: they are among
  the main uses of TTerm, and PLAN.md had them as later extensions. Their
  screens are block mode, so their profiles are written in Go (the
  `term.Profile` interface allows it), not terminfo data.
- **Telnet over TLS will accept TLS 1.0**, because TTerm offers SSL3 and
  TLS 1.0 by default and TLS 1.1/1.2 only when ticked. Go no longer has
  SSL3, so that case is shown as a refused handshake.
- **Not planned at first:** HP NS/VT (no public specification), SSH
  GSSAPI (needs a Kerberos KDC), terminal types with neither a terminfo
  entry nor a public manual. All but GSSAPI were then recovered and
  served (see the entries of 2026-12-15 below).

## 2026-12-14: a guest is asked no password, on any protocol

- **The login prompt skips the password for a guest account**, whether
  the name was typed or carried by the protocol (telnet NEW-ENVIRON USER,
  rlogin). SSH already let a guest in through "none"; telnet asked
  `Password:` and accepted anything, so a PuTTY session with a user name
  set still stopped at a prompt that checked nothing. This replaces "the
  password is still asked" (milestone 2, 2026-12-11).
- An unknown name still gets the password prompt, as before, so a name
  that does not exist is not told apart from a wrong password.
- **An SSH session the client ended says "client closed"**, as telnet and
  raw already did. The client's EOF reaches the backend as end of input,
  and the backend then returned before the channel's request loop saw the
  connection go, so a closed PuTTY window was logged as "backend ended".

## 2026-12-14: accounts belong to a server

- **Each server has its own accounts**, made on its page; the Accounts
  page, accounts per server type and the per-server selection are gone.
  pipelette is a test server: an account is a fixture of the server it
  tests, and the shared models (per type, then an identity with
  per-type capabilities, tried and dropped before release) made the UI
  harder to follow than the duplication they saved. The user chose it.
- Migration 003 copies each account of migration 002 into every server
  of its type that let it in (all, or those whose selection named it),
  keys included, and drops the selection columns.
- The server keeps one live table per listener, by name, given before the
  listener opens and swapped on each account change; Close drops it.
- A server's protocol cannot change to one its accounts don't suit (keys
  on telnet): the change is refused with the accounts at fault.
- New databases seed `guest` (open, test menu) on each server with
  logins, as the single shared guest was before.

## 2026-12-11: a terminal in the admin UI

- **The server page connects to the server**, so a server can be tried
  without a client. The admin API asks the server for a connection to
  the listener (`server.Connect`) and speaks the listener's protocol over
  it: telnet through a small client (ECHO, SGA, TTYPE xterm-256color,
  NAWS; everything else refused), SSH through x/crypto/ssh's client with
  a pty ("login as:" and the password asked in the terminal, as PuTTY
  does), anything else as bytes. The browser runs xterm.js.
- **Nothing touches the network:** the connection is an AF_UNIX socket
  pair given to the listener's handler as if accepted, with the
  browser's address as its remote address; it counts against max_conns
  and closes with the listener. A net.Pipe was tried first: unbuffered,
  so telnet's two sides negotiating at once blocked each other.
- **golang.org/x/net/websocket** carries it: a Go team module, within the
  dependency rule; the standard library has no WebSocket. The upgrade is
  a GET, so it is refused without an Origin of the admin UI's own host
  (the session cookie is SameSite=Strict as well).
- **Autologin:** `?account=<id>` (an account of that server) makes the
  connection's remote address an `auth.SignedInAddr`, a Go type no
  network connection can carry; SSH lets that account in through "none"
  and telnet/raw skip the login prompt. Passwords are stored hashed, so
  replaying one was never an option.
- **xterm.js** (`@xterm/xterm`, `@xterm/addon-fit`) is built in like
  React: only its compiled output is embedded. CSP already allowed
  inline styles, which it uses.

## 2026-12-11: accounts belong to a server type

- **An account has a type (`proto`): SSH accounts sign in to every SSH
  server, telnet accounts to every telnet server.** One global table made
  the admin UI unreadable: the same account offered SSH keys to telnet,
  "guest" meant "any password" on telnet and "no prompt" on SSH, and
  nothing said where an account worked. The user first suggested accounts
  inside each server, then per server type: the type is what decides how
  one signs in, and a PuTTY test usually wants the same `test` on ssh
  :22 and ssh-legacy :2222.
- **A protocol declares its sign-in methods** (`plugin.Info.Auth`:
  `password`, `publickey`); none means no accounts. The server checks an
  account against it (keys only where `publickey` is accepted), and the
  UI reads it from the catalog: no protocol knowledge in the UI.
- **Login off needs no account.** telnet/raw `login: false` used to log
  everyone in as an account, which could be deleted from under the
  server. Now `user` is only the session's name (default `guest`) and the
  session lands in the server's backend, else `shell`.
- Migration 002 copies each existing account into ssh, telnet and raw
  (keys on ssh only), so nobody loses a login. Names are unique per type.
- Where a session lands is unchanged: the account's backend unless the
  server sets one.
- **A server chooses who signs in:** every account of its type (the
  default, so accounts added later work at once), or only selected ones
  (`accounts_only`, `accounts`: IDs, a JSON column on the listener). The
  running server sees a filtered view of its type's table, which follows
  account changes without reopening. IDs of another type or of deleted
  accounts are dropped when the server is saved.

## 2026-12-11: CI and deployment

- **GitHub Actions, as claudication:** `ci.yml` (tidy-check, verify,
  build; then `make repro` and `make dist` with the artifacts kept 14
  days) and `release.yml` (a `v*` tag publishes plain binaries and
  `SHA256SUMS`, notes from the annotated tag). Platforms: linux amd64 and
  arm64 (pure Go, cross-compiled).
- **An Alpine container instead of PLAN.md's Debian 13 CT,** at the
  user's request. `scripts/install.sh` supports both: OpenRC with
  `supervise-daemon` and `capabilities="^cap_net_bind_service"` (ambient,
  as systemd's `AmbientCapabilities`), `no_new_privs`, a log file with
  logrotate; or the systemd unit of `deploy/pipelette.service`.
- **install.sh writes pipelette.yaml once**, with `ADMIN_LISTEN`
  (default `0.0.0.0:8080`: the container is on DEV, and the UI has to be
  reached) and `ADMIN_PASSWORD` or a generated one shown once. It never
  rewrites the file.
- **Updates stop, snapshot, swap, start**, and roll back the binary and
  the state if the new version does not answer `/api/session` within
  `BOOT_TIMEOUT`. No handover as in claudication: a test server can be
  down for a second, and its sessions are throwaway.
- The OpenRC script does not run `check-config` before starting:
  `start_pre` runs as root and would leave the database root's; `run`
  validates everything before serving anyway.
- **deploy.sh builds on dev-build through rtk** (`BUILD_WRAP`, as the
  workstation rules ask), from a pushed commit in a separate clone
  (`~/pipelette-deploy`), and installs through `pct` or SSH.

## 2026-12-11: admin UI, state database, live changes

Asked for: an admin UI in claudication's style (TypeScript, object
oriented), servers added and removed like claudication's clients (type,
port, every setting), accounts and their credentials, changes live,
"a database + config yaml like the other projects", the admin password
in the configuration.

- **pipelette.yaml replaces pipelette.json**, and keeps only the
  process's settings: `state_dir`, `log`, `admin` (`listen`, `password`
  hash, `session_hours`), `files`. pipelette never writes it (comments
  survive; `/etc` stays read-only under `ProtectSystem=strict`). The JSON
  file, its `version` and its `users`/`listeners` are gone, with no
  importer: nothing was deployed yet (milestone 3).
- **Servers (listeners) and accounts live in SQLite**,
  `<state_dir>/pipelette.db`, schema in `internal/store/res/migrations/`,
  versioned with `PRAGMA user_version`. One connection, WAL.
- **Two non-Go-team dependencies**, a deviation from the rule in PLAN.md
  and MODULES.md, asked for by the user: `go.yaml.in/yaml/v3` (the
  maintained yaml.v3, as ozone) and `modernc.org/sqlite` (pure Go, as
  ozone and claudication, so the binary stays static with
  `CGO_ENABLED=0`). They bring their own indirect modules
  (`modernc.org/libc`, ...). No cryptography comes from them.
- **YAML keys are snake_case**, like ozone and like pipelette's own
  extension options, not claudication's kebab-case.
- **A new database is seeded** from `internal/control/res/defaults.json`: the
  listener set of the old example file and a `guest` account (menu). No
  password account is seeded: passwords are set in the UI.
- **Live changes.** `server` became a mutable set: `Open` (a listener of
  the same name is closed first, with its connections; if the new one
  cannot bind, the old one is reopened), `Close`, `Shutdown`, `Running`.
  `auth.Users` is swapped whole (atomic pointer) and parses SSH keys
  itself, so the SSH handler no longer caches keys at construction.
  Sessions already logged in are not affected by account changes.
- **`control` is the only writer**: validate with the real registries
  (`server.Check` builds the handler), write the database, apply. A
  stored server that cannot bind stays stored and enabled, shown as
  failed with the error, rather than refused: the cause (port in use,
  missing capability) is outside pipelette and may go away.
- **A server logged in as a removed account** (`login: false`) refuses
  connections (logged) until changed; the account delete is not refused,
  since options are opaque to the core.
- **Extensions describe their options** in `options.json`
  (`[]plugin.Field`), carried in `plugin.Info.Options` and served by
  `/api/catalog`; the UI draws forms from it. `plugintest.CheckFields`
  keeps file and struct in step. Field types are generic (string, text,
  int, bool, choice, strings, account, terminal, json), so a new
  extension needs no UI change.
- **`config.Decode` became `plugin.DecodeOptions`**; the data model moved
  to `internal/model` (`Listener`, `Account`, `Key`); `Listener.Term` is
  a string (was `term.default`). Names may now contain colons (the
  default `proto@host:port` does) but no space or control character.
- **Admin authentication:** one password, its hash in pipelette.yaml
  (asked for, rather than a first-run setup page); cookie sessions in
  memory (a restart signs out), `SameSite=Strict`, idle timeout; five
  failures per address per 15 minutes; non-GET requests from another
  origin (`Sec-Fetch-Site`, `Origin`) refused; CSP `default-src 'self'`.
  Plain HTTP: `admin.listen` belongs on a management address.
- **The UI** is React 18, Tailwind 4, Vite 6, TypeScript in `web/`,
  compiled into `internal/admin/webdist/` by `make web` and embedded; npm
  packages are build tools only. A Makefile (as ozone) now drives web,
  typecheck, build and verify; `scripts/remote.sh` with no argument runs
  `make verify`.
- **Updates are partial where it matters:** `PUT /api/listeners/{id}`
  without `enabled` keeps it (the UI switches it with its own call), and
  `PUT /api/accounts/{id}` keeps every field left out, so a rename does
  not resend (and race on) the backend.
- `scripts/interop.sh` sets its servers and account up through the admin
  API, and checks that removing a server closes its port.

## 2026-12-11: milestone 2 (terminal types, menu, telnet, SSH)

### Terminal types are data

- **A terminal type is a terminfo source entry plus metadata**, not a Go
  package per type as MODULES.md had it. The entries (`internal/term/res/profiles/*.ti`)
  are exported unchanged from the ncurses 6.5 database (`infocmp -1 -x`, X11
  licence); `profiles.json` adds the documents each follows, the
  identification reply (a regular expression) and DEC features terminfo has
  no name for (`XDHLT`, `XDWL`, `XALN`, `XG0UK`, ...). pipelette evaluates
  terminfo parameterized strings itself (`term.Tparm`). A new terminal type
  is two pieces of data; the `term.Profile` interface still lets a type be
  written in Go (SUPDUP will need it).
- Shipped: ansi, vt52, vt100, vt102, vt220, xterm, xterm-256color, putty,
  putty-256color, linux.
- Padding (`$<n>`) is stripped: no fill characters are sent.
- Input is decoded in 7-bit form only (no C1 controls).
- A TERM nobody knows falls back to the shorter name (`xterm-kitty` to
  `xterm`), then to the menu's `fallback_term` (vt100).

### Test screens are data

- Each screen is a JSON file of abstract operations in
  `internal/screens/res/screens/`, texts in `internal/screens/res/text/`. Palettes,
  gradients, the line-drawing table, the frame and the ruler are
  generators in code (algorithms, not resources).
- A screen whose required features the profile lacks is still listed and
  drawn on request, with a note: an emulator claiming vt100 may well show
  colours, and that is worth seeing.

### Menu

- One reader goroutine; keys are decoded with the session's profile, a
  lone ESC is flushed after 50 ms. Arrow keys and Enter, or the letter
  shown. Identification sends the profile's DA query (and DA2 when it has
  one) and lists every profile answering the same way.
- The emulated shell is not offered from the menu: both would read the
  session.

### Telnet (written by a subagent, reviewed)

- The option registry is keyed by name (with aliases such as `ttype`,
  `sga`), not by code; codes are in the metadata and lookups exist both
  ways. The listener's option struct is `telnet.Config` (`Options` is the
  registry).
- No TCP urgent data (no portable Go API): DM is sent in band after AO,
  a received DM does nothing.
- AO discards output until the program next waits for input; GA and EOR
  are sent when the program waits for input (the idle hook added to
  ldisc).
- TTYPE: TERM is the first name; the list ends on a repeat or wrap, at
  most 16 names. ECHO starts off (NVT default) and goes on when the client
  agrees. LINEMODE: EDIT follows ICANON, TRAPSIG follows ISIG, SLC mapped
  to the line discipline (BSD telnetd's table), FORWARDMASK refused.
- NEW-ENVIRON USER pre-fills the login name; the password is still asked.
- ldisc gained `Special` (inject IP/EC/EL as the special character),
  `SetDiscard`, `OnIdle` and `Waiting`.

### SSH

- **Profiles:** `modern` is x/crypto/ssh's secure set without SHA-1 key
  exchange (RFC 9142) and without ssh-rsa signatures; `legacy` adds
  everything x/crypto/ssh lists as insecure; `custom` lists names checked
  against x/crypto/ssh. Not available: sntrup761, compression, ssh-dss
  (x/crypto/ssh no longer implements it).
- **Host keys:** ed25519, ECDSA P-256, RSA 3072, generated by the standard
  library and stored in OpenSSH format in `<state>/ssh/<key_set>/`. A
  listener with another `key_set` has other keys, to test "host key
  changed".
- **Negotiated algorithms** are only exposed by x/crypto/ssh to the
  authentication callbacks; they are captured there, by client address.
- **What the client offered** is read by `kexlog` from the clear-text
  KEXINIT, without touching the stream.
- **x11-req is refused** (not accepted as MODULES.md said), so clients do
  not wait for X11 channels that never come.
- **Forwarding is in-process:** local forwards reach built-in services by
  port (7 echo, 9 discard, 13 daytime, 19 chargen, 37 time), everything
  else is "administratively prohibited"; a remote forward is answered by
  one channel back with a greeting (retried, since clients register the
  forward only after the reply).
- **Agent forwarding:** the public keys are listed through
  x/crypto/ssh/agent, never a signature.
- **Channel EOF ends the input only** (`ldisc.CloseInput`): a command may
  still be writing (`ssh host info < /dev/null`).
- **Without a pty** a session has line assembly but no echo and no output
  conversion, as on a pipe. The shell backend now only forces ICANON.
- **One in-memory file tree per SSH connection,** shared by its shell,
  SFTP and SCP channels; each new connection starts from the seed.

### SFTP and SCP (written by a subagent, reviewed)

- SFTP v3 extensions announced: posix-rename, statvfs, fstatvfs, fsync,
  limits (@openssh.com); hardlink, readlink and symlink unsupported. v3
  has no code for "exists", "is a directory"...: FAILURE with the message,
  as OpenSSH. Owner is uid/gid 1000 "pipelette". Handles remember a path.
- SCP: only 0x01 error replies (as OpenSSH's run_err); quota checked
  before accepting a file; uploads buffered per file; `-f` operands
  wildcard-expanded.
- vfs: writes change a file in place when this tree owns its content
  (sequential uploads are linear, not quadratic), and a write ending past
  the quota (or 1 GiB without quota) is refused before allocating.

## 2026-12-11: resources are files, Go 1.26

- **No resource is hard-coded in Go source.** Texts users see (welcome
  text, command help, usage, intros), the seeded file tree and its
  contents, terminal descriptions and test screens live in files next to
  the package that uses them and are embedded with `go:embed`. Code keeps
  only algorithms (pattern generators), registration metadata (name, one
  line summary, spec IDs) and log messages. The seeded tree is
  `internal/vfs/res/seed/tree.json` (paths, modes, generators) plus
  `seed/files/` (contents): embed cannot carry file names with quotes or
  backslashes, so names live in the manifest.
- **Go 1.26** (`go 1.26.0`, `toolchain go1.26.12`, cached on both
  machines), because current `golang.org/x/crypto` (v0.61.0) requires
  it, and pinning an old x/crypto to stay on Go 1.24 would mean missing
  its security fixes. Go 1.26.12 also carries the newer validated Go
  Cryptographic Module (v1.26.0).

## 2026-12-11: milestone 1

- **Module path `github.com/nebuloss/pipelette`**, like ozone.
- **No dependency yet.** `go.mod` is empty; `golang.org/x/crypto` comes
  with SSH (milestone 2), as planned.
- **The menu backend moves to milestone 2.** It draws test screens, which
  need the terminal profiles (`term/`), planned for milestone 2. Milestone
  1 has the `shell` and `echo` backends; `shell` is the default.
- **No `unix` transport yet.** Nothing needs it; tests use TCP on
  loopback.
- **Users only in the configuration.** Passwords are PBKDF2-SHA256 with
  600,000 iterations (OWASP 2023), stored as
  `pbkdf2-sha256$<iter>$<salt>$<key>`. An unknown name costs the same
  time as a wrong password. A `guest` user accepts any password.
- **Line discipline details** (`internal/ldisc`):
  - one canonical line per `Read`, as Linux does, so a reader never
    consumes the next line by accident;
  - input beyond 1 MiB unread is dropped and counted ("overruns"), like a
    tty buffer, rather than blocking: blocking would also stop ^C;
  - `_POSIX_VDISABLE` is 0 (Linux);
  - a signal character makes the next `Read` return `ErrInterrupted`
    once (the EINTR of a blocked read) and posts a session event, so
    commands that are busy writing notice it too.
- **Raw TCP newlines.** In canonical mode CR LF and a bare CR both end a
  line (as a telnet NVT does), so PuTTY (CR LF) and netcat (LF) both work;
  in raw mode the program sees the exact bytes. The server does not echo
  by default, since raw clients echo locally.
- **The file quota counts bytes written** by the session, not the net
  size of the tree: simple, and enough to stop a client filling memory.
- **Seeded files** include a 100 MiB text file and a 10 MiB binary file
  generated on read (not stored), and names that are awkward on purpose
  (backslash, quotes, 244 characters, Unicode, RTL).
- **Small services are TCP only** (the UDP variants of RFC 862-868 can
  come with a UDP transport).
- **systemd unit:** a static system user `pipelette` rather than
  `DynamicUser`, so the configuration can be `root:pipelette 0640`.

## A server keeps its type; its address is a port and an interface (2026-12-14)

- (Replaced on 2026-12-21: a server may change its protocol, see "A
  server may change its protocol".) A server's protocol is chosen when it is added and cannot change: its
  accounts and options are that protocol's. The PUT refuses another
  protocol (400); the UI shows it read-only. For another protocol, add
  another server.
- The editor asks for a port and an interface, chosen from
  `GET /api/interfaces` (`net.Interfaces`, read by the admin only),
  "every interface" by default so a server is reachable from outside.
  A server set to ":port" is one dual-stack socket that Go reports as
  "[::]:port"; the UI says "all interfaces" rather than an address that
  reads as IPv6 only.

## Settings, API tokens, the connection log (2026-12-14)

- **Every extension but the transport can be turned off** in the
  admin's Settings (plain TCP is the only transport; off, it would only
  stop every server) (table
  `extensions_off`). A registry refuses an extension that is off in
  `Lookup` (`plugin.ErrOff`) and leaves it out of `Names`; `Infos` and
  `Info` still see it, for the switches and for editing what uses it.
  Turning off a protocol or backend closes the servers using
  it (they show why); turning it on opens them again. Other kinds apply
  to the next session.
- **API tokens** for agents and scripts, as ozone's: `Authorization:
  Bearer plt_…`, only a SHA-256 of the secret kept (random, 32 bytes:
  nothing to guess, so no slow hash); scope `read` (GET only) or `full`
  (everything but tokens). Tokens are managed only by someone signed in.
- **The connection log** (table `connections`): each connection a server
  took or refused, written when it ends, the latest 500 per server kept:
  remote, via (network or the admin terminal), who signed in (from the
  session's `OnUser`, wired by `Env.NewSession`, and SSH's handshake),
  bytes each way, how it ended. Open connections come from the server's
  memory. The UI shows it per server (Requests) and for all (Traffic).
- **The admin API's log** (table `api_requests`, latest 1000): every call
  made with an API token (refused ones too) and every change made signed
  in, sign-in attempts included; the UI's own reads, polled every few
  seconds, would drown the rest and are left out. No body is logged.

## The UI hears of a new build from every API answer (2026-12-14)

Every API answer carries `X-Pipelette-UI`, the UI's hashed entry script.
claudication hears of a deploy when its live stream comes back; pipelette
has no stream but polls every few seconds, so the first answer after a
deploy tells the tab. It reloads at once unless something is being typed,
a dialog is open or a terminal is connected; then at the next move to
another page, or when the tab is left. (A check of index.html once a
minute, waiting for a page without any form, left tabs stale.)

`pipelette token add|list|remove` manages API tokens from the command
line, as ozone's; it refuses to open a database owned by another user, so
root cannot leave journal files the service cannot write.

## Public ids are UUIDs (2026-12-14)

Servers and accounts carry a random UUID (`uid`, migration 006) and the
admin UI's URLs use it: a row number says how many came before and is
reused after a restore, a UUID stays the same. The API takes either in a
path (`/api/listeners/<uid or id>`), so scripts written against numbers
go on working; UIDs are random, so one names one row of either table.
The UI's URLs take the UUID only: no redirect from a row number, nor
from the pages' old names (`/extensions`, a server's `/terminal`).

## Terminal sessions live in pipelette, not in the browser tab

The admin terminal was a WebSocket that opened its connection and closed
it with the tab: leaving the page ended the session, and a session could
be shown in one place only. A session is now pipelette's
(`internal/admin/terminals.go`): opened by a POST, it runs until it is
closed or its connection ends, keeps its last 256 KiB of output, and any
number of tabs attach to it (each gets that output, then what follows;
typing from any goes to it; the last tab to attach or be resized sets the
size). That gives each session its own page and URL
(`/servers/<uid>/terminal/<session-id>`, a third level under the server's
Terminal page, which lists its sessions), "open in a new tab", "copy
link" and a pop-out window on the same session. Sessions are kept in
memory only, at most 32 open, and an ended one is listed for 10 minutes;
a restart of pipelette ends them all, as it does every connection.

## Live sessions: listed, watched, closed; logs in memory

A server's Terminal page became Sessions: every live session on it, a
client's (PuTTY, ssh...) as well as the admin terminals. Each session
mirrors what it sends its client (the terminal's bytes, before the
protocol's framing) to watchers, keeping the latest 64 KiB, so the admin
UI or `pipelette sessions watch ID` shows it live, read only; it can be
closed from there too. Sessions register with their listener through
`plugin.Env.OnSession`; an admin terminal marks its connection's remote
address (`auth.SignedInAddr.Terminal`) so its session is listed as that
terminal, which opens read-write. Ended sessions are not listed.

`pipelette sessions list|watch|close` goes through the running process's
admin API (admin.listen): it is the only place live sessions are. Without
`-token`, it makes a temporary token in the database for the call.

Logs: `logring` tees the logger into a ring of the latest 5000 records,
debug included whatever log.level writes out, for the Logs pages (per
server, filtered on the `listener` attribute, and under Traffic). Memory
only, like the sessions.

An admin terminal may also land elsewhere than its account's choice
(`backend` when it is opened, carried on `auth.SignedInAddr`); a server
that sends every session to one backend still does. An account's
emulation is saved from the Emulation settings dialog, Save closing it.

Traffic is called Monitor (`/monitor`): connections, API calls and logs.
Old `/traffic` links are not redirected.

A server's Overview shows its status (live figures only: the header has
the address and state) and its emulation, read only; the emulation and
terminal type are changed in the Emulation settings dialog, saved on
their own (the server restarts, closing its connections). Its Settings
page has the address, the protocol's settings, the connections and
removing it, edited as one draft saved by one bar; the emulation is on
the Overview only.

## Health on the overview

The overview shows the pipelette process's health, as claudication's:
memory resident against the limit it runs under (a ring; warn at 75%,
error at 90%), split into Go heap in use, idle heap and the rest;
goroutines, collections, CPUs, Go version; and the room left on the disk
holding the state directory. `internal/health` reads the process's own
`/proc/self/statm` and `/proc/self/cgroup`, and its cgroup's
`memory.max` under `/sys/fs/cgroup` (as claudication's memlimit): read
only, the admin side only, about pipelette itself. This is the one
exception to "no host files outside the state directory", which keeps
holding for protocol and backend code. No limit is applied; GOMEMLIMIT,
when set, is shown as the limit.

## The API describes itself

`GET /api/openapi.json` (and `/api`) serves an OpenAPI 3.1 description,
`GET /llms.txt` a short guide for agents; both without signing in, since
they say nothing of this pipelette's data, and an unknown `/api/` path
points to the description. The description is a file
(`internal/admin/res/apidoc/`, resources are files), written by hand; a test
checks it names every registered route and nothing else.

A terminal type goes with every "Lands in": an account's (`term`, the
TERM its sessions get when the client sends none, over the server's;
migration 007) and a new admin terminal's (the TERM it announces). The
client's own TERM always wins: a session marks its TERM as a default
until the client sends one (`Session.SetDefaultTerm`). Max connections
moved to the server's Settings.

A server may force its terminal type (`term_force`, migration 008):
every session then gets the server's TERM whatever the client asks for
(telnet TTYPE, SSH pty request), to test how a client copes with a
terminal it did not choose. By default the client's choice wins and the
configured TERM is only a fallback. Either way the TERM the client asked
for is kept and shown (`requested_term` in the sessions list). The UI
shows this as one "Terminal type" list: "Client's offer" (the default),
then the specific types, choosing one forcing it.

## Audit fixes (2026-12-15)

- A connection to a protocol that signs in (SSH, telnet, raw) has 60 s
  (`server.LoginTimeout`) to do so; one that says nothing no longer holds
  its max_conns slot for ever. Protocols without sign-in (echo, chargen...)
  have no limit.
- Open connections are kept by their remote address value, not its text:
  two admin terminals from one browser, as one account, are two records.
- A read-scope token cannot attach to an admin terminal (that types);
  it can watch sessions.
- A path's UUID names one kind: an account's on a server route is not
  found.
- Logins book their try before the password check, so parallel guesses
  get no more than five.
- A server's sessions and log records carry its row id (`listener_id`):
  a rename, done in place, no longer cuts them from it.
- A settings save that cannot open the new address is refused, and the
  stored settings are put back: what is stored is what runs. A settings
  save leaves the on/off switch as stored, read under the same lock.
- The shell's line editor stops at ldisc.MaxLine, with a bell.

## The log survives a restart

The latest 5000 log records, debug included, are stored in the state
database (`logs`, migration 009) as well as kept in memory, and put back
in the ring at start, numbered on from the last run's. A goroutine writes
them in batches (every second, or 500 at a time); logging never waits on
the disk, and drops records rather than block when it falls 4096 behind.
Connections and API calls were already stored.

## TLS transport (2026-12-15)

- **Old versions and suites by default.** `transport/tls` accepts TLS 1.0
  and offers every suite Go has, `InsecureCipherSuites()` included:
  TTerm's defaults are SSL 3.0 and TLS 1.0, and a test server has to talk
  to the client as it comes and log what was chosen. `min_version` and
  `ciphers: modern` tighten it. MODULES.md had "the stdlib's default
  cipher suites".
- **An RSA certificate**, not ECDSA as MODULES.md said: TLS 1.0 clients
  and RSA key exchange suites need one. Still `crypto/rsa` and
  `crypto/x509`, made once per `cert_set` in the state directory.
- **No configured certificate path**: the files in `tls/<set>/` can be
  replaced instead, which keeps host files outside the state directory
  out of reach.
- **The transport is chosen when a server is created** (New server
  dialog), not changed afterwards: its options are on Settings.

## Proxies: the port picks the server (2026-12-15)

- `socks` and `httpconnect` reach a running pipelette server by the port
  asked for, whatever the host: a client configured with its real target
  (`mainframe:23`) through the proxy lands on the server listening on 23.
  The host name is logged. MODULES.md said "the target is checked against
  the configuration"; the port is that check.
- The tunnel is made inside the process (`server.Reach`, an AF_UNIX pair,
  as the admin terminal's), so the target server counts the connection
  with the client's address, applies max_conns and logs it. No socket is
  opened to the network.
- `auth: none` by default: a proxy setting is tested first without
  credentials. Credentials sent anyway are logged, not checked.

## TN3270 lives inside telnet (2026-12-15)

- **`proto/telnet/tn3270`, not `proto/tn3270`**: TN3270 is telnet (RFC
  1576 is a way of negotiating it), so it is a block mode of the telnet
  listener, chosen after negotiation by the terminal type or the TN3270E
  option. One telnet server serves NVT clients and 3270s alike, as a real
  host's port 23 does. The core gained a record mode (records ended by
  IAC EOR, input always binary) and a block-mode registry.
- **TN3270E is in the default offer**: TTerm and x3270 only use TN3270E
  when the server asks (DO TN3270E). NVT clients refuse it; the cost is
  three bytes.
- **The 3270 application is panels, not the shell**: a block-mode screen
  has no line discipline. Panels are files (`panels/*.txt`) in the manner
  of ISPF, attribute characters standing on the cells the 3270 attribute
  bytes take; the whole-screen panel is drawn in Go since its size is the
  terminal's. EBCDIC is code page 037, read from `cp037.txt`.
- **Functions**: RESPONSES and SYSREQ are taken, SCS-CTL-CODES for
  printers; BIND-IMAGE and DATA-STREAM-CTL are declined by
  counter-proposal (RFC 2355 7.2): there is no SNA host to bind.
- **Tested with s3270 4.3** (Debian package, unpacked on dev-build, not
  installed) in TN3270E and classic modes.

## TN5250 (2026-12-15)

- **Same shape as TN3270**: a telnet block mode (`proto/telnet/tn5250`),
  chosen by the terminal type. The panel format moved to
  `proto/telnet/blockpanel` and EBCDIC to `proto/telnet/ebcdic`, shared by
  both: a 5250 display attribute also takes a cell, so the same ISPF-style
  files describe 5250 displays, rendered in each data stream.
- **Automatic sign-on (RFC 4777 IBMRSEED / IBMSUBSPW)**: first refused
  as protocol cryptography; corrected the same day (see "TN5250
  automatic sign-on" below): the substitutes are compositions of standard
  library primitives that the RFC defines.
- **Tested with a scripted client only**: Debian 13 dropped tn5250, and
  tn5250j needs Java. TTerm will be the first real client.

## TTerm's terminal types from ncurses (2026-12-15)

- The 17 entries are exported unchanged from ncurses 6.5.20250216
  (`ncurses-term`, unpacked on dev-build, not installed), like the first
  ones. ncurses' primary names are kept (`att6386`, `tandem653`, `vp60`);
  TTerm's names (`at386`, `t653x`, `addsvp60`) are their aliases.
- Their specs cite the ncurses entry: the manuals' form numbers were not
  at hand, and none is invented. No identification query is declared:
  these terminals' answerback is not standard.

## IND$FILE from x3270's emulator side (2026-12-15)

IBM never published IND$FILE's DFT exchange. The host side follows
x3270's `ft_dft.c` (the emulator side every open-source 3270 emulator
copies): open FT:DATA, data inserts or gets until the end-of-file error,
close, then open FT:MSG with "TRANS03 ..." for success. The command line
is the 3270 menu's Option field, so the emulator's usual "type the
command and press Enter" start works. CUT mode is not served: emulators
that answer the query with a DDM reply use DFT. The files are the
session's copy of the emulated file system, like SFTP's.

## FTP: passive only (2026-12-15)

`proto/ftp` serves RFC 959 with RFC 1123 4.1, RFC 2389, RFC 2428 (EPSV)
and RFC 3659 on the session's copy of the in-memory files. PORT and EPRT
answer 502, although RFC 1123 lists PORT in the minimum implementation:
an active data connection is an outgoing connection, which pipelette
never opens (EPRT gets 502 rather than 522, which would suggest another
address family works). ACCT gets 502; STRU R, MODE B/C and TYPE E get
504; no FTPS (AUTH, PBSZ, PROT 502). A data connection from an address
other than the client's is closed (RFC 2577). TYPE A adds CR only before
a bare LF, so CRLF files are not doubled; SIZE and REST count bytes on
the wire. `idle_seconds` is RFC 1123 4.1.3.2's idle timeout.

## Kermit in the shell (2026-12-15)

`kermit -s` / `kermit -r` run the Kermit protocol (Kermit Protocol Manual,
6th edition, with long packets and attribute packets as C-Kermit does) in
band on the session, on its file system, in raw mode with the modes
restored afterwards. Stop-and-wait only: window 1 is offered (over TCP
sliding windows gain little and need selective retransmission). Binary
only (no text mode or character sets), no server mode (X and generic
commands get an E packet), no RESEND or checkpointing. Two hooks were
needed outside the command: `ldisc.Discipline.SetReadDeadline` (the
protocol's timeouts, without a reader goroutine stealing the shell's next
input) and type-ahead kept by the line editor (C-Kermit's `send` types
`kermit -ir` and the first packet in one burst; pasted lines are no longer
lost either). The sender waits 1 s before the first packet, like C-Kermit's
SET DELAY.

## Block modes are a registry (2026-12-15)

TN3270 and TN5250 were registered in a private map of the telnet package,
so neither the admin's catalog nor `pipelette list` showed them. They are
now a registry of their own, kind "telnet block mode", with summaries and
specifications; Settings can turn one off, and a turned-off mode is not
taken (the terminal then gets the ordinary line-mode session).

## SSH GSSAPI stays out (2026-12-15)

TTerm offers GSSAPI (Kerberos) authentication over SSH. A login with it
needs the client to hold real credentials for `host@server` from a KDC it
trusts (RFC 4462 3, 7.1); SPNEGO is excluded (7.3), and OpenSSH checks
each mechanism locally before offering it, so without a ticket it never
asks. `gssapi-keyex` has the same need. Serving it would mean running a
Kerberos realm, or writing a Kerberos acceptor, which the no-home-made-
cryptography rule forbids. Not served; clients skip it cleanly as it is
not offered.

## TTerm's terminal types without a terminfo entry (2026-12-15)

- Nine entries (`t27`, `vip7800`, `97801`, `v103`, `v105`, `mcdp12`,
  `freedom100`, `icl7561`, `wang2110`) are terminfo sources written for
  pipelette from public sources, in this order: manufacturers' manuals
  (Unisys 1196904 and Burroughs 1093788 for the T27, Stratus R242-00 for
  the V103, Liberty LIT001-01-1 for the Freedom One, Wang 741-1740), then
  terminfo entries (ncurses vip, p12-m/p4/p8, f100/f110/f200, tvi955;
  Terms' 97801 entry), then open-source emulators (C-Kermit for Windows'
  97801). TTerm, a commercial emulator that may have errors, is a client
  they are tested with, not a reference.
- Where TTerm differs from a public source, the source is followed and
  the difference is a "TTerm quirk", in the .ti header and in
  internal/term/CONFORMANCE.md. TTerm compatibility is kept only where it
  does not contradict a source; test screens do not depend on the quirks.
- TTerm is the only source of what has no public one; the specs and
  headers say which parts (most of icl7561, the Wang-specific part of
  wang2110, the keys of mcdp12 and v105, some identification replies).
  icl7561 and wang2110 stay partial and experimental.
- The TERM names TTerm sends are the entries' aliases. TTerm's V105
  announces `vt220` and gets the vt220 profile; `v105` exists for the
  Stratus keys.
- Attributes that take a cell are `xmc`: the writer sends one `sgr` per
  change and no reset when nothing is set. `sgr` is used whenever several
  attributes are set at once, since separate capabilities need not combine.
- The key decoder matches multi-byte keys that start with any control
  character, not only ESC (TeleVideo `^A @ CR`): wy50 and tvi955 function
  keys decode too now.
- `XEOM` (profiles.json `extra`) is sent after each block of output: ICL
  7561 and T27 send ETX, which unlocks their keyboard (T27 manual p. 3-59).
- P12 uses `CSI H` addressing (ncurses p12-m) rather than its native
  VT/DLE form, which stops at column 79 and puts NUL, DC1 and DC3 on the
  wire.
- Block and forms modes (T27 forms, ICL 7561 fields and SEND, VIP7800
  form mode) are out of scope.
- A terminfo field ending in `@` cancels only as `name@`: strings such as
  `ich1=\E[@` had been dropped from several ncurses entries (linux, ansi,
  xterm-256color...).

## IND$FILE CUT mode (2026-12-15)

CUT (frames through a 24x80 screen) is the host side of x3270's
`ft_cut.c`, checked byte for byte against the VM/CMS host frames in
x3270's `ft_cut.trc` (kept as test data with its BSD notice). The telnet
option `ind_file` picks the mode: `auto` uses DFT when the terminal's
query reply has a DDM reply, else CUT, as a real host does; `dft` and
`cut` force one, so an unmodified emulator (whose query always has DDM,
like s3270) can be tested in CUT. The option lives in the telnet core
because block modes get their settings through `telnet.BlockOptions`.
Undocumented points chosen by us: a bad frame from the terminal is
answered with a '<' frame laid out like a data request, and after 5 tries
the transfer aborts (8198); PF1, CLEAR and PA2 resend the current frame;
each download frame starts with a quadrant selector so a resend decodes
alike; a missing file gets an abort frame with TRANS34 and no start.
The translation tables are protocol constants and stay in Go.

## HP NS/VT from freevt3k, checked with TTerm (2026-12-15)

HP never published NS/VT's message formats (the NS Message Formats
Reference Manual is not online). `proto/hpvt` follows the freevt3k client
source (GPL, read as a description; its layouts come from HP's manual "as
modified by experience" with real HP 3000 hosts), and the HP manuals that
are public (MPE intrinsics, carriage control). TTerm for Linux is a
working client, not a reference (a private product may err): where the
two clients differ (abort type, driver echo values, echo byte, terminate
reply), pipelette sends what both read the same, and TTerm's differences
are listed as quirks in CONFORMANCE.md. The TM negotiation reply is the
public 14-byte layout.
The bridge to pipelette's sessions is character at a time: one read of
count 1 always pending (flag 0x2000, timeout 0, clear of TTerm's
read-with-timeout trap), the terminal's echo and line editing off, the
server echoing through the line discipline, so the login prompt, the
shell's editor and the menu work unchanged; MPE-style line reads are
not used. Writes carry no carriage control (ONLCR gives CR LF). The
session's erase character is BS, as HP terminals send it. Break and ^Y
are the interrupt. The break-enabled words go out as 0x0101: freevt3k
reads them unswapped into a byte. Abort, Logon Info, MPE control and
class 10 are not used. TERM is not negotiated: the server's `term`, which
the new server dialog sets to hp2392 for this protocol.

## TN5250 automatic sign-on (2026-12-15)

RFC 4777 section 5 is served. The DES, SHA-1 and PBKDF2 password
substitutes are the RFC's composition of standard-library primitives
(crypto/des, crypto/sha1, crypto/sha256, crypto/sha512, crypto/pbkdf2;
the seed from crypto/rand), which the no-home-made-cryptography rule
allows: no primitive is written here. All published vectors (RFC 4777
and the 4777bis draft) are tests. A substitute is computed from the clear
password, which pipelette never keeps (accounts hold PBKDF2 hashes), so:
the plain-text form is checked against the accounts; a substitute signs
on to a guest account; for an account with a password it gets I906
("automatic sign-on not allowed, a sign-on screen follows") and the
panel. Every value the client computed is a session fact, so a tester
can check it. 0004 is used for an unknown user too (the bis draft
deprecates 0002). The seed is asked in a second NEW-ENVIRON SEND once
the terminal is known to be a 5250 (RFC 1572 allows a SEND at any
time); its bytes 0-3 are redrawn since the seed travels unescaped. The
password variable is hidden from the session environment.

## TN5250 printer sessions (2026-12-15)

RFC 2877 section 6 and RFC 4777 printer sessions are served: start-up
response record (the display side's code, reused), one test job in SCS
from `tn5250/res/print/job.txt`, the end-of-job record, then an idle session
as a host keeps it. Checked with tn5250's lp5250d. Chosen by us where the
RFCs are silent: no host print transform (IBMTRANSFORM=1 gets I901 and
SCS); a DEVNAME in use gets 8902 and no retry with another name; invalid
values get 8925, a printer variable on a display type 8903; a printer
without DEVNAME is PRTnnnn, unique in the process; print-complete records
are accepted whatever their flow bytes (lp5250d sends 0x0012). The SCS
writer and decoder are a package of their own (`ibm/scs`), for the
3270 printer too later. `print_repeat_s` repeats the job, to test
successive jobs without reconnecting.

## Emulation layers and the resource tree (2026-12-15)

The code is split in three layers (docs/ARCHITECTURE.md): the wire
(protocols), the devices (the stream device with `termio` record
requests; the form terminal), the applications (backends). Until now a
block-mode protocol was also its own application (tn3270 and tn5250
each had their sign-on, menu and test panels), and a protocol that reads
lines natively (NS/VT) could only be used one key at a time. With the
layers, one application runs on every protocol that carries its device,
and a new emulation (MPE, HP block mode) is a backend or a device, not a
fork of a protocol. Code two emulations need is a helper library below
both (`form`, `termio`, `catalog`, `cli`, `hp`, `ibm/*`).

Every file a package embeds is now under its `res/` (options.json, texts,
panels, profiles, screens, seed, migrations); EBCDIC and SCS moved from
`proto/telnet` to `internal/ibm`, as neither is telnet's. One rule
instead of a directory name per package, and a package's sources and
data are told apart at a glance. `admin/webdist` stays: it is build
output.

## hp2392 from HP's manual (2026-12-15)

`hp2392` follows the HP 2392A Display Terminal Reference Manual
(02390-90001) and, for fields, the 2392A/2394A manual (02394-90001);
where ncurses' entry differs (Next/Prev keys, sgr0), the manual wins
and internal/term/CONFORMANCE.md lists the difference. `hp70092` is an
alias, not an entry of its own: the 700/92 reference manual is not
public and its user's manual shows the 2392A configuration. A profile
extra `XACSL` marks terminals whose line-drawing set ends at the end of
the line and at each attribute change (HP): the writer sends SO again.
Full-screen backends send `smkx` on entry and `rmkx` on exit, as curses'
keypad() does; the 2392A sends no cursor or editing key without it.

## Landing metadata in plugin.Info (2026-12-15)

The admin UI used to know the titles of three backends; every new
emulation needed a UI change. Backends now describe their landing
(`plugin.Landing`: title, phrase, group, what is emulated, device, own
logon, suited terminal types) and protocols the devices they carry
natively; one grouped picker serves the server and account editors.
These are short metadata next to `Summary`, not resources. Groups are a
fixed, validated set so the UI can order and head them; the Backends
registry's own check (`Registry.Check`) refuses a backend without a
landing, keeping `Info.Validate` generic.

## Form terminal (2026-12-15)

`telnet/blockpanel` became `internal/form`, and the 3270 and 5250
applications, two copies of sign-on, menu and test panels, became one,
`backend/forms`, with family overrides where their text differs.
Character terminals run it too (`form/charmode`, fields edited on the
server). Keys a character terminal lacks follow BSD tn3270's map3270
(ESC digit, Ctrl-F nn, Ctrl-P n, Ctrl-L), kept as data. Unified
behaviour: PF3 and PF12 leave a panel on every terminal, X or 90 signs
off, an untouched user field keeps the name shown, and the user name is
also tried in lower case. A protocol runs an application by name
(`form.Run`), so protocols still never import backends.

## Record I/O, Greeter and the MPE interpreter (2026-12-15)

- hpvt serves records natively and keeps character mode as the default;
  a read is never aborted: a new request replaces it and late
  completions become type-ahead, used once. `termio.Stream` emulates
  records on the line discipline and keeps raw input after the first
  record read, so type-ahead survives between reads; the cost is that
  the interrupt key typed during output acts at the next read.
- `plugin.Env.Logon` is the one logon path for protocols without
  authentication: the backend's Greeter if it has one, else
  login.Prompt.
- The `mpe` backend imitates MPE/iX from HP's manuals (Commands
  32650-90003, Intrinsics 32650-90028, Error Messages); a few CIERR
  texts not found in the manuals are marked in its errors.txt.
- `internal/cli` is the interpreter skeleton the shell and MPE share;
  the shell's command texts became a catalog.
- Known difference: freevt3k echoes CR LF after a read ended by its count
  or terminator, where MPE does not; noted in hpvt CONFORMANCE.md.

## Emulation wording and terminal families (2026-12-15)

The UI calls the backend a session runs its emulation ("Emulation", not
"Lands in") and states only native facts, since everything behind the
protocol is emulated. Terminal types are grouped by maker or lineage, a
fixed ordered set in `plugin.TerminalFamilies`, required in
`profiles.json` like the landing groups: 36 types are too many for a
flat list, and the family is what people look for. Both choices are a
modal picker with groups, search and a details pane. Items turned off
in Settings are always listed, disabled with the reason.

## HP block-mode forms (2026-12-15)

- The forms run on `form/hpblock` when the terminal profile has
  `XHPBLOCK` (hp2392 and its aliases), else on `form/charmode`; the
  choice lives only in `backend/forms`. A refusal (an NS/VT driver-mode
  reply other than 0x8000, or keys where DC2 was expected on a stream)
  switches to character mode for the session, shown on the Terminal
  panel.
- On NS/VT the block read is the client's: driver mode 2, edited, RS as
  alternate terminator (freevt3k ends a read on it only in edited mode);
  the client does the DC1/DC2/DC1 handshake with its terminal.
- A block starting with ESC is a function key with no fields: the
  terminal manuals do not say whether fields come along; VPLUS ("data is
  not transferred when a function key is pressed") and xhpterm decide.
  GS and US are both accepted as field separators (xhpterm and VPLUS use
  GS, the 2392A manual's default is US).
- Field types (`ESC & e`) go only to terminals that answer 2394A or
  70094 to the terminal ID: a 2392A has none, and xhpterm prints them.
  Host-side field checks with a VPLUS error line are not done.
- The forms backend is a Greeter: its sign-on panel is the logon, so
  there is no getty login before it.

## A server is four choices (2026-12-21)

In the admin UI a server is defined by four choices, in this order, in
the New server dialog (four numbered steps, then an optional name), in
its Settings (four cards first) and on its Overview (read only, first,
each with a Change leading to its card in Settings): **protocol**,
**port**, **terminal**, **application**. The rest (protocol options,
connections) stays below, unchanged. The aim is a clean form: what the
clients speak, where, what they are, what they get.

- **Terminal** is one picker (`ServerTerminalMenu`): the client's
  terminal type (term_force off; the fallback type for clients that do
  not say is a line with its own Change), a fixed type (term with
  term_force; on a protocol whose clients never say, the one type), and
  on telnet "IBM 3270 displays" and "IBM 5250 displays" (the option
  `ibm` at "3270" or "5250", with the EBCDIC code page `code_page` right
  under it). Leaving an IBM choice puts `ibm` back to its default,
  "auto". The New server dialog's "IBM 3270 host" and "IBM 5250 host"
  pseudo-protocols are gone: being an IBM host is what the clients are,
  not another protocol. `ibm` and `code_page` are not drawn again in the
  protocol's settings while the Terminal shows them; otherwise `ibm` is
  folded under Advanced with only "By terminal type" and "Off", and the
  code page with it. No storage changed: saved servers read as before.
- **Application** is the UI's word for the backend (it was
  "Emulation"), on server and account pages, the new-session dialog and
  Settings' Applications page; the API and JSON keep `backend`. The
  picker offers only what the Terminal can run: on IBM displays the form
  applications (`Landing.Device` "form"), plus the account's choice.
  Choosing IBM displays over a stream application switches it to the
  forms application. A saved server whose application cannot run on its
  IBM displays loads with a warning, not an error: the server already
  runs the forms application there (`Env.RunBackend`), so no server
  validation was added.
- The server's application, terminal and character set are now part of
  the Settings draft, saved with the rest by the one Save bar; the
  server's Emulation settings dialog is gone (accounts keep theirs,
  renamed Application settings). The Overview's port, interface and
  transport stats were folded into the four choices.
