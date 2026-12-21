# pipelette features: what there is and how to use it

The short tour, for a person or an agent who has to use pipelette, not
change it. Every option is in [CONFIGURATION.md](CONFIGURATION.md); the
admin API is described by `GET /api/openapi.json` and, in brief, by
`GET /llms.txt` on a running server. Adding a feature:
[EXTENDING.md](EXTENDING.md).

## The model in five lines

- A **server** (`listener` in the API) is four choices: a **protocol**,
  its **bindings** (a port on an interface each; one or several), a **terminal** (what its clients are) and
  an **application** (what runs behind). Servers and accounts live in
  the state database and change live from the admin UI or API: no
  restart.
- An **account** belongs to one server: a name and an optional password
  (plus SSH keys on SSH). Without a password it logs on without one.
- A session runs an **application** (`backend` in the API; the UI said
  "emulation" before): the shell, the test menu, MPE, the forms... The
  server may set one for everyone; otherwise each account has its own
  (default: the shell).
- The **terminal** decides how screens are drawn: the client's terminal
  type when its protocol reports one (telnet, SSH; `term` for clients
  that do not say), a fixed type for every session (`term` with
  `term_force`), or on telnet IBM 3270 or 5250 displays in block mode
  (the option `ibm`).
- Nothing reaches the host: the shell, files and programs are emulated,
  and the proxies only reach pipelette's own servers.

## Setting up a server: four choices

The New server dialog asks four steps, then an optional name. A
server has no Settings page: everything is changed from its
**Overview**, each part from its card in a dialog saved from there
(Save restarts the server; a refusal stays in the dialog, with why).
The cards, in order:

- **Setup**: the choices its protocol has, each with a Change. The
  protocol's tile has **Change protocol** (below) and, where the
  protocol has options, **Settings** (its options with their Advanced
  fold-out). Bindings, Terminal (with the character set, or the EBCDIC
  code page on IBM displays) and Application (with its settings) open
  the same sections as the New server steps.
- **Application settings** (where sessions run one): the server's application and its settings
  not at their default ("Borders: ascii"), or "Defaults", or "No
  settings"; Edit opens them alone. Both come from the application's
  manifest of options (EXTENDING.md, "An application").
- **Server**: the transport and its settings not at their default, and
  the server's own connection limit; **Connection** opens them in a
  dialog (the limit under Advanced). **Remove server**, confirmed, is
  here too. Its name (the pencil) and its on/off switch are in the
  page's header.
- **Status**, then a proxy's reach.

A link opens the Overview with a dialog: `/servers/<uid>#bindings`
(also `#protocol`, `#change-protocol`, `#terminal`, `#application`,
`#app-settings`, `#connection`). The former Settings page's links still land:
`/servers/<uid>/settings#port` opens the Bindings dialog.

| Choice | In the UI | Stored as |
|---|---|---|
| Protocol | picker by group, transport (TCP, TLS) beside it; Change protocol on the Overview | `proto`, `transport` |
| Bindings | one row per binding, port and interface, each checked live (below); "Add a binding" for another. Shown as "2323 on all interfaces", "23 on 127.0.0.1 (loopback)" | `addrs` (`addr` is the first) |
| Terminal | the client's terminal type (with the type for clients that do not say), a fixed type, or IBM 3270 / IBM 5250 displays (telnet), with the EBCDIC code page; on the Overview the host character set too | `term`, `term_force`; telnet `options.ibm` (`"3270"`, `"5250"`; default `"auto"`) and `options.code_page`; `charset` |
| Application | picker by group; on IBM displays only the form applications (the forms); "the account's choice" where the protocol has accounts | `backend`, `backend_options` (absent: the account's) |

Protocols without terminal sessions (FTP, the small services, the
proxies) have no terminal or application. Telnet's `ibm` at `"off"`
(IBM terminal types get the application like any other) is under the
protocol's Advanced settings.

### What each kind of server shows

Decided by the protocol's metadata in the catalog (`server.emulation`,
`server.terminal`, `auth`/`account`, `options`), never by its name, in
the Overview, the rail and the New server dialog:

| Protocol | Setup tiles | Application settings | Accounts | Sessions (New session) | Proxy card |
|---|---|---|---|---|---|
| telnet, SSH | Protocol (Settings, Change protocol), Bindings, Terminal, Application | yes | yes | yes (yes) | no |
| raw TCP, HP NS/VT | the same four | yes | yes | yes (yes) | no |
| FTP | Protocol (Settings, Change protocol), Bindings | no | yes, without an application | no | no |
| SOCKS, HTTP CONNECT | Protocol (Settings, Change protocol), Bindings | no | yes, without an application | no | yes |
| echo, discard, chargen, daytime, time | Protocol (Change protocol only: no options), Bindings | no | no (unless kept from a protocol it had before) | no | no |

Every server has Server (transport, limit, Connection, Remove) and
Status. New server asks the Terminal and Application steps only for a
protocol whose sessions run one: two steps for chargen.

### Changing a server's protocol

**Change protocol**, on the Protocol tile: the protocol picker (the
same as New server), then a preview from the server (a dry run: what
changes, what goes back to the new protocol's default, what goes, what
is kept, the accounts renamed or that will not fit), then Save, which
restarts the server. The server adapts it, in one place, the same for
the API's `POST /api/listeners/{id}/protocol` and a `PUT` with another
`proto` (CONFIGURATION.md, "Changing a server's protocol"):

- protocol settings: the new protocol's defaults;
- terminal: none where its connections are not terminal sessions; the
  new protocol's starting type after one that had none; a fixed type
  where clients never say theirs (raw, NS/VT: the one chosen, else its
  starting type); the client's type instead of IBM displays (telnet's);
- application: none where sessions run none; the default (the account's
  choice) after a protocol that had none; kept otherwise;
- transport, bindings, connection limit, character set, name, switch:
  kept;
- accounts: kept. One the new protocol writes otherwise is renamed
  (`guest` becomes `GUEST` on NS/VT); one that does not fit (an SSH key
  on telnet, a name MPE refuses) is kept, flagged "cannot sign in" on
  the Accounts page with why, until it is fixed or removed. A protocol
  without accounts keeps them unused, listed to remove.

## Server types (protocols)

`GET /api/catalog` gives each one's title, group, usual port and options.

| Protocol | Usual port | What it is for |
|---|---|---|
| `telnet` | 2323 | Terminal sessions with telnet option negotiation (20 options: TTYPE, NAWS, NEW-ENVIRON, LINEMODE, BINARY, EOR...). Also carries IBM 3270 (TN3270, TN3270E) and 5250 block modes when the client's terminal type is an IBM one. Over the `tls` transport: telnets. |
| `ssh` | 2222 | SSH-2 sessions, exec, SFTP, SCP, port forwarding, agent forwarding; algorithm profiles, host key sets, keyboard-interactive, banners. Passwords and keys. |
| `hpvt` | 1570 | HP NS/VT host (HP 3000 virtual terminal): MPE logon (`HELLO USER.PIPELINE`), record and block-mode reads. Starts with terminal type `hp2392`. |
| `raw` | 9000 | Plain bytes, no negotiation (netcat, a "raw" connection in PuTTY); optional getty login. |
| `ftp` | 2121 | FTP on the session's in-memory files, passive only (PASV, EPSV). |
| `socks`, `httpconnect` | 1080, 3128 | Proxies to pipelette's own servers: the port the client asks for picks the server, whatever the host. To test a client's proxy settings. |
| `echo`, `discard`, `chargen`, `daytime`, `time` | 7007, 9009, 1919, 1313, 3737 | RFC 862-868 small services, no sessions. |

**Several bindings.** A server listens on every binding it has, at
once: 2323 on all interfaces and 23 on loopback, or 2323 on one
interface's address and 2424 on another's. Same accounts, same
connection limit (counted over all), same sessions (Sessions says which address
each came in on); a proxy reaches it by any of its ports. Two bindings
of one server may not overlap (the same port on the same interface, or
one of them on every interface). One that cannot open (in use, below
1024 without the right) leaves the server **partly running** on the
others: its state is `partial`, `listening` gives each binding's `bound`
or `error`, the Overview's Status lists those not open ("binding 23 on
127.0.0.1 (loopback): permission denied", with a button to the
Bindings dialog). A server on none is failed. In the API (which says
address), `"addrs":[":2323","127.0.0.1:23"]`; a client that sends only
`addr` gets that one; `addr` with `addrs` must be its first.

**Choosing a port.** The servers list is sorted by port, each row led by
its bindings' ports. While a port is typed (New server, the Bindings
dialog), the
UI checks it before Save: it says when the port is already used, by which
server (a link) or by another program on the host, when a server
switched off is set on it, or when it cannot be opened (no right to a
port below 1024), offers "Use <port>" with the next free one, and lists
the ports taken within 10 of it. The API is
`GET /api/ports/check?addr=:2323[&listener={id}][&proto=telnet]`:
`{free, servers, host, error, suggestion, taken}`, one address at a time
(every address of `listener` is its own). It tests the host by
listening on the address and closing at once. Save still refuses or
reports a busy address as before.

**How many connections.** One limit counts every server's connections
together: Settings, Limits, "Connections at most, all servers together",
default 256 (`PUT /api/limits` `{"max_conns": n}`), applied at once. A
server may have its own as well (its Overview, Server card, Connection, Advanced:
none of its own, the default, or a number): to test how a client handles
a refusal, or to keep one client's reconnect loop from taking every
place. Over either, a connection is closed at once and counted in the
server's Refused; the log and the connection log say which limit. The
server's Overview, Status: its Open count with "limit 256 (all servers,
5 open)", or "of 10 (this server) · 256 all servers (5 open)".

The web terminal in the admin UI (and `POST /api/listeners/{id}/terminals`)
opens on telnet, ssh, raw and hpvt: the protocols whose catalog entry has
`server.terminal`.

## Applications (backends)

| Backend | Lands in | Use it for |
|---|---|---|
| `shell` | an emulated shell: `ls`, `cat`, `cd`, `stty`, `keys`, `info`, `env`, `charset`, `chargen`, `sleep`, `kermit`... (`help` lists them) | line editing, signals (^C), the line discipline, file transfer with Kermit, what the client negotiated (`info`) |
| `menu` | a full-screen test menu: 19 test screens (attributes, colours 16/256/24-bit, line drawing, double-size lines, scrolling regions, insert/delete, soft labels, Unicode, the host's character set, line drawing four ways, ambiguous width...), a key inspector, terminal identification, session info | checking how an emulator draws and which bytes its keys send |
| `echo` | everything typed sent back, or as a hex dump (`hex`) | raw byte checks |
| `mpe` | an HP 3000 MPE/iX command interpreter (`:` prompt, SHOWME, LISTF, SETVAR, `RUN TESTCC`, `RUN TESTREAD`) | HP terminals: carriage control, record reads (timed, echo off, binary, terminators) |
| `forms` | a forms application: sign-on, menu, field and colour panels | 3270 and 5250 block mode (automatic on those telnet terminals), HP block mode on `hp2392`, character-mode forms on any other terminal |
| `progress` | a Progress OpenEdge-style character application in French: main menu, lot and order entry forms (formats `x(20)`, `>>>,>>9`, `->>,>>9.99`, `99/99/9999`, `oui/non`), a stock browse, alert boxes, the two-line message area and status line, a key-function inspector and table, a character set page | checking an emulator for a Progress character (CHUI) ERP: function keys as PROTERMCAP binds them on vt220, xterm, vt100 and linux (F1 GO, F4 END-ERROR, PF1-PF4), line drawing, accents in the server's character set |

Each backend's `landing` in the catalog says what it emulates, its group,
the device it needs (stream, record, form) and the terminal types it
suits (`mpe`: `hp2392`).

## Terminal types

36 terminfo-based types in families (DEC, PC/xterm, Wyse, HP, IBM, Data
General, Unisys, Stratus, Bull, Siemens, Wang, ICL...), with aliases:
`GET /api/catalog`, kind `terminal`. The menu's screens draw with the
session's type; a type marked "partial" in its summary lacks the modes
named there.

## Character sets

A server sends and reads one **host character set** (`charset`, default
`utf-8`): UTF-8, ISO-8859-1 to 16, CP437/850/852/866, CP1250-1258,
KOI8-R/U, HP ROMAN8, DEC MCS, VISCII, Mac Roman (`GET /api/catalog`,
kind `charset`; names as PuTTY's "Remote character set" lists them, case
ignored). An account may name its own; `""` is the server's. The
applications stay Unicode: the session translates at the connection, on
every protocol (telnet, SSH, raw, NS/VT). A character the set lacks is
sent as `?`, an undefined byte read becomes U+FFFD; Sessions shows the set
and both counts. Telnet CHARSET (RFC 2066) is accepted only for the
server's set.

To check a client: the menu's **Character set of the host** (every byte
of the set, and "Crème brûlée, garçon, œuvre, 25 €"), **Line drawing:
ESC ( 0, SO/SI, box characters** and **East Asian ambiguous width**
screens, or the shell's `charset` (`table`, `list`, `lines`, `width`);
`keys`, the menu's key inspector and `echo` in hex name each byte typed
("e9 = é LATIN SMALL LETTER E WITH ACUTE"). docs/TESTING.md has the
PuTTY matrix.

## Accounts and sign-in

- Signs in with **Password**, **SSH key** (SSH only) or **Open** (no
  password: the name alone).
- An account made under the server's former protocol that does not fit
  the new one is kept and flagged: it cannot sign in until fixed (a
  password instead of its keys, a name the protocol takes) or removed.
- Telnet and raw ask `login:`/`Password:` unless `login` is off; then
  every connection runs as the account named in the server's `account`
  option.
- NS/VT: the account name is the MPE user; logon is
  `HELLO NAME.PIPELINE`.
- Proxies: `auth: none` lets anyone through; `password` checks the proxy
  server's own accounts.

## Watching and debugging

- `GET /api/overview`: what runs. Monitor in the UI: live counts.
- Sessions: `GET /api/listeners/{id}/sessions` (TERM asked and given,
  size, environment, the proxy a session came through); watch one live
  (WebSocket `/api/sessions/{sid}/watch`); disconnect it.
- Logs per server, with debug level: `GET /api/listeners/{id}/logs`.
  Connections (accepted, refused, through which proxy, reaching which
  server): `GET /api/connections`.

## Recipes

Sign in first (a token: `Authorization: Bearer plt_...`, made in Settings
→ API keys or with `pipelette token add NAME -scope full`). Ids below are
the `id` or `uid` the API returns.

**A telnet server for PuTTY, landing in the test menu:**

```
POST /api/listeners {"name":"putty-telnet","proto":"telnet","addr":":2323","enabled":true}
POST /api/listeners/{id}/accounts {"name":"test","password":"secret","backend":"menu"}
```

Connect PuTTY (Telnet, port 2323), log in as `test`.

**SSH with a key only:** create the account with
`{"name":"zoe","keys":["ssh-ed25519 AAAA..."]}`: no password, so only the
key signs in.

**An HP 3000 for an HP terminal emulator:**

```
POST /api/listeners {"name":"hp","proto":"hpvt","addr":":1570","enabled":true,"backend":"mpe"}
POST /api/listeners/{id}/accounts {"name":"manager","password":"secret"}
```

The client connects on 1570 and types `HELLO MANAGER.PIPELINE`. With
`"backend":"forms"` instead, the session runs the forms in HP block mode.

**IBM 3270 or 5250:** a telnet server; a 3270 client (x3270, s3270) or a
5250 client (tn5250) sends an IBM terminal type and gets the sign-on
panel and test panels in block mode: the forms application, whatever
the server's or account's application (one that is not a forms one, the
shell by default, gives way to it). For a server that is an IBM host
only, choose Telnet, then the Terminal "IBM 3270 displays" or "IBM 5250
displays" in the New server dialog (telnet with `"options":{"ibm":"3270"}`
or `"5250"`) and its EBCDIC code page (`"code_page":"297"` for French;
default 037); the Application offers the forms. Another terminal type
is told which IBM types to use and disconnected. In the admin UI, New
session on such a server has a Terminal choice: an IBM display
(IBM-3279-2-E, IBM-3477-FC...: the catalog's terminal types of class
`block`, with their family and screens in `terminal`), which the web terminal emulates in
block mode, in the server's code page.

**A raw server straight into the shell, no login:** create the server
and an open account (`{"name":"guest"}`), then `PUT /api/listeners/{id}`
with the whole server (as `GET` returns it) and
`"options":{"login":false,"account":"guest"}`.

**A Latin-1 host for PuTTY:** `"charset":"iso-8859-1"` in the server
(or in one account: `PUT /api/accounts/{id} {"charset":"iso-8859-1"}`);
in PuTTY, Window > Translation > Remote character set = ISO-8859-1.

**Test a client's proxy setting:** a `socks` or `httpconnect` server, then
in the client: proxy type SOCKS 5 or HTTP, proxy host and port = that
server's; then connect to any host on the port of the pipelette server to
reach. The proxy's Overview lists what it reaches.

**Try a server without a client:** `POST /api/listeners/{id}/terminals`
`{"account":"<account uid>"}`, then the WebSocket
`/api/terminals/{tid}/attach` with an `Origin` header naming the admin
host; send `{"t":"d","d":"info\r"}`, read binary frames.
