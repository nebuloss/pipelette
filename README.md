# pipelette

A chatterbox for terminal emulators. One server speaks as many terminal
protocols as possible (SSH, telnet and telnet over TLS with TN3270 and
TN5250, HP NS/VT, raw TCP, FTP, SOCKS and HTTP CONNECT proxies, the
classic small services; rlogin, serial over telnet, SUPDUP and more to
come),
so that PuTTY and other emulators can be tested against it: negotiation,
authentication, terminal types from VT52 to xterm, colours, line drawing,
keyboard, file transfer, tunnels.

Behind the protocols **everything is emulated**: the shell, the line
discipline, the files, the terminal. Nothing runs on the host, no host
account exists, no host file is reachable, no outgoing connection is made.
A test password sent in clear over telnet gives access to nothing.

## Features

**Protocols**

| `proto` | What |
|---|---|
| `ssh` | SSH-2 on the Go team's `golang.org/x/crypto/ssh`: password, public key, keyboard-interactive (multi-prompt), "none" for an account without a password; pty with terminal modes, shell, exec with exit status; SFTP v3 and scp; local and remote forwarding served inside pipelette; agent forwarding (keys listed, never used); `modern`, `legacy` (SHA-1, CBC, 3DES, ssh-rsa...) or `custom` algorithms; what the client offered and what was chosen, shown in the session |
| `telnet` | RFC 854/855 with the RFC 1143 Q method and 17 options: BINARY, ECHO, SGA, STATUS, TIMING-MARK, LOGOUT, EOR, TERMINAL-TYPE, NAWS, TERMINAL-SPEED, TOGGLE-FLOW-CONTROL, LINEMODE, X-DISPLAY-LOCATION, ENVIRON, NEW-ENVIRON; AUTHENTICATION and ENCRYPT refused |
| `raw` | raw TCP, with or without a login prompt |
| `echo`, `discard`, `chargen`, `daytime`, `time` | RFC 862, 863, 864, 867, 868 |

**Backends** (what a user gets after login)

- `menu`: a full-screen test menu. Test screens (attributes, 16, 256 and
  direct colours, DEC line drawing, screen frame, double width and height,
  scrolling region, insert/delete, DECALN, UK national set, Unicode,
  ruler, chargen) drawn in the language of the session's terminal type; a
  key inspector; terminal identification by device attributes; the
  session's negotiated details.
- `progress`: a Progress OpenEdge-style character application (French):
  forms with ABL formats, a browse, alert boxes, the message area, and
  function keys bound as PROTERMCAP binds them on vt220, xterm, vt100
  and linux, with a key-function inspector.
- `shell`: an emulated prompt with built-in commands: `info`, `stty`,
  `keys`, `chargen`, `ls`, `cat`, `cd`, `mkdir`, `mv`, `rm`, `sleep`...
  on an in-memory file tree full of test files (large, empty, CR LF,
  Unicode and awkward names, read-only).
- `echo`: exact bytes back, or a hex dump.

**Terminal types**: ansi, vt52, vt100, vt102, vt220, xterm,
xterm-256color, putty, putty-256color, linux. They are the ncurses
terminfo entries, unchanged, plus a little metadata; adding one is adding
data.

**Line discipline**: echo, line editing, ^C, flow control, CR/LF
conversion, done in Go after POSIX termios and set from what the protocol
negotiated (SSH terminal modes, telnet ECHO and LINEMODE), so it can be
inspected with `stty`.

## Quick start

```sh
make build                                         # dist/pipelette, admin UI built in (Go 1.26, Node 20)
dist/pipelette list                                # what is built in, with the specifications
cp pipelette.example.yaml pipelette.yaml           # admin password: change-me
sed -i 's#/var/lib/pipelette#./state#' pipelette.yaml
sudo dist/pipelette run -config pipelette.yaml
```

Open the admin UI at http://127.0.0.1:8080/ and sign in. A new state
directory starts with the usual servers (SSH on 22 and 2222, telnet on 23
and 2323, raw TCP on 5000 to 5002, the small services on 7, 9, 13, 19 and
37, hence `sudo` for a quick try) and a `guest` account without a password. In **Servers**,
add, change or remove servers: type, address, port and every setting of
the protocol, applied at once. On a server's **Accounts**, add
logins: a name and an optional password (no password: anyone who knows the
name logs on), SSH keys on SSH servers. Then:

```sh
ssh guest@localhost                # test menu over SSH (no password asked)
ssh -p 2222 -o KexAlgorithms=diffie-hellman-group1-sha1 test@localhost   # legacy algorithms (add test first)
sftp test@localhost                # in-memory files
telnet localhost                   # full option negotiation
nc localhost 5002                  # raw TCP straight into the menu
nc localhost 19                    # chargen
```

Or with PuTTY: see [docs/TESTING.md](docs/TESTING.md), a checklist of
what to try and what to expect.

## Documentation

| Document | Contents |
|---|---|
| [docs/FEATURES.md](docs/FEATURES.md) | every feature in one page and how to use it: server types, emulations, terminal types, accounts, recipes through the admin API |
| [docs/TESTING.md](docs/TESTING.md) | testing an emulator: SSH, telnet, raw, rendering, what each check should show |
| [docs/CONFIGURATION.md](docs/CONFIGURATION.md) | every configuration field and option, the command line |
| [docs/EXTENDING.md](docs/EXTENDING.md) | adding a protocol, backend, telnet option, shell command, terminal type or screen |
| [PLAN.md](PLAN.md) | goals, architecture, milestones |
| [MODULES.md](MODULES.md) | the packages and the specifications each implements |
| [DECISIONS.md](DECISIONS.md) | every choice and deviation from the plan, with the reason |
| `internal/**/CONFORMANCE.md` | per specification: each requirement, its status, the test proving it |
| [AGENTS.md](AGENTS.md) | for contributors (and coding agents): build, test, conventions |

## Security model

- **Nothing is real behind the protocols.** No `exec`, no PTY, no host
  files except the state directory (host keys), no outgoing connections:
  SSH tunnels lead to built-in services inside the process.
- **No home-made cryptography.** Crypto comes only from the Go standard
  library (its FIPS 140-3 validated, audited cryptographic module) and
  `golang.org/x/crypto/ssh`. Passwords are stored as PBKDF2-SHA256 hashes.
- **Few dependencies**: the Go team's `golang.org/x/crypto` and
  `golang.org/x/sys`, plus `go.yaml.in/yaml/v3` for the configuration
  file and `modernc.org/sqlite` (pure Go) for the state database.
- **The admin UI** is off unless `admin.listen` is set, signs in with a
  password stored as a hash in `pipelette.yaml`, and refuses cross-site
  requests; keep it on a management address.
- **Never root**: `deploy/pipelette.service` runs it as an unprivileged
  user with only the right to bind ports below 1024, and a hardened
  systemd sandbox.
- Plaintext protocols are the point of a test server: run it on a test
  network, not on the internet.

## Install

On Alpine (OpenRC) or Debian/Ubuntu (systemd), as root; the same command
updates:

```sh
wget -qO- https://raw.githubusercontent.com/nebuloss/pipelette/main/scripts/install.sh | sh
# or, choosing the admin address and password on a first install:
wget -qO- https://raw.githubusercontent.com/nebuloss/pipelette/main/scripts/install.sh | \
  ADMIN_LISTEN=10.0.50.30:8080 ADMIN_PASSWORD=... sh
```

It installs the latest release (checked against its `SHA256SUMS`) in
`/usr/local/bin`, creates the `pipelette` system user, writes
`/etc/pipelette/pipelette.yaml` once (with a generated admin password,
shown once, unless `ADMIN_PASSWORD` is given), and starts the service
with only the right to bind ports below 1024. An update snapshots
`/var/lib/pipelette` first and puts the previous version back if the new
one does not answer. Logs: `/var/log/pipelette.log` (Alpine) or
`journalctl -u pipelette`.

From a commit not yet released, built on the build machine:

```sh
TARGET=root@<container> scripts/deploy.sh                 # HEAD, over SSH
TARGET=root@<proxmox-host> PCT=<ctid> scripts/deploy.sh   # through pct
```

`deploy/pipelette.service` is the reference systemd unit; install.sh
writes the same.

## Development

Go 1.26 (`go.mod` pins the toolchain). Protocol tests run a real server
on loopback and speak real protocol bytes:

```sh
make verify                                   # gofmt, vet, test -race, tsc over the UI
make build                                    # static binary with the UI
scripts/remote.sh                             # make verify on the build machine
scripts/remote.sh scripts/interop.sh          # OpenSSH ssh/sftp/scp, telnet, raw, admin API against a built server
```

CI (`.github/workflows/ci.yml`) runs `make tidy-check verify build`,
checks the build is reproducible and cross-compiles every release
platform on each push and pull request. Pushing a `v*` tag runs
`release.yml`, which publishes `pipelette-linux-amd64`,
`pipelette-linux-arm64` and `SHA256SUMS`; the annotated tag's message is
the release notes.

The admin UI (`web/`) is TypeScript, React and Tailwind, compiled into
the binary.

Every protocol, backend, option, command, terminal type and screen is an
extension registered in a registry; [docs/EXTENDING.md](docs/EXTENDING.md)
is the contract.

## Status

| Milestone | |
|---|---|
| 1. Core, line discipline, in-memory files, raw TCP, small services, shell | done |
| 2. Terminal types, test menu, telnet, SSH with SFTP and SCP | done |
| 2b. Admin UI: servers and accounts changed live, state database | done |
| 3. Deployment in its test container | next |
| 4. Telnet over TLS, rlogin, serial over telnet (RFC 2217) with baud rate simulation, SOCKS and HTTP CONNECT proxies | |
| 5. SUPDUP, WebSocket, rsh/rexec | |
| Later | more terminal types (VT320/420, Wyse, ADM-3A...), X.29 PAD, DEC LAT, TN3270 |
