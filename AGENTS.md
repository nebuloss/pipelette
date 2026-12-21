# AGENTS.md: pipelette

A multi-protocol terminal test server. Terminal emulators (PuTTY and
others) connect over telnet, SSH, rlogin, raw TCP... and everything behind
the protocol is emulated: no shell, no host account, no disk access.

- **To use pipelette** (set up servers, accounts, tests through the admin
  API), read **`docs/FEATURES.md`**: every feature in one page, with
  recipes.
- **Read `PLAN.md`, `MODULES.md` and `docs/ARCHITECTURE.md` first** to change it. They are the specification:
  goals, the package layout, and the RFC each package implements.
- **Record every deviation from the plan, with the reason, in
  `DECISIONS.md`.**
- **`docs/EXTENDING.md`** is the contract for adding a transport,
  protocol, backend, shell command, telnet option, terminal type or test
  screen. **`docs/CONFIGURATION.md`** documents every option (keep it in
  step with the option structs); **`docs/TESTING.md`** is the manual test
  checklist for emulators; **`docs/TTERM.md`** lists what TTerm for Linux
  speaks and what pipelette serves of it.

## Rules that are not negotiable

- **No home-made cryptography.** Crypto comes only from the Go standard
  library and `golang.org/x/crypto` (SSH). Never implement a primitive or
  a protocol's crypto layer.
- **Dependencies: Go team modules, plus two.** `golang.org/x/crypto`
  (SSH), `golang.org/x/sys` and `golang.org/x/net` (the admin
  terminal's WebSocket); `go.yaml.in/yaml/v3` (pipelette.yaml) and
  `modernc.org/sqlite` (the state database, pure Go, so builds stay
  static). Nothing else without an entry in DECISIONS.md. The admin UI's
  npm packages (React, Tailwind, Vite, TypeScript, xterm.js) are build tools: only
  their compiled output is embedded.
- **Nothing reaches the host.** No `os/exec`, no PTY, no host files
  outside the state directory, no outgoing connections from protocol or
  backend code.
- **Protocols implement their RFC**, with a `CONFORMANCE.md` next to the
  code (template in `docs/templates/`).
- **Layers and resources:** applications use devices, protocols carry them (`docs/ARCHITECTURE.md`); code two emulations share is a helper library below both. A package's embedded files are all under its `res/`.
- **No resource in Go source.** User-visible texts, seeded files,
  terminal descriptions and test screens are files embedded with
  `go:embed` (see DECISIONS.md, "resources are files").

## Build and test

Builds and tests run on **dev-build**, through `scripts/remote.sh`. It
rsyncs the working tree, uncommitted changes included, to `~/pipelette`
there.

```sh
scripts/remote.sh                               # make verify: gofmt -l, vet, test -race, tsc
scripts/remote.sh go test -race ./internal/ldisc/...
scripts/remote.sh make build                    # dist/pipelette, static, admin UI built in
scripts/remote.sh scripts/interop.sh            # real clients against a built server
```

- dev-code has neither Go nor Node: everything goes through `remote.sh`.
  `go mod tidy` and `npm install` run there too; copy `go.mod`, `go.sum`
  and `web/package-lock.json` back (`ssh ... cat`), since the next rsync
  overwrites the remote copies.
- **The admin UI** is TypeScript (React 18, Tailwind 4, Vite 6) in
  `web/`, in claudication's style: API objects per resource, domain
  classes, thin components. `make web` builds it into
  `internal/admin/webdist/` (git keeps only `.gitkeep`), which `go:embed`
  puts in the binary; without it the UI answers 503 "not built" and the
  API still works. For hot reload: `npm run dev` in `web/` against a
  pipelette whose `admin.listen` is 127.0.0.1:8080.
- `go.mod` asks for Go 1.26 (`toolchain go1.26.12`); both machines
  switch to it by themselves (`GOTOOLCHAIN=auto`, already cached).
- **Shipping is GitHub's job.** CI (`.github/workflows/ci.yml`) runs
  `make tidy-check verify build`, `make repro` and `make dist` on every
  push to `main` and every pull request. A `v*` tag runs `release.yml`,
  which publishes the static binaries and `SHA256SUMS`;
  `scripts/install.sh` installs them (Alpine/OpenRC or Debian/systemd).
  Tag with an annotated tag: its message is the release notes.
- **Deploying a commit not yet released:** push it, then
  `TARGET=root@<host> [PCT=<ctid>] scripts/deploy.sh [ref]`: built on
  dev-build through rtk from the pushed commit, streamed to the target,
  installed by install.sh (checksum, state snapshot, rollback).
- Release binaries are static and reproducible (`make repro`): keep
  `-trimpath -buildvcs=false -buildid=` in the Makefile.

## Running it

```sh
pipelette list                                   # extensions and their specifications
pipelette check-config -config pipelette.yaml   # the file, and the database if any
pipelette run -config pipelette.yaml             # servers, accounts, admin UI
read -rs p; printf '%s\n' "$p" | pipelette hash-password
```

`pipelette.example.yaml` is the tracked example (admin password
`change-me`). A real `pipelette.yaml` and state directory stay out of git.
Servers (listeners) and accounts are not in the file: they live in
`<state_dir>/pipelette.db` and are edited live in the admin UI.

Deployment target: an Alpine container on the Proxmox host (DEV VLAN),
installed with `scripts/install.sh` (see DECISIONS.md, "CI and
deployment").

## Layout

| Path | What |
|---|---|
| `cmd/pipelette` | run, check-config, list, hash-password, version |
| `internal/plugin` | registries (transports, protocols, backends), metadata, option descriptions (`Field`), `DecodeOptions`, the interfaces extensions implement |
| `internal/plugins` | blank imports of every built-in extension |
| `internal/config` | pipelette.yaml: state dir, log, admin address and password hash; read only |
| `internal/model` | what the admin edits: `Listener` (a server), `Account`, `Key`; defaults and validation |
| `internal/store` | SQLite state database, schema in `migrations/*.sql` |
| `internal/control` | the one path for changes: validate, write the database, apply to the server; `defaults.json` seeds a new database |
| `internal/admin` | admin JSON API, sign-in sessions, the embedded UI (`webdist/`); `termclient/`, the web terminal's client side of each protocol (telnet, raw, ssh, hpvt, IBM 3270 and 5250 displays in block mode) |
| `internal/server` | runs listeners live: open, replace, close (with their connections), accounts swap, max_conns and the global connection limit, status |
| `web/` | the admin UI (TypeScript, React, Tailwind, Vite) |
| `internal/session` | the protocol-independent session: data, size, TERM, env, events |
| `internal/charset` | character sets as mapping tables (`res/sets/`, generated by `scripts/gen-charsets.py`): encode, decode, PuTTY's names, Describe for key inspectors |
| `internal/ldisc` | emulated line discipline (POSIX termios): echo, line editing, signals, output processing |
| `internal/login` | getty/login-style prompts for protocols without their own authentication |
| `internal/auth`, `internal/secret` | accounts from the config; PBKDF2 password hashes |
| `internal/vfs` | in-memory file system, seeded test tree, per-session clones |
| `internal/transport/tcp`, `internal/transport/tls` | TCP transport; TLS on it (telnets) |
| `internal/proto/raw`, `internal/proto/smallsvc` | raw TCP; echo, discard, chargen, daytime, time |
| `internal/proto/telnet`, `.../telnet/opts` | telnet core (RFC 854/855, Q method RFC 1143) and one file per option, option registry; record mode and block modes |
| `.../telnet/tn3270`, `.../telnet/tn5250` | the 3270 (TN3270, TN3270E) and 5250 block modes' wire: negotiation, TN3270E headers, RFC 4777 automatic sign-on, the record channel, printer sessions |
| `internal/form`, `form/fieldedit`, `form/charmode`, `form/hpblock` | the form terminal: panels as ISPF-style files with family overrides, keys, Terminal, the binding (`form.Open`, devices registered by family); fields edited on the server; character-mode forms over any stream session; HP block-mode forms (format mode, DC1/DC2/DC1) |
| `form/ibm3270`, `form/ibm5250` | the 3270 and 5250 displays as form terminals on a record channel: data streams, query replies, code page, keys; IND$FILE (DFT, CUT) |
| `internal/backend/forms` | the forms application (sign-on, menu, test panels), the backend "forms" on every form terminal; its sign-on is block terminals' |
| `internal/ibm/ebcdic`, `internal/ibm/scs` | EBCDIC code page 037; SCS printer data stream (write and decode) |
| `internal/proto/ssh` | SSH-2 policy and connection layer on x/crypto/ssh: profiles, host keys, auth, pty, exec, forwarding, agent |
| `internal/proto/hpvt` | HP NS/VT host (HP 3000 virtual terminal), character at a time |
| `internal/proto/ftp` | FTP server, passive only, on vfs |
| `internal/proto/socks`, `internal/proto/httpconnect`, `.../tunnel` | SOCKS4/4A/5 and HTTP CONNECT proxies to pipelette's own listeners |
| `internal/proto/ssh/sftp`, `.../scp`, `.../kexlog` | SFTP v3 server, scp/rcp server side, reader of the client's clear-text KEXINIT |
| `internal/term` | the one terminal-type registry: terminfo entries (`profiles/*.ti`) + `profiles.json`, the IBM block displays and printers (`profiles/ibm.json`), device class and block facts (`Profile.Device`), tparm, key decoder, identification |
| `internal/term/screen`, `internal/term/vtparse` | the abstract drawing operations; ECMA-48 sequence splitter |
| `internal/term/canvas`, `internal/term/vtscreen` | a screen in memory sent as differences (no full redraw on each key); a small terminal for tests (`plugintest.Conn.ExpectScreen`) |
| `internal/screens` | test screens: data files in `res/screens/`, texts in `res/text/`, generators |
| `internal/backend/menu` | full-screen test menu: screens, key inspector, identification, session info |
| `internal/backend/progress` | Progress OpenEdge-style character application: frames, PROTERMCAP key functions per terminal (`res/keys.json`), forms with ABL formats, browse, alert boxes, message area |
| `internal/kermit` | Kermit file transfer (send and receive), used by the shell's `kermit` command |
| `internal/termio` | record reads and writes (MPE FREAD/FWRITE/FCONTROL semantics): the Driver a protocol may provide, Stream over the line discipline |
| `internal/cli` | command-interpreter skeleton: table with abbreviations, splitting, help from a catalog, history |
| `internal/mpe` | MPE logon (HELLO, password prompts, CIERR texts), names, session identity; shared by hpvt and the mpe backend |
| `internal/backend/mpe` | MPE/iX command interpreter: commands, CIERR errors, carriage-control and read tests |
| `internal/backend/shell`, `internal/backend/echo` | emulated shell and its command registry; echo / hex dump |
| `internal/pattern` | shared test patterns (RFC 864 chargen) |
| `internal/plugintest` | the test kit: a real server on loopback, a scripted client |
| `internal/matrix` | the generated test matrix: protocol x terminal kind x application from the registries, through the web terminal's client |
| `scripts/interop.sh` | real-client checks (OpenSSH ssh, sftp, scp, netcat); run on dev-build |
| `deploy/pipelette.service` | hardened systemd unit (unprivileged user) |
| `Makefile` | web, typecheck, build, dist, repro, test, verify, tidy-check |
| `.github/workflows/` | `ci.yml` (checks, reproducible cross-compile), `release.yml` (binaries on a `v*` tag) |
| `scripts/install.sh`, `scripts/deploy.sh` | install/update a release or a build on Alpine or Debian; build a pushed commit and install it on a host or Proxmox container |

## Conventions

- **Formatting:** `gofmt`; the default `remote.sh` run fails on any
  unformatted file. To fix from here:
  `scripts/remote.sh 'gofmt -d .' > fmt.diff && patch -p0 < fmt.diff`.
- **Options are described for the UI:** an extension with options keeps
  an `options.json` (`[]plugin.Field`) in its `res/`, registered with
  `plugin.MustFields`; its `options_test.go` calls
  `plugintest.CheckFields` so the file and the struct stay in step.
- **Tests:** every package has tests, run with `-race` on dev-build.
  Protocol tests go through `plugintest.Start`, a real server.
- **Tests come from the specifications:** RFC examples first (RFC 864
  pattern, RFC 868 dates, RFC 7914 PBKDF2 vector...).
- **Secrets:** never commit a real configuration or keys; `.gitignore`
  and `scripts/rsync-excludes` cover them.
