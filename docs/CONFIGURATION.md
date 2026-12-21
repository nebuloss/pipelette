# Configuration reference

pipelette has two kinds of settings:

- **`pipelette.yaml`** (`-config`, default `/etc/pipelette/pipelette.yaml`):
  the process itself: where its state lives, logging, the admin UI and its
  password. pipelette only reads it, so comments survive. Parsing is
  strict: an unknown field is an error.
- **The state database** (`<state_dir>/pipelette.db`, SQLite): the
  **servers** (listeners) and **accounts**. They are changed in the admin
  UI (or its API) and take effect at once, without a restart. A new
  database starts with the classic set of servers (SSH on 22 and 2222,
  telnet on 23 and 2323, raw TCP on 5000 to 5002, the small services on 7,
  9, 13, 19 and 37) and a `guest` account without a password on each SSH,
  telnet and raw server (test menu); `raw-menu` and `raw-echo`, login
  off, run as theirs.

Check both without starting anything:

```sh
pipelette check-config -config pipelette.yaml
```

It validates the file and, when the database exists, builds every stored
server, so a wrong option of a protocol, transport or backend is reported.

## pipelette.yaml

`pipelette.example.yaml` shows every field with its default.

| Field | Meaning |
|---|---|
| `state_dir` | database, SSH host keys, certificates; default `/var/lib/pipelette`. `-state` overrides it |
| `log.level` | `debug`, `info` (default), `warn`, `error`. `debug` logs every resize, telnet option and SSH request |
| `log.format` | `text` (default) or `json` |
| `log.file` | file to append to; standard error if absent |
| `admin.listen` | `host:port` of the admin UI; empty (default): no admin UI |
| `admin.password` | the admin password as a stored hash, never in clear: `read -rs p; printf '%s\n' "$p" \| pipelette hash-password`. Required with `admin.listen` |
| `admin.session_hours` | a sign-in ends after this long without use; default 8 |
| `admin.secure_cookie` | mark the sign-in cookie Secure, so browsers send it over HTTPS only; turn on behind an HTTPS reverse proxy; default off (the UI over plain HTTP on 127.0.0.1) |
| `files.quota_bytes` | bytes one session (one SSH connection) may upload into the in-memory files; default 64 MiB. A write past the end is charged for the gap it fills, and a write to a shared or generated file for the copy it makes; a tree with a quota also creates at most 16384 files and directories |

The admin UI is plain HTTP: keep `admin.listen` on a management address
(`127.0.0.1` and an SSH tunnel, or the DEV network). Whoever signs in can
open servers and create accounts. Five wrong passwords from one address
block it for a quarter of an hour.

## Accounts

Accounts exist only in pipelette's database; pipelette never looks at the
host's accounts. **Each server has its own accounts**, made and changed on
its page in the admin UI; removing a server removes them. The same name on
two servers is two accounts. Servers whose protocol has no logins (the small services) have none. A
protocol says which methods its accounts take (`auth` in its catalog
entry: SSH passwords and keys, the others passwords) and what its
accounts are (`account`: the name's form, the password's wording, keys).

An account is a name and an optional password. **Without a password it
logs on without one**: anyone who knows the name. Telnet and raw ask no
`Password:`, NS/VT's HELLO no user password, SSH nothing ("none"), FTP
answers USER with 230; a password sent anyway is accepted. An account
with SSH keys and no password logs on only with a key.

| Field | Meaning |
|---|---|
| name | login name, unique on its server (on NS/VT an MPE user, stored upper case) |
| password | optional; typed in clear in the UI, stored as a PBKDF2-SHA256 hash; can be removed |
| SSH keys | public keys, one `authorized_keys` line each; added and removed one by one; SSH servers only |
| backend, backend options | where the account lands after login, unless the server forces a backend; default `shell` |
| term | the TERM its sessions get when the client sends none; default the server's |
| charset | its sessions' character set; default the server's |

Changes apply to the next login; sessions already open go on. A
server that changes protocol keeps its accounts: each is checked against
the new protocol's form; one written otherwise there (an MPE user, upper
case) is renamed, one that does not fit (keys where keys do not sign in,
a protocol without accounts) is kept with a `problem` and cannot sign in
until it is fixed or removed.

## Servers

In the admin UI, **Servers**. Each has a type (the protocol) and its
settings, edited from its Overview, a dialog per part; saving restarts
that server alone, closing its open connections. A server whose binding
cannot be bound (in use, or a port
below 1024 without the capability) is kept, shown as failed with the
reason, and retried when it is saved again or at the next start. A
server with several bindings runs on those that open: partly running
(`partial`), the others' reasons shown.

| Field | API field | Meaning |
|---|---|---|
| Name | `name` | shown in logs; default `<proto>@<addr>` |
| Type | `proto` | the protocol: see below, or `pipelette list`. Another one may be given (Overview, Change protocol): its options start at their defaults, the terminal and backend adapt (below) |
| Bindings (port on interface) | `addrs` | every `host:port` it listens on, at once; an empty host (`:23`) listens on every address; no two may overlap |
| | `addr` | the first of `addrs`; sent alone, the one address |
| Enabled | `enabled` | a disabled server is kept but closed |
| Settings | `options` | the protocol's options (below) |
| Backend | `backend`, `backend_options` | forces a backend for everyone on this server; otherwise each account's own |
| Terminal type | `term` | TERM when the client sends none (raw TCP, SSH exec, a telnet client without TTYPE), unless the account sets its own; default `vt100` |
| Force it | `term_force` | every session gets `term`, whatever the client asks for; what it asked for shows as `requested_term` in the sessions list; default off |
| Character set | `charset` | what every session sends and reads: `utf-8` (default), `iso-8859-1` … `16`, `cp437`, `cp850`, `cp852`, `cp866`, `cp1250` … `cp1258`, `koi8-r`, `koi8-u`, `hp-roman8`, `dec-mcs`, `viscii`, `mac-roman`; any name or alias of the catalog (kind `charset`), stored as its id. The client's Remote character set must be the same |
| Connections at most (Server card, Connection, Advanced) | `max_conns` | this server's concurrent connections; more are closed at once and counted in `refused`. `0` (a new server's): no limit of its own. The global limit (below) always applies as well. A server saved before keeps its value (32 then) |
| Transport | `transport`, `transport_options` | `tcp` (default), `tls` |

**Changing a server's protocol** (`POST /api/listeners/{id}/protocol`,
or a `PUT` with another `proto`), decided in one place (control):

| Part | Becomes |
|---|---|
| `options` | the new protocol's defaults (a PUT's options other than the stored ones are taken as the new protocol's) |
| `term`, `term_force` | no emulation: `vt100`, not forced; after a protocol without one: the new one's starting type (`hp2392` on NS/VT); clients that never say (raw, NS/VT): the type chosen if one was (forced, or the old protocol's one type), else the starting type, never forced; clients that say after ones that did not: the old type as the fallback, not forced; telnet's IBM displays: the client's type |
| `backend`, `backend_options` | no emulation: none; after a protocol without one: none (the account's choice); otherwise kept |
| `transport`, `transport_options`, `addrs`, `max_conns`, `charset`, `name`, `enabled` | kept |
| accounts | kept; renamed where the new protocol writes the name otherwise, `problem` set (not loaded) where they do not fit |

What a request sets itself (another `term`, another `backend`) is taken:
only what is carried over is adapted.

**The global limit.** Settings, Limits: "Connections at most, all servers
together", default 256, 1 to 100000, in the state database (table
`settings`, key `max_conns`). Every connection counts, admin terminals
and both ends of a proxy's tunnel (the proxy's and the reached server's)
included. A connection over it, or over its server's own `max_conns`, is
refused at once, logged ("Refused a connection: too many at once", with
`limit` `all` or `server`) and counted in its server's `refused`; the
connection log says which. Changed, it applies at once: raised,
connections come in; lowered under what is open, nothing closes. API:
`GET`/`PUT /api/limits`.

The admin terminal always announces its TERM (xterm-256color unless another is chosen); on raw and NS/VT, which negotiate none, it replaces `term` unless `term_force` is set.

The forms in the UI are drawn from each extension's `options.json`
(`internal/**/res/options.json`); the tables below say the same.

### `ssh`

| Option | Default | Meaning |
|---|---|---|
| `algorithms` | `modern` | `modern`: secure algorithms only (no SHA-1 key exchange, no `ssh-rsa`). `legacy`: also every algorithm x/crypto/ssh calls insecure (diffie-hellman-group1/14-sha1, group-exchange-sha1, aes128-cbc, 3des-cbc, arcfour, hmac-sha1-96, ssh-rsa). `custom`: the lists in `custom` |
| `custom` | | `{ "kex": [...], "ciphers": [...], "macs": [...], "host_keys": [...] }`, names checked against what x/crypto/ssh implements |
| `host_key_types` | `["ed25519","ecdsa","rsa"]` | host keys served, generated at first start |
| `key_set` | `default` | host key directory `<state>/ssh/<key_set>/`; give a second listener another set to test "host key changed" |
| `banner` | | text shown before authentication |
| `server_version` | `SSH-2.0-pipelette_<version>` | identification string |
| `max_auth_tries` | 6 | |
| `keyboard_interactive` | true | offer keyboard-interactive (asks the password) |
| `extra_prompt` | | a second keyboard-interactive question, e.g. `"Verification code: "` (any answer) |
| `forwarding` | true | local and remote forwarding, served inside pipelette |
| `forward_ports` | `{"7":"echo","9":"discard","13":"daytime","19":"chargen","23":"telnet","37":"time"}` | which port a local forward may reach, and the built-in service behind it |
| `agent` | true | list the keys of a forwarded agent (never asks for a signature) |
| `sftp`, `scp` | true | file transfer on the in-memory files |
| `hostname` | `pipelette` | shell prompt name for SSH exec |

### `telnet`

| Option | Default | Meaning |
|---|---|---|
| `login` | true | ask a name, then its password if the account has one, checked against this server's accounts; `false`: nobody is asked anything |
| `account` | | with `login: false`, required: the account (one of this server's) every connection runs as, in its emulation unless the server forces one; it cannot be removed or renamed meanwhile |
| `banner` | | text sent before the login prompt |
| `offer` | echo, sga, send-location, terminal-type, naws, terminal-speed, x-display-location, new-environ, tn3270e | options proposed at connection (names or aliases: `pipelette list`); `[]` proposes nothing. Options not offered are still accepted when the client asks, if the option allows it |
| `ibm` | `auto` | what IBM terminals get: `auto`, a 3270 or 5250 terminal type gets its block mode, any other terminal the server's emulation; `3270` or `5250`, an IBM host of that family only: another terminal type is told which types to use and disconnected; `off`, no block mode (IBM types get the emulation like any terminal). The admin UI offers `3270` and `5250` as "IBM 3270 host" and "IBM 5250 host" in the New server protocol choice |
| `code_page` | `037` | the EBCDIC code page of the 3270 and 5250 text (fields shown and read back): 037, 273, 277, 278, 280, 284, 285, 297, 500, 871, 1047, 1140 to 1149 (`internal/ibm/ebcdic`; also accepted as `IBM-297`, `cp297`). The terminal must use the same one. IND$FILE CUT frames and the 5250 printer's SCS job stay in 037 |
| `ind_file` | `auto` | IND$FILE transfers for 3270 terminals: `auto` uses DFT (structured fields) when the terminal's query reply has a DDM reply, else CUT (frames through the 24x80 screen); `dft` or `cut` force that mode whatever the terminal says |
| `print_repeat_s` | 0 | a 5250 printer session (IBM-3812-1, IBM-5553-B01) gets a test job when it starts; this sends it again every so many seconds (0: once, at most 86400), to test how an emulator handles successive jobs (lp5250d opens a new spool file per job) |
| `linemode` | false | also offer LINEMODE (RFC 1184) and TOGGLE-FLOW-CONTROL, for clients' local line editing |
| `negotiation_timeout_ms` | 1000 | how long to wait for answers before the login prompt, so TERM and USER are known; 0 does not wait |

A 3270 terminal is served by the same listener: terminal type
`IBM-3278-n`, `IBM-3279-n` (models 2 to 5, `-E` for extended) or
`IBM-DYNAMIC` with BINARY and END-OF-RECORD (TN3270, RFC 1576), or the
TN3270E option (RFC 2355, offered by default: NVT clients refuse it).
It gets a 3270 sign-on panel checked against the same accounts (or none
with `login: false`), then a menu of test panels. A TN3270E `IBM-3287-1`
printer gets a test page. Device types other than those are rejected
with INV-DEVICE-TYPE; LU names (`CONNECT`) are taken as asked, else
`PIPEnnnn` is given.

A 5250 terminal is served the same way (RFC 1205): terminal type
`IBM-5555-C01`, `IBM-3477-FC` (27x132), `IBM-3179-2`... with BINARY and
END-OF-RECORD. It gets a 5250 sign-on display (USER from NEW-ENVIRON
filled in; IBM's automatic sign-on is not done), then a menu of test
displays; the RFC 4777 variables (DEVNAME, KBDTYPE, CODEPAGE...) are
shown.

### `raw`

| Option | Default | Meaning |
|---|---|---|
| `login` | true | ask a name, then its password if the account has one, checked against this server's accounts; `false`: nobody is asked anything |
| `account` | | with `login: false`, required: the account (one of this server's) every connection runs as, in its emulation unless the server forces one; it cannot be removed or renamed meanwhile |
| `echo` | false | the server echoes (raw clients usually echo themselves) |
| `banner` | | text sent first |

### `hpvt`

HP NS/VT host (HP 3000 Network Services Virtual Terminal), as TTerm's
"HP VT" connection and freevt3k speak it. Usual port 1570; TTerm falls
back to 1537 ("message mode"), same protocol: add a second server there
if wanted. TERM is not negotiated: set the server's `term` (the new
server dialog picks hp2392). Input is one key per read, echoed by the
server.

Its accounts are MPE users of the account PIPELINE: the name is the
user (1-8 letters and digits, a letter first, stored upper case: `test`
is `TEST`), the password, optional, the user password. There are no other accounts,
no account or group passwords, and the home group is PUB.

| Option | Default | Meaning |
|---|---|---|
| `login` | true | MPE's logon, whatever the emulation: `MPE XL:`, `HELLO user.PIPELINE`, the user password (echo off) when the account has one; another account is CIERR 1437; three failed HELLOs end the session (Terminate reason 6) |
| `account` | | with `login: false`, required: the account (an MPE user of PIPELINE, one of this server's) every connection runs as; it cannot be removed or renamed meanwhile |
| `echo` | server | `server`: the terminal's local echo is off and pipelette echoes; `client`: the terminal echoes each key itself (the shell's editor still redraws its line) |
| `break` | true | enable the terminal's Break (and ^Y on TTerm): an interrupt, like ^C; off: the terminal sends nothing for Break |

### `ftp`

FTP (RFC 959, RFC 3659) on the session's own copy of the in-memory files.
Data connections are passive only (PASV, EPSV); PORT and EPRT are refused.
Not FTPS.

| Option | Default | Meaning |
|---|---|---|
| `anonymous` | false | `USER anonymous` (or `ftp`) signs in with any password as `anonymous`, no account needed; `false`: `anonymous` is an ordinary account name |
| `passive_ports` | | ports PASV and EPSV listen on, as `first-last` (`40000-40100`) or one port; empty: any free port |
| `passive_address` | | IPv4 address the PASV reply announces (pipelette behind NAT); empty: the address the client connected to. EPSV sends only a port |
| `idle_seconds` | 900 | a signed-in client that sends nothing for this long outside a transfer gets 421 and is disconnected; 0: never |

### `socks`, `httpconnect`

Proxies to pipelette's own servers (TTerm's and PuTTY's proxy settings):
SOCKS4, SOCKS4A and SOCKS5 on one port, or HTTP `CONNECT`. The port asked
for picks the running server listening on it; the host is logged and
otherwise ignored. Nothing else is reachable: no open proxy, no outgoing
connection. A proxy cannot reach itself.

A proxy's Overview in the admin UI lists the servers it reaches and the client setting; its Connections name the server each tunnel reached.

| Option | Default | Meaning |
|---|---|---|
| `auth` | `none` | `none` ("Anyone" in the admin UI): clients go through without a name; a name and password sent anyway are logged, not checked. `password` ("Accounts of this server"): a SOCKS5 user name and password (RFC 1929) or HTTP Basic `Proxy-Authorization`, checked against this server's accounts (one without a password takes any, empty included); an HTTP client without them is answered 407. SOCKS4 has no password: it then gets through only when its user id names an account without one |

### `echo`, `discard`, `chargen`, `daytime`, `time`

No options. RFC 862, 863, 864, 867 and 868 over TCP.

## Backends

### `shell` (default)

| Option | Default | Meaning |
|---|---|---|
| `motd` | the built-in welcome | text shown at start |
| `hostname` | `pipelette` | prompt name |

### `menu`

| Option | Default | Meaning |
|---|---|---|
| `fallback_term` | `vt100` | terminal type used when the session's TERM is unknown |
| `identify_timeout_ms` | 1500 | how long to wait for the terminal's identification reply |
| `esc_timeout_ms` | 50 | how long a lone ESC waits for the rest of a sequence |

### `mpe`

An HP 3000 MPE/iX command interpreter, with no options. On NS/VT the
protocol runs MPE's logon and the session starts logged on as
USER.PIPELINE,PUB; elsewhere the protocol's own sign-in applies, and the
identity is the account's name upper case if it is an MPE user name,
otherwise the user its letters and digits make, of the account PIPELINE,
group PUB. Then the `:` prompt,
SHOWME, SHOWJOB, LISTF, PRINT, SETVAR/SHOWVAR/DELETEVAR, ECHO, HELP, BYE,
errors as `(CIERR nnn)`, Break with RESUME/ABORT, and the test programs
`RUN TESTCC` (carriage control) and `RUN TESTREAD` (timed, echo-off,
binary, terminator and count reads). On NS/VT the reads are the
terminal's own (record mode); elsewhere the server emulates them.

The home group is the session's root directory; the other groups are
the top-level directories; files are named FILE.GROUP.ACCOUNT.

### `progress`

A Progress OpenEdge-style character application (French): menu, lot and
order entry forms, stock browse, alert boxes, message area, key-function
inspector and table, character set page. Keys are the key functions of
the PROTERMCAP entry for the terminal type (xterm for xterm and PuTTY's
types, vt220, vt100/vt102, linux); the stty intr, quit and eof
characters are STOP, ABORT and UNIX-END.

| Option | Default | Meaning |
|---|---|---|
| `fallback_term` | `vt220` | terminal type used when the session's TERM is unknown; its PROTERMCAP entry gives the keys |
| `key_table` | `auto` | PROTERMCAP entry for the key functions: `auto` (by terminal type), `xterm`, `vt220`, `vt100`, `linux` |
| `line_drawing` | `line-drawing` | frames: the terminal's alternate character set (ASCII when it has none), `ascii`, or `unicode` box characters |
| `numeric_format` | `european` | `european` (1.234,56, Progress's -E) or `american` |
| `date_format` | `dmy` | date order (-d): `dmy` or `mdy` |
| `esc_timeout_ms` | 50 | how long a lone ESC waits for the rest of a sequence before it counts as the ESC key prefix |

### `forms`

The forms test application (sign-on panel, menu, fields, colours, keys,
terminal, screen). On an `hp2392` terminal type it runs in HP block mode
(format mode, f1–f8 labelled, Enter sends the fields), natively on
NS/VT and with the DC1/DC2/DC1 handshake elsewhere, falling back to
character mode if the terminal refuses; otherwise in character mode. On
protocols without their own authentication the sign-on panel is the
logon. 3270 and 5250 terminals get the same application in
their own data streams, whatever the server's landing. Keys the
terminal lacks: ESC then 1..9 0 - = for PF1..PF12, Ctrl-F then two
digits for PF1..PF24, Ctrl-P then 1 2 3 for PA1..PA3, Ctrl-L for Clear;
PF3 or PF12 leaves a panel.

| Option | Default | Meaning |
|---|---|---|
| `fallback_term` | `vt100` | terminal type used when the session's TERM is unknown |
| `esc_timeout_ms` | 50 | how long a lone ESC waits for the rest of a sequence (ESC then a digit is a PF key) |

### `echo`

| Option | Default | Meaning |
|---|---|---|
| `hex` | false | show a hex dump of each read instead of echoing (three ^D quit) |

### `tcp` transport

| Option | Default | Meaning |
|---|---|---|
| `keepalive` | 0 | TCP keep-alive period in seconds; 0 keeps Go's default (15 s), negative turns keep-alives off |

### `tls` transport

TCP, then a TLS handshake, then the protocol: telnet over TLS (`telnets`,
TTerm's "SSL" security) is `"proto": "telnet", "transport": "tls"`. Chosen
when the server is created; kept when it changes protocol (every protocol
runs on it).

| Option | Default | Meaning |
|---|---|---|
| `min_version` | `1.0` | oldest TLS version accepted: `1.0`, `1.1`, `1.2`, `1.3` (TTerm offers SSL 3.0 and TLS 1.0 by default; SSL 3.0 is not served, Go dropped it) |
| `max_version` | `1.3` | newest TLS version offered |
| `ciphers` | `legacy` | `legacy`: every suite Go has, the insecure ones old clients need included (RSA key exchange, CBC, 3DES); `modern`: Go's defaults |
| `cert_set` | `default` | the self-signed RSA certificate kept in `<state_dir>/tls/<set>/` (`cert.pem`, `key.pem`), made at first use; replace the files to serve another |
| `keepalive` | 0 | as `tcp`'s |

## Admin API

The UI is a client of a JSON API under `/api/`, usable with `curl`
(`scripts/interop.sh` does). Sign in with `POST /api/login`
`{"password": "..."}`, keep the `pipelette_session` cookie, and send
`Content-Type: application/json` with every body. Errors are
`{"error": {"type", "message"}}` with the matching status (400 invalid
settings, 404, 409 name already used, 401, 429).

| Call | |
|---|---|
| `GET /api/session`, `POST /api/login`, `POST /api/logout` | sign in and out |
| `GET /api`, `GET /api/openapi.json` | the API described (OpenAPI 3.1), without signing in; `GET /llms.txt` a short guide for agents |
| `GET /api/overview` | counts by state, open connections, live sessions, version; `process`: memory resident and its limit (GOMEMLIMIT or cgroup), Go heap, goroutines, collections, CPUs, Go version, free disk of the state directory |
| `GET /api/catalog` | every extension with its specifications and option descriptions; a backend's `landing` (`title`, `phrase`, `group`, `emulates`, `device`, `logon`, `terms`), the backend kind's `groups`, a protocol's `native` devices, a protocol's `account` when it has accounts (`name`: label, help, example; `password`: label, help, `none`; `keys` where keys sign in; `logon`); the terminal kind's `families`, and each terminal type's `family`, `aliases` and `features`; a protocol's `server` (`title`, `group` from the kind's `server_groups`, usual `port`, `emulation`, `reports_term`, starting `term`) |
| `GET`, `POST /api/listeners`; `GET`, `PUT`, `DELETE /api/listeners/{id}`; `PUT /api/listeners/{id}/enabled` | servers, with their state, error, bound address and connection counts |
| `POST /api/listeners/{id}/protocol[?dry_run=1]` | another protocol, `{"proto":"ssh"}`, the rest adapted (Servers, "Changing a server's protocol"); with `dry_run`, only what it would do: `server`, `changes`, `accounts` that are renamed or would not fit. A `PUT` with another `proto` applies the same rules |
| `GET`, `POST /api/listeners/{id}/accounts` | a server's accounts; create one (the password hash is never returned) |
| `GET /api/accounts`; `GET`, `PUT`, `DELETE /api/accounts/{id}` | every account (with its `listener_id`); one account |
| `PUT /api/extensions/{kind}/{name}` `{"on": bool}` | turn an extension on or off (Settings); answers the catalog, whose kinds list `off` |
| `GET /api/limits`, `PUT /api/limits` `{"max_conns": n}` | the global limit (Settings, Limits): `{max_conns, conns}`, the connections at most of every server together (1 to 100000, default 256) and those open now; set, it applies at once (400 outside the range). `GET /api/overview` has `max_conns` too |
| `GET /api/connections[?listener=&limit=]`, `GET /api/listeners/{id}/connections` | the connection log: open connections, then the latest ended (500 per server kept) |
| `GET /api/requests[?limit=]` | the admin API's log: every call with a token, every change signed in (latest 1000) |
| `GET /api/tokens`, `POST /api/tokens` `{name, scope}`, `DELETE /api/tokens/{id}` | API tokens (signed in only); the secret is in the POST's answer, once |
| `GET /api/interfaces` | the machine's network interfaces and their addresses, for the server editor's interface choice |
| (any `{id}`) | a server or account is named by its UUID (`uid`) or its number |
| `POST /api/listeners/{id}/terminals` | open a terminal session on a running server, made inside the process: `{"account": id or UID, "backend", "backend_options", "term", "cols", "rows"}`, all optional (`backend`: its emulation instead of the account's choice; `term`: the TERM it announces, default xterm-256color); with `account` (one of the server's), signed in already (see the admin terminal in DECISIONS.md); 409 when the server is off or full (its own limit or the global one, the message says which), or 32 sessions are open |
| `GET /api/listeners/{id}/terminals`, `GET /api/terminals` | a server's open admin terminals, or all; an ended one is gone |
| `GET /api/listeners/{id}/sessions` | every live session on a running server, clients' and admin terminals' (`terminal`: its id) |
| `GET /api/sessions/{sid}`, `DELETE /api/sessions/{sid}` | one live session; close it (the client is disconnected) |
| `GET /api/sessions/{sid}/watch` | WebSocket, read only: what the session showed its client lately (64 KiB), then what it shows |
| `GET /api/logs`, `GET /api/listeners/{id}/logs` | the latest log records (5000 kept, debug included, across restarts in the state database), newest first; `?level=debug\|info\|warn\|error`, `?q=` text, `?limit=` (500), `?after=` a `seq` |
| `GET /api/terminals/{tid}` | one session: server, account, started, ended and why, tabs attached, size |
| `DELETE /api/terminals/{tid}` | close an admin terminal |
| `GET /api/terminals/{tid}/attach` | WebSocket: the session's last 256 KiB of output, then its output; text frames `{"t":"d","d":…}` type, `{"t":"r","cols","rows"}` resize |
| `PUT /api/accounts/{id}/password` | `{"password": "..."}`, `""` removes it |
| `POST /api/accounts/{id}/keys`, `DELETE /api/accounts/{id}/keys/{key}` | `{"line": "ssh-ed25519 AAAA... me@pc"}` |

## Command line

```text
pipelette run          [-config FILE] [-state DIR]   serve
pipelette check-config [-config FILE] [-state DIR]   validate the file and the database
pipelette list                                       extensions and specifications
pipelette hash-password                              read a password on stdin, print its hash
pipelette version
```

The service needs to write in the state directory and nowhere else.

## API tokens

Agents and scripts call the same API as the UI with
`Authorization: Bearer plt_…` instead of signing in. Create tokens in
Settings → API keys. Scope `read` only reads (GET); `full` changes
everything the UI changes, except tokens.

```sh
curl -H "Authorization: Bearer plt_…" https://pipelette.example/api/listeners
```

From the command line, as the user that owns the state database (as
ozone's `ozone token`); a token works at once, pipelette running or not:

```sh
su -s /bin/sh pipelette -c 'pipelette token add my-agent -scope full'   # prints the secret, once
su -s /bin/sh pipelette -c 'pipelette token list'
su -s /bin/sh pipelette -c 'pipelette token remove my-agent'
```
