# pipelette

A chatterbox for terminal emulators. One server speaks as many terminal
protocols as possible (SSH, telnet, raw TCP, the classic small services,
with rlogin, telnet over TLS, serial over telnet, SUPDUP and more to come),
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
| `ssh` | SSH-2 on the Go team's `golang.org/x/crypto/ssh`: password, public key, keyboard-interactive (multi-prompt), guest; pty with terminal modes, shell, exec with exit status; SFTP v3 and scp; local and remote forwarding served inside pipelette; agent forwarding (keys listed, never used); `modern`, `legacy` (SHA-1, CBC, 3DES, ssh-rsa...) or `custom` algorithms; what the client offered and what was chosen, shown in the session |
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
go build -o pipelette ./cmd/pipelette
./pipelette list                                   # what is built in, with the specifications
cp pipelette.example.json pipelette.json           # passwords: change-me
./pipelette check-config -config pipelette.json -state ./state
sudo ./pipelette run -config pipelette.json -state ./state
```

The example listens on the usual ports (22, 23, 7, 19...), hence `sudo`
for a quick try; change the ports to run unprivileged. Then:

```sh
ssh menu@localhost                 # test menu over SSH (password change-me)
ssh -p 2222 -o KexAlgorithms=diffie-hellman-group1-sha1 test@localhost   # legacy algorithms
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
- **Dependencies are the Go team's only**: `golang.org/x/crypto` and
  `golang.org/x/sys`.
- **Never root**: `deploy/pipelette.service` runs it as an unprivileged
  user with only the right to bind ports below 1024, and a hardened
  systemd sandbox.
- Plaintext protocols are the point of a test server: run it on a test
  network, not on the internet.

## Install

```sh
useradd --system --no-create-home --shell /usr/sbin/nologin pipelette
CGO_ENABLED=0 go build -trimpath -o pipelette ./cmd/pipelette
install -m 0755 pipelette /usr/local/bin/pipelette
install -d -m 0750 -g pipelette /etc/pipelette
install -m 0640 -g pipelette pipelette.json /etc/pipelette/pipelette.json
install -m 0644 deploy/pipelette.service /etc/systemd/system/
systemctl daemon-reload && systemctl enable --now pipelette
```

## Development

Go 1.26 (`go.mod` pins the toolchain). Protocol tests run a real server
on loopback and speak real protocol bytes:

```sh
go vet ./... && go test ./...                 # quick local check
scripts/remote.sh                             # gofmt, build, vet, test -race on the build machine
scripts/remote.sh scripts/interop.sh          # OpenSSH ssh/sftp/scp, telnet, raw against a built server
```

Every protocol, backend, option, command, terminal type and screen is an
extension registered in a registry; [docs/EXTENDING.md](docs/EXTENDING.md)
is the contract.

## Status

| Milestone | |
|---|---|
| 1. Core, line discipline, in-memory files, raw TCP, small services, shell | done |
| 2. Terminal types, test menu, telnet, SSH with SFTP and SCP | done |
| 3. Deployment in its test container | next |
| 4. Telnet over TLS, rlogin, serial over telnet (RFC 2217) with baud rate simulation, SOCKS and HTTP CONNECT proxies | |
| 5. SUPDUP, WebSocket, rsh/rexec | |
| Later | more terminal types (VT320/420, Wyse, ADM-3A...), X.29 PAD, DEC LAT, TN3270 |
