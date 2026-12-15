# Plan: dev-pipelette, a multi-protocol terminal test target

Status: **approved 2026-12-11** (v6). Decided: name **pipelette** (a chatterbox: talks to
anyone, in any protocol), Go, no home-made cryptography (stdlib +
`golang.org/x/crypto/ssh` only), CT created at milestone 3, SSH-1 dropped
(it would need home-made crypto), built to be extended: connection
protocols and terminal types (VT100, VT220, ...) are plug-in packages
(see "Extensibility" in the module plan). Package layout and the
RFCs each package implements: [MODULES.md](MODULES.md).
Deviations and open choices are recorded in [DECISIONS.md](DECISIONS.md).

v1 of this plan assembled stock daemons (OpenSSH, telnetd, stunnel, ser2net,
...). v2 replaces them with **one server we write ourselves** (`pipelette`),
driven by a configuration file, deployed in a community-scripts container.

## Goal

A machine in DEV that accepts as many terminal connection protocols as
possible, so PuTTY and other terminal emulators can be tested against it:
protocols and their option negotiation, terminal types (vt100, vt220,
xterm...), colours, Unicode, in-band file transfer.

## Why our own server

- **One binary, one config file**: ports, accounts, algorithms, banners, per
  listener terminal type and baud rate, all in `pipelette.json`.
- **Visibility**: stock daemons hide what the client negotiated. pipelette
  logs (and can show on screen) every telnet option, SSH algorithm choice,
  pty request, window-size change, rlogin header, raw bytes sent by the
  client. That is the actual point of a test target.
- **Protocols nobody ships anymore**: rlogin and SUPDUP servers are gone
  from Debian 13. We implement them from their RFCs.
- **Fault and condition injection**: simulated baud rate, latency, dropped
  connection, deliberately odd negotiation, for testing client robustness.

## Language: Go (recommended) vs Zig

| | Go | Zig |
|---|---|---|
| SSH-2 server | `golang.org/x/crypto/ssh`, mature, supports legacy algorithms (ssh-rsa, dh-group1/14-sha1, aes-cbc, 3des-cbc) via config | none; we would write SSH-2 including the crypto handshake from scratch |
| Process / terminal handling | nothing OS-specific: everything is emulated in Go | same, but more to write |
| TLS (telnets) | stdlib `crypto/tls` | `std.crypto.tls` is client-only |
| Language server here | gopls, works | ZLS lags the pinned compiler (0.16 vs 0.17) |

Go is the realistic choice; Zig would turn the SSH part into the whole
project. Build and tests: `go test` locally for quick checks, release
binary built on dev-build (`scripts/remote.sh`), static (`CGO_ENABLED=0`).

### Dependencies and cryptography

- **No home-made cryptography**: no primitive and no protocol crypto layer
  is written by us. Crypto comes only from the Go standard library (the
  FIPS 140-3 validated, Trail of Bits audited Go Cryptographic Module, plus
  `crypto/tls`) and from **`golang.org/x/crypto/ssh`**, which handles the
  entire SSH-2 transport (key exchange, encryption, MAC, signatures,
  strict kex).
- **Dependencies limited to the Go team's modules**: `golang.org/x/crypto`
  (>= v0.39.0), plus `golang.org/x/sys` which it pulls in. Everything that is not
  cryptography (telnet, rlogin, SUPDUP, WebSocket, SOCKS, SFTP, SSH
  channel requests...) is implemented by us from its RFC.
- Config is JSON (`encoding/json`); passwords stored as PBKDF2-SHA256 hashes
  (`crypto/pbkdf2`).

Details per package: [MODULES.md](MODULES.md).

### Everything behind the protocols is emulated

No real shell, PTY, Unix account, disk access or outgoing connection: every
protocol ends in pipelette's emulated terminal (`ldisc` line discipline),
emulated shell, test menu and in-memory files. pipelette runs as an
unprivileged user. The protocols themselves are real and complete: for
the client, nothing differs from a real server.

### SSH from PuTTY: what can be tested

The SSH layer is the Go team's real implementation, so PuTTY talks to a
real SSH-2 server. Only what is behind the login is emulated.

| PuTTY feature | Over pipelette |
|---|---|
| Connection, host key prompt, "host key changed" warning | real; several host key types, and a listener with a rotated key to trigger the warning |
| Kex / cipher / MAC / host key selection (Connection > SSH > Kex, Cipher, Host keys) | real; `modern`, `legacy` (SHA-1, CBC, 3DES, arcfour, ssh-rsa, ssh-dss) and custom listeners; the menu shows what was negotiated and what PuTTY offered |
| Login: password, key (PPK via Pageant or file), keyboard-interactive, banner, password change | real protocol, users and keys from the config |
| Terminal: TERM, size, resize, terminal modes, break, signals, UTF-8 | real requests, honoured by the emulated terminal (and displayed) |
| Keepalives, re-key | real |
| Compression ("Enable compression") | x/crypto/ssh only offers `none`, so PuTTY falls back to no compression; the menu shows it |
| Local port forwarding (Tunnels "L") | real channels, delivered in-process to pipelette's own services (echo, chargen, telnet, ...) |
| Remote forwarding (Tunnels "R") | real request; the emulated shell's `rforward` opens a channel back to PuTTY |
| Agent forwarding (Pageant) | real; pipelette lists the forwarded public keys, never asks for a signature |
| X11 forwarding | request accepted and logged |
| psftp, pscp, WinSCP, FileZilla | real SFTP and SCP on the in-memory file system |
| plink with a command (`plink host info`) | real `exec`, answered by the emulated shell's commands |

Not testable without a real machine: running real programs (covered by
the replay backend: recorded vim, htop, tmux, vttest output).

## Architecture

```
listeners (one goroutine each, from pipelette.json)
  ssh | telnet (tcp or tls) | rlogin | supdup | raw | rfc2217 | websocket | socks | http-connect
        \  protocol layer: handshake, auth, negotiation, logging  /
         `-> session { user, TERM, rows x cols, baud, ldisc modes, events }
               -> backend: "shell"  : emulated prompt and built-in commands (also SSH exec)
                           "menu"   : built-in test menu
                           "echo"   : byte echo / hex dump of what the client sends
                           "replay" : plays sessions recorded from real programs
```

Each protocol module turns its wire format into the same session events
(data, resize, TERM, break, signal), so every backend works over every
protocol.

### Protocols, in delivery order

| # | Protocol | Default port | Notes |
|---|---|---|---|
| 1 | Raw TCP | 5000 | trivial, first end-to-end path |
| 1 | Telnet | 23 | RFC 854 + options: ECHO, SGA, TTYPE (1091), NAWS (1073), TSPEED, NEW-ENVIRON (1572), LINEMODE refused cleanly, BINARY; full negotiation log |
| 1 | SSH-2 | 22 | password + publickey + keyboard-interactive, pty-req, window-change, shell/exec, env; SFTP and SCP (our own, on the in-memory file system); a second listener with a legacy algorithm profile |
| 2 | Telnet over TLS | 992 | same telnet module on the TLS transport, self-signed or provided cert |
| 2 | Rlogin | 513 | RFC 1282: user/TERM/speed header, window-size urgent-data protocol |
| 2 | RFC 2217 | 7000 | telnet COM-PORT-OPTION: client sets baud/parity/stop bits, server simulates that line speed; lets PuTTY's "Serial" be tested through a virtual COM port (com0com + RFC 2217 driver) and serial terminal servers be imitated |
| 3 | SUPDUP | 95 | RFC 734, PuTTY supports it as a client |
| 3 | WebSocket terminal | 8080 | for web terminal clients (xterm.js), optional |

Added in the module plan: the RFC 862-868 small services (echo, discard,
chargen, daytime, time), rsh/rexec, and SOCKS 4/5 + HTTP CONNECT proxy
listeners that relay only to pipelette itself (to test clients' proxy
settings).

Out of scope: mosh (UDP SSP with AES-OCB, use the real `mosh-server` if
ever needed). Not now but planned as later extensions: X.29 PAD over
XOT, DEC LAT. TN3270/TN5250 and more terminal types moved into the plan
with TTerm (below).

### TTerm coverage

TTerm for Linux (Turbosoft, the ZeeOS `ttermlinux` package) is the second
emulator to test. What it speaks and what pipelette serves of it:
[docs/TTERM.md](docs/TTERM.md). Its connections are telnet (NVT, TN3270E,
TN5250, over TLS or through an SSH tunnel), SSH and a local serial port,
through SOCKS4/4A/5 or an HTTP proxy; its transfers FTP, SFTP/SCP,
IND$FILE and Kermit; 32 terminal types.

Already served: telnet NVT and its options, SSH (password, key,
keyboard-interactive, none), SFTP, SCP, telnet through an SSH forward
(`forward_ports`). Missing, in order:

| # | What | Spec | Notes |
|---|---|---|---|
| 1 | Telnet over TLS | RFC 8446, `crypto/tls` | already milestone 4; TTerm's defaults are SSL3 and TLS 1.0, so the listener must be able to accept TLS 1.0 (SSL3 is gone from Go: shown as refused) |
| 1 | SOCKS4/4A/5, HTTP CONNECT | SOCKS4 spec, RFC 1928, RFC 1929, RFC 9110 | already milestone 4; TTerm uses them for telnet and SSH |
| 1 | SSH forward of port 23 to telnet by default | RFC 4254 | TTerm's "SSH Tunnel" for telnet works without configuring the server |
| 2 | TN3270 / TN3270E | RFC 1576, RFC 2355, 3270 Data Stream (GA23-0059) | telnet in 3270 mode: TTYPE IBM-3278-n, EOR, BINARY, TN3270E device type, LU name, functions; a 3270 screen (fields, EBCDIC, AID keys) as a profile written in Go; the menu as 3270 panels |
| 2 | TN5250 | RFC 1205, RFC 2877, RFC 4777, 5250 Functions Reference (SA21-9247) | telnet in 5250 mode: TTYPE IBM-5555-xxx, NEW-ENVIRON IBM variables (shown), 5250 records; a 5250 screen profile |
| 3 | Terminal types from terminfo | ncurses entries | wy50, wy60, wy160, wyse-vp, hp2392, ibm3151, ibm3164, tvi955, adm11, d210, d211, scoansi, at386, qnx, pt250, t653x, addsvp60: data only |
| 3 | Telnet SEND-LOCATION, CHARSET | RFC 779, RFC 2066 | SEND-LOCATION shown in `info`; CHARSET once TTerm is seen to offer it |
| 4 | Kermit | Kermit Protocol Manual, 6th ed. | in-band transfer in the shell, on `vfs` |
| 4 | IND$FILE | IBM 3270 file transfer (SC31-8913) | on TN3270, on `vfs` |
| 4 | FTP | RFC 959, RFC 2428, RFC 4217 (FTPS later) | a protocol on `vfs`, passive mode only |

Recovered afterwards, from TTerm's client (reverse engineered for
interoperability) and public sources: HP NS/VT (`proto/hpvt`), the
terminal types with no terminfo entry (Unisys T27, Bull VIP7800, Siemens
97801, ICL 7561, Wang 2110, McDonnell Douglas P12, Liberty Freedom One,
Stratus V10x) and IND$FILE's CUT mode. Not served: SSH GSSAPI (needs a
Kerberos realm). TTerm's serial port is tested through RFC 2217 and a virtual COM
driver, as PuTTY's.

### Built-in "menu" backend

Reachable over every protocol:

- session info screen: protocol, negotiated TERM, size, speed, algorithms
- live key/escape-sequence inspector (what bytes each key sends)
- colour tests: 16, 256, truecolor; attributes; DEC line drawing (ACS)
- VT100/VT220 feature screens: scrolling regions, double width/height,
  character sets, cursor save/restore
- Unicode: wide chars, combining marks, emoji, RTL
- replay of recorded real programs (vim, htop, tmux, vttest...); later,
  ZMODEM / XMODEM / Kermit as built-in transfer protocols

### Configuration (sketch, JSON so it needs no dependency)

```json
{
  "version": 1,
  "log": { "file": "/var/log/pipelette/pipelette.log", "negotiation": true, "hexdump": false },
  "users": [
    { "name": "test",  "password": "pbkdf2-sha256$...", "backend": "menu" },
    { "name": "shell", "password": "pbkdf2-sha256$...", "keys": ["ssh-ed25519 AAAA..."], "backend": "shell" }
  ],
  "listeners": [
    { "proto": "ssh",    "addr": ":22",   "options": { "algorithms": "modern" } },
    { "proto": "ssh",    "addr": ":2222", "options": { "algorithms": "legacy" } },
    { "proto": "telnet", "addr": ":23",   "backend": "menu" },
    { "proto": "telnet", "addr": ":992",  "transport": "tls" },
    { "proto": "telnet", "addr": ":7001", "term": { "default": "vt220" }, "options": { "baud": 9600 } },
    { "proto": "rlogin", "addr": ":513" },
    { "proto": "raw",    "addr": ":5001", "backend": "echo" }
  ]
}
```

Passwords are stored as PBKDF2 hashes (`pipelette hash-password`) in that
file on the target (mode 600), never in the repo; the repo ships
`pipelette.example.json`. Host keys are generated at first start in
`/var/lib/pipelette/` if missing.

## Repository

New Go project in `~/misc/pipelette` like the other misc projects, with
`AGENTS.md`, `scripts/remote.sh` (build/test on dev-build), unit tests per
protocol (golden negotiation transcripts) and an integration test that
connects with the real clients available on Linux (`ssh`, `telnet`,
`putty`/`plink` from the `putty-tools` package).

## Target container

| Item | Value |
|---|---|
| VMID | **316** (DEV range 3xx, next free) |
| Hostname | **dev-pipelette** |
| Type | LXC unprivileged, `nesting=1`, Debian 13, community-scripts `ct/debian.sh` |
| Network | `vmbr0`, `tag=50`, DHCP, IPv6 none; then UniFi IP reservation |
| Resources | 1 core, 256 MB RAM, 2 GB disk (local-zfs) |
| Extra packages | none: one static binary, its config and its state directory |

```sh
var_ctid=316 var_hostname=dev-pipelette var_vlan=50 var_cpu=1 var_ram=256 \
var_disk=2 var_unprivileged=1 var_nesting=1 var_net=dhcp var_ipv6_method=none \
var_ssh=no var_apt_cacher=no var_timezone=Europe/Paris mode=generated \
bash -c "$(curl -fsSL https://raw.githubusercontent.com/community-scripts/ProxmoxVE/main/ct/debian.sh)"
```

pipelette runs as a systemd service under its own unprivileged user,
never root: `AmbientCapabilities=CAP_NET_BIND_SERVICE` (ports < 1024),
`NoNewPrivileges`, `ProtectSystem=strict`, `ProtectHome`, `PrivateTmp`,
`PrivateDevices`, `StateDirectory=pipelette` (host keys, TLS cert),
`LogsDirectory=pipelette`. The CT's own admin SSH: none (use
`pct enter 316`), since pipelette owns port 22.

Plaintext protocols are acceptable because DEV is only reachable from DEV
and the VPN. No ozone or public publishing.

## Milestones

1. Repo skeleton, extension registries, config loader, session model,
   emulated line discipline, in-memory files, raw + small services,
   echo/menu/shell backends.
2. Telnet (full option negotiation), then SSH-2 on `x/crypto/ssh`: auth
   policy, channel requests, pty/shell/exec, forwarding, agent, legacy
   profile, SFTP, SCP.
3. Create CT 316, deploy, reserve IP, test with PuTTY from the VPN.
4. Telnets, rlogin, RFC 2217 with baud simulation, SOCKS and HTTP CONNECT.
5. SUPDUP, WebSocket, rsh/rexec.
6. TTerm: TN3270E, TN5250, the terminfo terminal types above,
   SEND-LOCATION, then Kermit, IND$FILE and FTP (see "TTerm coverage").
7. Docs: inventory row 316, operations change log, pipelette README.

The detailed order per package is at the end of
[MODULES.md](MODULES.md).

## Rollback

`pct stop 316 && pct destroy 316`, remove the UniFi reservation and the
inventory row. Nothing else in the infrastructure is touched.
