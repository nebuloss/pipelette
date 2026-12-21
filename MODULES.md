# pipelette: Go packages and the specifications they implement

Companion to [PLAN.md](PLAN.md). Status: **approved 2026-12-11**; deviations
in [DECISIONS.md](DECISIONS.md).

## Rules

1. **No home-made cryptography.** pipelette never implements a
   cryptographic primitive (cipher, hash, MAC, key exchange, signature,
   KDF, big-number public-key operation) **nor a protocol's cryptographic
   layer** (SSH key exchange, key derivation, packet encryption). It only
   calls official implementations:
   - the Go standard library, whose core crypto is the **Go Cryptographic
     Module**, FIPS 140-3 validated (v1.0.0 in Go 1.24, CMVP #5247) and
     audited by Trail of Bits in 2025 (ECDH, ML-KEM, ECDSA, RSA, Ed25519,
     AES-GCM/CBC/CTR, SHA-1/2/3, HKDF, PBKDF2, HMAC, CSPRNG);
   - `crypto/tls` and `crypto/x509` (official, outside that audit);
   - **`golang.org/x/crypto/ssh`**, the Go team's SSH implementation,
     maintained under the Go security policy, for the whole SSH-2
     cryptographic layer.
2. **Dependencies: the Go team's modules only.** `go.mod` requires
   `golang.org/x/crypto` (and `golang.org/x/sys`, which it pulls in).
   Nothing else.
3. **Everything is emulated; nothing reaches the host.** No shell, no
   PTY, no Unix accounts, no real file system, no outgoing connections.
   Every protocol ends in pipelette's own emulated terminal, shell and
   in-memory files. pipelette runs as an unprivileged user and only needs
   `CAP_NET_BIND_SERVICE`. A leaked test password or a client exploit
   gives access to nothing. Side effect: no OS-specific code, so it also
   runs on Windows and macOS.
3. **Every protocol package implements its RFC, not "whatever PuTTY
   sends".** Each package has a `doc.go` that names the documents it
   implements, and a `CONFORMANCE.md` table: one row per MUST / SHOULD of the
   RFC, with the status (done, refused on purpose, delegated to
   `x/crypto/ssh`, not applicable) and the test that proves it.
4. **Where no RFC exists**, the package names the reference it follows
   instead (an IETF draft, the OpenSSH `PROTOCOL*` files, the DEC manuals)
   and says so in `doc.go`.
5. **Wire code and policy are separate.** A protocol package parses and
   produces bytes and reports events; what to accept (algorithms, options,
   users) comes from the configuration. That is what lets one listener be
   "modern" and another "legacy" with the same code.
6. **Everything negotiable is logged** through `log/slog`, with an event
   name per RFC concept (`telnet.will`, `ssh.kexinit`, `rlogin.winch`...).
   The menu backend reads the same events to show them to the user.
7. **Tests come from the specifications first**: examples printed in the
   RFCs, then golden transcripts, then interop with real clients.

## Layout

```
pipelette/
  go.mod                         module pipelette, go 1.24, requires golang.org/x/crypto (+ x/sys)
  cmd/pipelette/                 main: run, list, check-config, hash-password
  internal/
    plugin/                      the registries and the interfaces every extension implements
    plugins/all.go               one blank import per built-in extension (the only file to edit to add one)
    config/                      JSON config, version, generic validation; plugin sections stay raw JSON
    server/                      starts listeners from the config, limits, graceful stop
    session/                     the protocol-independent session (see below)
    form/                        the form terminal device: panels, keys, the binding (form.Open)
      ibm3270/  ibm5250/         the 3270 and 5250 displays on a record channel (data streams, IND$FILE)
      hpblock/  charmode/        HP block mode; character-mode forms on any stream
charset/                     character sets: mapping tables in res/, encode, decode, names
    secret/                      password hashes (stdlib crypto/pbkdf2), constant-time compare
    ldisc/                       emulated line discipline (what the kernel tty would do), see below
    vfs/                         in-memory file system for SFTP, SCP and the emulated shell
    linespeed/                   baud-rate shaping writer/reader (serial simulation)
    transport/
      tcp/                       TCP listener
      tls/                       TLS wrapper over any stream transport (crypto/tls, self-signed cert via crypto/x509)
      unix/                      Unix socket (local tests)
    proto/
      raw/                       raw TCP
      smallsvc/                  echo, discard, chargen, daytime, time
      telnet/                    telnet core, Q method, option registry
      telnet/opts/               one package-level file per telnet option, each self-registering
      telnet/tn3270/  telnet/tn5250/  3270 and 5250 block modes, the wire: negotiation, TN3270E, RFC 4777, printers
      rlogin/                    rlogin
      rsh/                       rsh and rexec (non-interactive)
      supdup/                    SUPDUP
      websocket/                 WebSocket + a terminal subprotocol
      socks/                     SOCKS4/4a/5 proxy (to test client proxy settings)
      httpconnect/               HTTP CONNECT proxy (same purpose)
      ssh/                       SSH-2 on x/crypto/ssh
        kexlog/                  read-only parser of the clear-text version line and KEXINIT (logging only)
        auth/                    RFC 4252 / 4256 policy: password, publickey, keyboard-interactive, banner
        conn/                    RFC 4254 channel and request dispatch, handlers registered by name
        sftp/                    SFTP subsystem (filexfer v3), registered as subsystem "sftp"
        scp/                     scp/rcp, registered as exec handler "scp"
    term/
      vtparse/                   the DEC ANSI input/output parser state machine (shared by profiles)
      screen/                    abstract screen operations (the model test screens are written in)
      canvas/                    a screen kept in memory, sent to the terminal as differences (full-screen applications)
      vtscreen/                  a small ECMA-48 terminal for tests: checks read the screen, not the bytes
      profile/                   one package per terminal type, each self-registering
        ansi/  vt52/  vt100/  vt220/  xterm/  supdup/
    backend/
      menu/                      built-in test menu; lists the registered test screens
      shell/                     emulated shell: prompt and built-in commands, also serves SSH exec
      echo/                      echo, with optional hex dump of received bytes
      replay/                    plays recorded sessions (script -T timing, asciinema v2) at their original speed
    screens/                     test screens, one file each, self-registering with their required capabilities
    plugintest/                  conformance kits every protocol, profile and screen must pass
  docs/
    EXTENDING.md                 how to add a transport, protocol, telnet option, SSH handler, terminal profile, backend, screen
    templates/CONFORMANCE.md     the per-spec checklist template
  testdata/                      golden transcripts, replay files
  scripts/remote.sh              build + vet + test on dev-build
```

`internal/` everywhere: nothing here is a public library, so APIs can
change freely.

## Extensibility

pipelette will keep growing: more old protocols, and above all more
**terminal types**. Two different things are both called "protocols" in
day-to-day speech, and the design keeps them on separate axes:

- **Connection protocols** carry bytes between client and server: telnet,
  SSH, rlogin, SUPDUP... Later maybe X.29 PAD over XOT (RFC 1613), DEC LAT
  or CTERM, TN3270.
- **Terminal types** define what the bytes *mean* on screen and on the
  keyboard: VT52, VT100, VT220, VT320/420, ANSI/SCO, xterm, Wyse 50/60,
  ADM-3A, TeleVideo 925, HP 262x, IBM 3151, Tektronix 4014, the ITS
  terminal that SUPDUP speaks... The terminal *emulator* (PuTTY) plays one
  of them; pipelette has to talk to it correctly and test it.

Any terminal type works over any connection protocol: VT220 over telnet,
over SSH, over a simulated 9600 baud serial line.

### Layers

```
transport      tcp | tls | unix | (later: udp, ethernet for LAT)
   |              opens byte streams or datagrams
protocol       raw | telnet | ssh | rlogin | supdup | ... 
   |              handshake, negotiation, auth; produces a Session
session        Data, Resize, Term, Speed, Env, Break, Close
   |
terminal       profile chosen from TERM (or config, or detection):
profile           encodes screen operations, decodes keys and reports
   |
backend        menu (test screens) | shell (emulated) | echo | replay
```

Each layer only knows the interface of the next one. Telnet over TLS is not
a protocol of its own: it is `"transport": "tls"` under the telnet protocol,
and the same applies to any future protocol.

### Extension points

Everything is a registry in `internal/plugin`. Built-in extensions register
themselves in `init()`, and `internal/plugins/all.go` lists them with blank
imports, the `database/sql` driver pattern. No Go `plugin` (`.so`)
loading: it is fragile across builds and not needed, since all extensions
live in this repository.

| Registry | Key | Interface (sketch) | Examples |
|---|---|---|---|
| Transports | name | `Listen(ctx, opts json.RawMessage) (net.Listener, error)` | tcp, tls, unix |
| Protocols | name | `NewListener(opts json.RawMessage, env Env) (Handler, error)`; `Handler.Serve(ctx, net.Conn)` | telnet, ssh, rlogin |
| Telnet options | option code | `Option{Code, Name, Spec, OnWill/OnDo/OnSB...}` | NAWS (31), TTYPE (24), COM-PORT (44) |
| SSH channel types, requests, subsystems, exec commands | name | `func(ctx, *Channel, payload []byte) error` | `pty-req`, `break`, subsystem `sftp`, exec `scp` |
| Terminal profiles | TERM names + aliases | `Profile` (below) | vt100, vt220, wyse50 |
| Backends | name | `Run(ctx, session.Session, term.Profile) error` | menu, shell, echo |
| Test screens | id | `Screen{ID, Title, Requires Caps, Draw(screen.Writer)}` | colour bars, DEC line drawing, double height |

Every registration carries **metadata**: name, one-line description, the
specifications it implements (`[]Spec{ID: "RFC 1073", Title, URL}`), its
maturity (`experimental`, `stable`) and the JSON schema of its options.
`pipelette list` prints all registries from that metadata, and the docs
table is generated from it, so documentation cannot drift.

Configuration stays generic: the core reads `proto`, `transport`, `addrs`
(one or more addresses; `addr` the first),
`backend`, `term` and passes the listener's `options` object, untouched, to
the extension that owns it. An unknown name fails at start with the list
of registered ones. The file carries `"version": 1` so the format can
evolve.

```json
{ "proto": "telnet", "transport": "tls", "addr": ":992",
  "term": { "default": "vt220", "detect": true },
  "options": { "offer": ["BINARY", "NAWS", "TTYPE", "NEW-ENVIRON"], "linemode": false } }
```

### Terminal profiles

```go
type Profile interface {
    Info() Info                   // names ("vt220", "vt200"), spec documents, maturity
    Caps() Caps                   // columns, colours, 7/8-bit controls, charsets, DEC features...
    NewEncoder(w io.Writer) screen.Writer   // abstract screen ops -> this terminal's bytes
    NewDecoder() Decoder          // client bytes -> keys, mouse, reports
    Identity() Identity           // expected DA1/DA2/ENQ answerback, for detection and tests
}
```

- **Test screens never write escape sequences.** They are written once
  against `screen.Writer` (move, clear, attributes, colour, charset,
  scroll region, double width...). Each profile renders them in its own
  language, or reports the operation as unsupported, and the menu shows
  which screens a profile can't display. So a new terminal type gets every
  existing test for free, and a new test runs on every terminal type.
- **Selection**: the TERM the client sent (telnet TTYPE, SSH pty-req,
  rlogin header, SUPDUP), else the listener's default; with `"detect":
  true`, pipelette also sends DA1/DA2/ENQ and compares the answer with
  each profile's `Identity`, then logs when the client's claim and its
  behaviour differ, a common emulator bug.
- **Shared machinery**: `term/vtparse` (the DEC state machine) serves all
  ECMA-48 style profiles; non-ANSI terminals (VT52, Wyse, ADM-3A,
  SUPDUP %TD codes) implement their own small encoder/decoder. The SUPDUP
  protocol package uses the `supdup` profile instead of having its own
  translation.
- All backends render through the profile. The `replay` backend plays
  bytes recorded from a real program as they are, and is tagged with the
  TERM it was recorded for.

### Adding something: the contract

`docs/EXTENDING.md` describes it step by step; in short, a new extension is
**one new package, one line in `plugins/all.go`, nothing else in the core**:

1. implement the interface and register it in `init()` with its metadata;
2. copy `docs/templates/CONFORMANCE.md` and fill one row per MUST /
   SHOULD of its specification (for a terminal: per control function of
   the manual);
3. pass the shared kit in `internal/plugintest`:
   - protocols: connect, authenticate, a session is created, data both
     ways, resize/term/speed reach the session if the protocol carries
     them, clean close, fuzz target over its parser;
   - terminal profiles: every `screen.Writer` operation either encodes or
     reports "unsupported", decode(encode(key)) round trips, `Identity`
     answers recognised;
   - screens: draw without error on every registered profile;
4. add an example to `pipelette.example.json`.

If an extension needs a change in the core interfaces, that is a design
change, done in its own commit with every existing extension updated.

### Design decisions that keep future protocols possible

- **Transports aren't TCP-only**: the transport interface can also produce
  datagram sessions, and a raw-Ethernet transport (needed for DEC LAT)
  would use `AF_PACKET`, which requires `CAP_NET_RAW`; that works inside
  the unprivileged CT's own network namespace.
- **Session is not byte-only**: block-mode terminals (TN3270, 5250) don't
  stream characters. The telnet core has a record mode and block modes
  (`proto/telnet/records.go`): a block mode takes the connection over
  after negotiation and gives the session a record channel
  (`termio.Channel`); the backend runs as on any session, on the form
  terminal `form.Open` binds to the channel (`form/ibm3270`,
  `form/ibm5250`; docs/ARCHITECTURE.md, "Terminal types and device
  binding").
- **Line discipline is a component**: `linespeed` (baud, parity, latency)
  and a future X.3 PAD parameter set sit between protocol and session and
  can be enabled on any listener.

## Shared packages

### `session`

The contract between protocols and backends. A protocol package creates a
`Session` and feeds it:

| Event | Sent by |
|---|---|
| `Data([]byte)` | every protocol |
| `Resize(cols, rows, xpix, ypix)` | telnet NAWS, SSH window-change, rlogin cookie, SUPDUP TTYOPT, WebSocket |
| `Term(name)` | telnet TTYPE, SSH pty-req, rlogin header, SUPDUP, configured default for raw |
| `Speed(tx, rx)` | telnet TSPEED, RFC 2217 SET-BAUDRATE, rlogin header |
| `Env(name, value)` | telnet NEW-ENVIRON, SSH env request |
| `Break()`, `Signal(name)` | telnet BRK/IP, RFC 2217 SET-CONTROL, SSH break (RFC 4335) and signal |
| `Close(reason)` | everyone |

Backends see only `Session`; they never know which protocol carried it.

### `ldisc`: emulated line discipline

Without a kernel PTY, pipelette does what the tty driver would: echo,
canonical line editing, CR/LF conversion, special characters. It follows
the POSIX General Terminal Interface (IEEE Std 1003.1, chapter 11,
`termios`): `ECHO`, `ECHOE`, `ECHOK`, `ECHOCTL`, `ICANON`, `ISIG`,
`ICRNL`, `INLCR`, `IGNCR`, `ONLCR`, `OCRNL`, `IUTF8`, `IXON`, and the
characters `VINTR`, `VQUIT`, `VERASE`, `VKILL`, `VWERASE`, `VEOF`,
`VLNEXT`, `VREPRINT`, `VSTART`, `VSTOP`.

Each protocol sets it from what it negotiated:

| Protocol | Source of the settings |
|---|---|
| SSH | the encoded terminal modes of `pty-req` (RFC 4254 section 8, RFC 8160 `IUTF8`); no `pty-req` (`ssh -T`) means no echo, no conversion |
| Telnet | ECHO (RFC 857), BINARY (RFC 856), LINEMODE (RFC 1184) and its SLC table, NVT CR LF / CR NUL (RFC 854) |
| Rlogin | cooked / raw mode (RFC 1282 control bytes 0x10 / 0x20) |
| Raw, RFC 2217 | listener configuration |

This is a gain for testing: the settings the client sends are applied
and displayed (the menu's session screen shows the full mode table), where
a real PTY would hide them in the kernel. A classic case it makes visible:
the client's backspace key sending DEL while it announced `VERASE=^H`.

### Backends (all emulated)

| Backend | What it does |
|---|---|
| `menu` | full-screen test menu: session info (protocol, TERM, size, speed, negotiated options or SSH algorithms, `ldisc` modes), key inspector, all registered test screens |
| `shell` | an emulated prompt with built-in commands: `help`, `info`, `keys`, `colors`, `screens`, `menu`, `chargen`, `ls`, `cat`, `cd`, `pwd` (on `vfs`), `replay <name>`, `rforward`, `stty` (shows `ldisc`), `exit`. SSH `exec` runs the same commands. Commands are registered like any other extension |
| `echo` | echoes input; optional hex dump and decoded view (keys as the profile understands them) |
| `replay` | plays sessions recorded once from real programs (vim, htop, tmux, mc, vttest, a ZMODEM transfer...) with `script -T` or asciinema, at the recorded speed or scaled. Gives real-world output with nothing running. Recordings live in `testdata/recordings/`, each tagged with its TERM and size |

Things real programs provided and that come back as extensions later, never
as real programs: vttest's cases as test screens, ZMODEM / XMODEM / Kermit
as in-band transfer protocols on `vfs` (their specifications use CRCs, not
cryptography).

A sandboxed "real program" backend stays possible through the backend
interface, but is not planned.

### `term`: shared parts and the first profiles

- `term/vtparse`: the DEC ANSI parser state machine (Paul Williams' VT500
  model), used both to decode what the client sends (keys, function keys,
  mouse, replies to DA/DSR/DECRQSS) and, in tests, to check what encoders
  produce.
- `term/screen`: the abstract operations test screens are written in, and
  the `Caps` set profiles declare.
- First profiles, each with its reference document and its own
  `CONFORMANCE.md` (one row per control function):

| Profile | TERM names | Reference |
|---|---|---|
| `ansi` | ansi, ansi.sys | ECMA-48 5th edition (1991), ANSI X3.64 |
| `vt52` | vt52 | DEC VT52 manual, and the VT52 mode of the VT100 User Guide |
| `vt100` | vt100, vt102 | DEC VT100 User Guide (EK-VT100-UG), VT102 User Guide |
| `vt220` | vt220, vt200 | VT220 Programmer Reference Manual (EK-VT220-RM), DEC STD 070 |
| `xterm` | xterm, xterm-256color, putty, putty-256color | xterm *ctlseqs* (Thomas Dickey) |
| `supdup` | (set by the SUPDUP protocol) | RFC 734 %TD codes |

- Common references: ECMA-35 (code extension, charsets), ECMA-43, ISO/IEC
  10646 and Unicode UAX #11 (character widths).
- Candidates for later, already fitting the interface: vt320/vt420/vt520
  (DEC STD 070), linux console, SCO ANSI, Wyse 50/60, ADM-3A, TeleVideo 925,
  HP 262x, IBM 3151, Tektronix 4014 graphics, sixel and ReGIS as
  capabilities of the VT profiles.

### `linespeed`

Throttles output to a configured baud rate (bits per character from data
bits, parity, stop bits, as RFC 2217 sets them), optional latency and
jitter. Used by RFC 2217 listeners and any listener with `"baud"`.

## Protocols

### `proto/raw`

No RFC: bytes in, bytes out, no negotiation. TERM, size and speed come
from the listener configuration.

### `proto/smallsvc`

Small, old, very useful for terminal tests (chargen stresses wrapping and
scrolling, echo tests byte transparency).

| RFC | Service | Port |
|---|---|---|
| RFC 862 | Echo | 7 |
| RFC 863 | Discard | 9 |
| RFC 864 | Character Generator | 19 |
| RFC 867 | Daytime | 13 |
| RFC 868 | Time | 37 |

TCP only.

### `proto/telnet` and `proto/telnet/opts`

The core is RFC 854 (NVT, IAC commands, CR LF / CR NUL rules, urgent data
and Data Mark for SYNCH) plus RFC 855 (option subnegotiation). Option state
uses the **Q method of RFC 1143** so negotiation loops can't happen. Each
option is a file in `opts/` with its own state and log events.

| RFC | Option | Code | Server behaviour |
|---|---|---|---|
| RFC 856 | TRANSMIT-BINARY | 0 | accept both directions (needed for UTF-8 and ZMODEM) |
| RFC 857 | ECHO | 1 | WILL by default (server echoes) |
| RFC 858 | SUPPRESS-GO-AHEAD | 3 | WILL/DO by default |
| RFC 859 | STATUS | 5 | supported: answers SEND with the option state |
| RFC 860 | TIMING-MARK | 6 | supported |
| RFC 885 | END-OF-RECORD | 25 | supported, off by default |
| RFC 727 | LOGOUT | 18 | supported |
| RFC 1091 | TERMINAL-TYPE | 24 | requests the full list (cycles until the client repeats) |
| RFC 1073 | NAWS | 31 | supported |
| RFC 1079 | TERMINAL-SPEED | 32 | supported |
| RFC 1372 | TOGGLE-FLOW-CONTROL | 33 | supported |
| RFC 1184 | LINEMODE | 34 | supported (MODE, FORWARDMASK refused, SLC answered); off by default, on per listener to test clients' local editing |
| RFC 1096 | X-DISPLAY-LOCATION | 35 | logged only |
| RFC 1408 | ENVIRON (old) | 36 | logged, prefer 39 |
| RFC 1572 | NEW-ENVIRON | 39 | supported (USER, TERM, custom vars) |
| RFC 2217 | COM-PORT-OPTION | 44 | supported on listeners of type `rfc2217`: SET-BAUDRATE, SET-DATASIZE, SET-PARITY, SET-STOPSIZE, SET-CONTROL (flow control, BREAK, DTR/RTS), NOTIFY-LINESTATE, NOTIFY-MODEMSTATE, PURGE-DATA; drives `linespeed` |
| RFC 2941 | AUTHENTICATION | 37 | refused (DONT), logged |
| RFC 2946 | ENCRYPT | 38 | refused, logged |
| draft-altman-telnet-starttls | START_TLS | 46 | optional: in-band upgrade to TLS on the plain port (never became an RFC) |

Commands from RFC 854 handled: NOP, DM, BRK, IP, AO, AYT (answers
"[pipelette: yes]"), EC, EL, GA, SB/SE.

Login: the telnet listener prompts `login:` / `Password:` itself (with ECHO
toggled as real telnetd does) unless NEW-ENVIRON provided USER.

### `transport/tls`

TLS around any stream transport, so telnet over TLS is `"proto": "telnet",
"transport": "tls"` on port 992 (IANA `telnets`), and any later protocol
gets TLS the same way. TLS itself is `crypto/tls` (RFC 8446 for 1.3, RFC
5246 for 1.2); the certificate is self-signed and generated at first start
(`crypto/x509`, RFC 5280) unless files are configured.

### `proto/rlogin`

**RFC 1282** (BSD Rlogin):

- the four null-terminated strings: `\0`, client user, server user,
  `terminal/speed`; the server replies with a single `\0`;
- window size: the server sends TCP urgent data `0x80` to ask for size
  updates; the client then sends the 12-byte cookie `FF FF 73 73` + rows,
  cols, xpixel, ypixel; the parser removes cookies from the data stream;
- flow-control urgent bytes `0x10` / `0x20` (raw / cooked) and `0x02`
  (flush).

Urgent (out-of-band) data is not exposed by `net`: it is sent with
`syscall.Sendto(fd, b, syscall.MSG_OOB, nil)` on the connection's
`syscall.RawConn`. RFC 1282 also requires the client to bind a reserved
port and authenticates via `.rhosts`; pipelette logs the source port and
always falls back to a password prompt (the "rhosts" check is replaced by
the config file).

### `proto/rsh`

rsh (514) and rexec (512): no RFC; reference is the 4.4BSD `rshd(8)` and
`rexecd(8)` manuals. Non-interactive (one command, stderr channel), mostly
useful for completeness; low priority, after SUPDUP.

### `proto/supdup`

- **RFC 734** (SUPDUP Protocol): the initial block of 36-bit words sent by
  the client (TCTYP, TTYOPT, TCMXV, TCMXH, TTYROL, SMARTS, ISPEED, OSPEED,
  terminal name), the `%TD` display codes the server sends (%TDMOV, %TDCLR,
  %TDEOL, %TDILP...), the ITP escape (034) input encoding, and the logout / location
  messages. Screen output goes through the `supdup` terminal profile,
  so the menu and every test screen work over SUPDUP too.
- **RFC 746** (SUPDUP graphics extension): logged, not implemented.
- **RFC 736** (telnet SUPDUP option, code 21) and **RFC 749** (SUPDUP-OUTPUT,
  code 22): offered on the telnet listener only if cheap once the core is
  done.

PuTTY's own implementation (`otherbackends/supdup.c`) is used as a cross
check, not as the specification.

### `proto/websocket`

- **RFC 6455**: opening handshake (`Sec-WebSocket-Key` +
  `258EAFA5-E914-47DA-95CA-C5AB0DC85B11`, SHA-1, base64), framing, masking,
  fragmentation, ping/pong, close codes; on top of `net/http` with
  `http.Hijacker`. The RFC's examples (section 5.7) are unit tests.
- Subprotocol: `tty` of **ttyd** (first byte is the message type: input,
  resize JSON, ...), so existing web clients work; documented in `doc.go`
  because it has no RFC.
- The test page itself needs xterm.js; it is not bundled (no JavaScript in
  the repo). Clients bring their own.

### `kermit`

The Kermit protocol for the shell's `kermit` command: send and receive on
the session's files, in band (TTerm, C-Kermit, Kermit 95 transfer this way
over any connection).

| Spec | What |
|---|---|
| Kermit Protocol Manual, 6th ed. (da Cruz, 1987) | packets, Send-Init, block checks 1-3, prefixing, timeouts and retries |
| C-Kermit extensions | long packets, attribute packets; sliding windows declined (window 1) |

### `proto/hpvt`

HP NS/VT, the HP 3000's virtual terminal over TCP (TTerm's "HP VT",
freevt3k). No public specification: the message formats come from TTerm's
client, observed for interoperability, and freevt3k's source,
TTerm winning where they differ (CONFORMANCE.md lists each source).

### `proto/ftp`

FTP for emulators with a built-in FTP client (TTerm), on the session's copy
of the in-memory files. Passive data connections only: active mode would be
an outgoing connection.

| Spec | What |
|---|---|
| RFC 959, RFC 1123 4.1 | FTP, host requirements (PORT refused) |
| RFC 2389, RFC 2428, RFC 3659 | FEAT/OPTS, EPSV (EPRT refused), SIZE, MDTM, REST STREAM, MLST/MLSD |

### `proto/socks` and `proto/httpconnect`

PuTTY and most emulators can connect through a proxy, which is otherwise
hard to test. These listeners only relay to pipelette's own listeners (the
target is checked against the configuration; never an open proxy).

| Spec | What |
|---|---|
| RFC 1928 | SOCKS 5 (CONNECT only; BIND and UDP ASSOCIATE refused with the RFC's reply codes) |
| RFC 1929 | SOCKS 5 username/password authentication |
| SOCKS 4 and 4a (NEC protocol documents, no RFC) | CONNECT with optional hostname |
| RFC 9110 section 9.3.6 | HTTP CONNECT |
| RFC 9110 section 11 / RFC 7617 | `Proxy-Authorization: Basic` |

PuTTY's "Telnet" and "Local" proxy types need nothing from us: they are
proxies run by the client.

## SSH-2

### Split of responsibilities

The SSH-2 cryptographic layer is **`golang.org/x/crypto/ssh`**, unmodified:
version exchange, binary packet protocol, algorithm negotiation, key
exchange, key derivation, encryption, MAC, re-keying, host key signatures,
user signature verification, strict key exchange. pipelette writes what
sits above it, which contains no cryptography.

| RFC / document | Who implements it |
|---|---|
| RFC 4250 (numbers), RFC 4251 (architecture, data types) | x/crypto/ssh; pipelette reuses `ssh.Marshal` / `ssh.Unmarshal` for request payloads |
| RFC 4253 (transport) | x/crypto/ssh |
| RFC 4344 (CTR modes, re-key), RFC 4419 (DH group exchange), RFC 5656 (ECDH, ECDSA), RFC 6668 (HMAC-SHA2), RFC 8268 (more DH groups), RFC 8308 (ext-info), RFC 8332 (rsa-sha2), RFC 8709 (Ed25519), RFC 8731 (curve25519), draft-ietf-sshm-mlkem-hybrid-kex, OpenSSH strict kex | x/crypto/ssh; pipelette only chooses which names each listener offers |
| RFC 4252 (authentication) | x/crypto/ssh runs the protocol; `proto/ssh/auth` is the policy (callbacks) |
| RFC 4256 (keyboard-interactive) | same |
| RFC 4254 (connection) | x/crypto/ssh: channels, windows, flow control. `proto/ssh/conn`: every channel and global request below |
| RFC 4335 (break), RFC 8160 (IUTF8) | `proto/ssh/conn` |
| draft-ietf-secsh-filexfer-02 (SFTP v3) | `proto/ssh/sftp` |
| rcp protocol (no spec) | `proto/ssh/scp` |

Minimum x/crypto version **v0.39.0**: strict kex (v0.17.0), ML-KEM hybrid
(v0.38.0), and `AlgorithmsConnMetadata.Algorithms()` (v0.39.0), which
gives the negotiated kex, host key, cipher and MAC per direction for the
log and the menu. The exact tag is pinned in `go.mod` and checked with
`govulncheck` (run from the Go team's tool, not added to `go.mod`).

### `proto/ssh`: algorithm profiles

Built only from names x/crypto/ssh exports (`ssh.SupportedAlgorithms()`,
`ssh.InsecureAlgorithms()`):

| Profile | Offers |
|---|---|
| `modern` (default) | x/crypto's defaults: mlkem768x25519-sha256, curve25519-sha256, ecdh-sha2-nistp*, AES-GCM, chacha20-poly1305, AES-CTR, HMAC-SHA2 (+ETM), host keys ssh-ed25519, ecdsa, rsa-sha2-256/512 |
| `legacy` | everything x/crypto supports, including its "insecure" list: diffie-hellman-group1/14-sha1, group-exchange-sha1/sha256, aes-cbc, 3des-cbc, arcfour, hmac-sha1(-96), ssh-rsa (SHA-1), ssh-dss |
| `custom` | explicit lists in the config, validated against what x/crypto supports |

Not available because x/crypto/ssh does not implement them, and pipelette
will not: `sntrup761x25519-sha512`, `blowfish-cbc`, `hmac-md5`, `none`
cipher.

Host keys: generated at first start with `crypto/ed25519`,
`crypto/ecdsa`, `crypto/rsa`, stored with `ssh.MarshalPrivateKey`
(OpenSSH format, mode 600).

### `proto/ssh/kexlog`: what the client proposed

x/crypto/ssh reports what was *chosen*, not what the client *offered*. A
wrapper around `net.Conn` copies the first bytes of the connection and
parses, read-only, the client's identification string (RFC 4253 section
4.2) and its first `SSH_MSG_KEXINIT` (section 7.1), which travel in clear
text before any key exists. It logs the client's full algorithm lists and
never alters the stream. It is a parser, not a cryptographic component.

### `proto/ssh/auth`: RFC 4252 and RFC 4256 policy

Callbacks of `ssh.ServerConfig`: `PasswordCallback` (checked by
`internal/secret`), `PublicKeyCallback` (keys from the config in OpenSSH
`authorized_keys` format, parsed by `ssh.ParseAuthorizedKey`),
`KeyboardInteractiveCallback` (configurable multi-prompt dialogs, RFC 4256),
`BannerCallback` (section 5.4), `NoClientAuthCallback`, per user, for an account with neither a password nor keys (it also takes any password).
Unsupported methods (GSSAPI RFC 4462, hostbased) are simply not offered.

### `proto/ssh/conn`: RFC 4254 requests

x/crypto/ssh hands every channel open and request to pipelette.
Implemented here, with payloads decoded with `ssh.Unmarshal`. Nothing is
executed and no real connection is opened:

- `session` channel requests (section 6): `pty-req` (TERM, size and the
  encoded terminal modes of section 8, including `IUTF8` from RFC 8160,
  handed to `ldisc`; no kernel PTY is involved), `env`, `shell` (the
  emulated shell), `exec` (the same built-in commands, then
  `exit-status`), `subsystem` (`sftp`), `window-change`, `signal`,
  `xon-xoff`; replies `exit-status` / `exit-signal`;
- `break` (RFC 4335), mapped to `Session.Break`;
- `x11-req`: accepted and logged, no channel opened;
- `auth-agent-req@openssh.com`: optionally, pipelette opens the agent
  channel and asks for the **public** identities only (`ssh/agent` from
  x/crypto, the official implementation), to show that agent forwarding
  (Pageant) works. It never asks the agent to sign;
- `direct-tcpip` (local forwarding, section 7.2): connected **in-process**
  to pipelette's own listeners or to built-in endpoints (echo, chargen,
  daytime), never to the network. PuTTY tunnels can be tested without
  opening anything;
- `tcpip-forward` (remote forwarding, section 7.1): accepted on a virtual
  port; the emulated shell command `rforward <port>` opens a
  `forwarded-tcpip` channel back to the client to test its side;
- global requests: `keepalive@openssh.com` and others answered as OpenSSH
  does.

### `proto/ssh/sftp`

SFTP has **no RFC**: implemented against
**draft-ietf-secsh-filexfer-02** (protocol version 3), the version OpenSSH,
PuTTY's psftp and WinSCP use, plus the OpenSSH extensions they rely on
(`posix-rename@openssh.com`, `statvfs@openssh.com`, `fsync@openssh.com`,
`hardlink@openssh.com`, `limits@openssh.com`). It serves the in-memory
`vfs`: a tree seeded at start with test files (empty, 1 byte, large
sparse, Unicode and very long names, deep folders, read-only entries).
Uploads stay in memory per session with a size quota and vanish at
disconnect; nothing touches the host's disk. It runs inside an encrypted
channel and contains no cryptography itself.

### `proto/ssh/scp`

No specification exists. Implements the `scp -t` / `scp -f` side of the
rcp protocol as described by OpenSSH's `scp.c`, on the same in-memory
`vfs`, when the `exec` request is `scp ...` (PuTTY's pscp falls back to it
when SFTP is missing).

### SSH-1: dropped

No official or audited SSH-1 server exists in Go (x/crypto never
implemented it), and writing one means writing its cryptographic layer
(session-key RSA wrapping, the 3DES inner/outer construction, CRC-32
integrity), which rule 1 forbids. SSH-1 is out of scope. If it is ever
needed, the answer is a real old server (OpenSSH <= 7.5 built with SSH-1)
in an isolated container, not pipelette code.

### TLS and passwords

- `transport/tls` uses `crypto/tls` with the stdlib's default cipher
  suites and generates the self-signed certificate with
  `crypto/ecdsa` + `crypto/x509`.
- `internal/secret`: passwords in the config file are stored as PBKDF2-SHA256
  hashes (`crypto/pbkdf2`, Go 1.24, in the validated module) with a random
  salt from `crypto/rand`; comparison with `crypto/subtle`. A
  `pipelette hash-password` subcommand produces them. Proxy credentials
  (SOCKS 5, HTTP Basic) and telnet / rlogin / SUPDUP logins go through the
  same check.

## Tests

| Level | What | Where it runs |
|---|---|---|
| Unit | RFC examples (RFC 6455 section 5.7 frames, RFC 1143 negotiation tables, RFC 1282 window cookie, RFC 1928 replies, RFC 4254 terminal-mode encoding), wire round trips, `CONFORMANCE.md` rows. No crypto test vectors: pipelette has no crypto of its own to test | `go test ./...` locally, authoritative on dev-build |
| Golden | recorded transcripts of a client conversation replayed against the server (`testdata/*.transcript`) | same |
| Fuzz | Go native fuzzing on every parser pipelette owns: telnet IAC stream, `proto/ssh/kexlog`, SSH request payloads, SFTP packets, rlogin header, SUPDUP block, WebSocket frames, SOCKS requests | dev-build, time-boxed |
| Dependencies | `govulncheck ./...` against the pinned x/crypto and x/sys; bump them when the Go team publishes a fix | dev-build, before each deploy |
| Interop | real clients: OpenSSH `ssh -vvv` / `sftp` / `scp`, PuTTY `plink` / `pscp` / `psftp` (package `putty-tools`), `telnet`, `telnet-ssl`, `socat`, `curl` (proxies) | dev-build (needs `putty-tools`, `telnet`, `telnet-ssl` installed with sudo); PuTTY GUI tests by hand from the VPN against CT 316 |

## Order of work

1. `plugin` (registries, metadata, `pipelette list`), `plugintest`,
   `config`, `secret`, `server`, `session`, `ldisc`, `vfs`, `transport/tcp`,
   `backend/echo`, `backend/shell`, `proto/raw`, `proto/smallsvc`, and
   `docs/EXTENDING.md` + the conformance template, written while the first
   extensions prove the interfaces.
2. `term/vtparse`, `term/screen`, profiles `ansi`, `vt100`, `vt220`,
   `xterm`, first test screens, `backend/menu`, `proto/telnet` (core + Q
   method + options in the order: BINARY, ECHO, SGA, TTYPE, NAWS, TSPEED,
   NEW-ENVIRON, STATUS, TIMING-MARK, then LINEMODE).
3. `proto/ssh` (modern profile), `proto/ssh/auth`, `proto/ssh/conn`, `proto/ssh/kexlog`;
   then `proto/ssh/sftp`, `proto/ssh/scp`, the legacy profile.
4. CT 316, deploy, PuTTY tests.
5. `transport/tls` (telnets), `rlogin`, `linespeed` + RFC 2217, `socks`,
   `httpconnect`.
6. `supdup` + the `supdup` profile, `vt52` profile, `websocket`, `rsh`.
7. TTerm (PLAN.md, "TTerm coverage"; docs/TTERM.md): `proto/tn3270`
   (RFC 1576, RFC 2355) with a Go `ibm3270` profile, `proto/tn5250`
   (RFC 1205, RFC 2877, RFC 4777) with a Go `ibm5250` profile; terminfo
   profiles wy50, wy60, wy160, wyse-vp, hp2392 (from the HP 2392A manual; aliases hp2392a, hp70092), ibm3151, ibm3164, tvi955,
   adm11, d210, d211, scoansi, at386, qnx, pt250, t653x, addsvp60; telnet
   options `sndloc` (RFC 779) and `charset` (RFC 2066); then Kermit and
   IND$FILE as in-band transfers on `vfs`, and `proto/ftp` (RFC 959,
   RFC 2428).
8. Then, one extension at a time: more terminal profiles (vt320/420,
   ...) and old protocols (X.29 PAD over XOT, LAT), each through the
   contract above.
