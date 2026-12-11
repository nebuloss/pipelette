# AGENTS.md: pipelette

A multi-protocol terminal test server. Terminal emulators (PuTTY and
others) connect over telnet, SSH, rlogin, raw TCP... and everything behind
the protocol is emulated: no shell, no host account, no disk access.

- **Read `PLAN.md` and `MODULES.md` first.** They are the specification:
  goals, the package layout, and the RFC each package implements.
- **Record every deviation from the plan, with the reason, in
  `DECISIONS.md`.**
- **`docs/EXTENDING.md`** is the contract for adding a transport,
  protocol, backend, shell command, telnet option, terminal type or test
  screen. **`docs/CONFIGURATION.md`** documents every option (keep it in
  step with the option structs); **`docs/TESTING.md`** is the manual test
  checklist for emulators.

## Rules that are not negotiable

- **No home-made cryptography.** Crypto comes only from the Go standard
  library and `golang.org/x/crypto` (SSH). Never implement a primitive or
  a protocol's crypto layer.
- **Dependencies: Go team modules only** (`golang.org/x/...`): today
  `golang.org/x/crypto` (SSH) and, through it, `golang.org/x/sys`.
- **Nothing reaches the host.** No `os/exec`, no PTY, no host files
  outside the state directory, no outgoing connections from protocol or
  backend code.
- **Protocols implement their RFC**, with a `CONFORMANCE.md` next to the
  code (template in `docs/templates/`).
- **No resource in Go source.** User-visible texts, seeded files,
  terminal descriptions and test screens are files embedded with
  `go:embed` (see DECISIONS.md, "resources are files").

## Build and test

Builds and tests run on **dev-build**, through `scripts/remote.sh`. It
rsyncs the working tree, uncommitted changes included, to `~/pipelette`
there.

```sh
scripts/remote.sh                               # gofmt -l, build, vet, test -race
scripts/remote.sh go test -race ./internal/ldisc/...
scripts/remote.sh go build -trimpath -o dist/pipelette ./cmd/pipelette
scripts/remote.sh scripts/interop.sh                  # real clients against a built server
```

- Local `go build`, `go vet`, `go test` (no `-race`: no cgo here) are fine
  for a quick look; only a pass on dev-build counts.
- `go.mod` asks for Go 1.26 (`toolchain go1.26.12`); both machines
  switch to it by themselves (`GOTOOLCHAIN=auto`, already cached).
- Release binaries are static: `CGO_ENABLED=0 go build -trimpath
  -ldflags "-X github.com/nebuloss/pipelette/internal/version.Version=<v>"`.

## Running it

```sh
pipelette list                                   # extensions and their specifications
pipelette check-config -config pipelette.json
pipelette run -config pipelette.json -state /var/lib/pipelette
read -rs p; printf '%s\n' "$p" | pipelette hash-password
```

`pipelette.example.json` is the tracked example (its passwords are
`change-me`). A real `pipelette.json` stays out of git.

Deployment target: CT 316 `dev-pipelette` on the Proxmox host (DEV VLAN),
created at milestone 3; see `PLAN.md`, "Target container", and
`deploy/pipelette.service`.

## Layout

| Path | What |
|---|---|
| `cmd/pipelette` | run, check-config, list, hash-password, version |
| `internal/plugin` | registries (transports, protocols, backends), metadata, the interfaces extensions implement |
| `internal/plugins` | blank imports of every built-in extension |
| `internal/config` | JSON configuration, strict; extension options stay raw JSON |
| `internal/server` | resolves extensions, listens, accepts, max_conns, shutdown |
| `internal/session` | the protocol-independent session: data, size, TERM, env, events |
| `internal/ldisc` | emulated line discipline (POSIX termios): echo, line editing, signals, output processing |
| `internal/login` | getty/login-style prompts for protocols without their own authentication |
| `internal/auth`, `internal/secret` | accounts from the config; PBKDF2 password hashes |
| `internal/vfs` | in-memory file system, seeded test tree, per-session clones |
| `internal/transport/tcp` | TCP transport |
| `internal/proto/raw`, `internal/proto/smallsvc` | raw TCP; echo, discard, chargen, daytime, time |
| `internal/proto/telnet`, `.../telnet/opts` | telnet core (RFC 854/855, Q method RFC 1143) and one file per option, option registry |
| `internal/proto/ssh` | SSH-2 policy and connection layer on x/crypto/ssh: profiles, host keys, auth, pty, exec, forwarding, agent |
| `internal/proto/ssh/sftp`, `.../scp`, `.../kexlog` | SFTP v3 server, scp/rcp server side, reader of the client's clear-text KEXINIT |
| `internal/term` | terminal types: terminfo entries (`profiles/*.ti`) + `profiles.json`, tparm, key decoder, identification |
| `internal/term/screen`, `internal/term/vtparse` | the abstract drawing operations; ECMA-48 sequence splitter |
| `internal/screens` | test screens: data files in `defs/`, texts in `text/`, generators |
| `internal/backend/menu` | full-screen test menu: screens, key inspector, identification, session info |
| `internal/backend/shell`, `internal/backend/echo` | emulated shell and its command registry; echo / hex dump |
| `internal/pattern` | shared test patterns (RFC 864 chargen) |
| `internal/plugintest` | the test kit: a real server on loopback, a scripted client |
| `scripts/interop.sh` | real-client checks (OpenSSH ssh, sftp, scp, netcat); run on dev-build |
| `deploy/pipelette.service` | hardened systemd unit (unprivileged user) |

## Conventions

- **Formatting:** `gofmt`; the default `remote.sh` run fails on any
  unformatted file.
- **Tests:** every package has tests, run with `-race` on dev-build.
  Protocol tests go through `plugintest.Start`, a real server.
- **Tests come from the specifications:** RFC examples first (RFC 864
  pattern, RFC 868 dates, RFC 7914 PBKDF2 vector...).
- **Secrets:** never commit a real configuration or keys; `.gitignore`
  and `scripts/rsync-excludes` cover them.
