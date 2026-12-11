# pipelette

A chatterbox for terminal emulators: one server that talks as many
terminal protocols as possible, so PuTTY and friends can be tested
against it. Everything behind the protocols is emulated (shell, files,
terminal), so a test password leaking over telnet gives access to
nothing.

Status: milestone 2 (telnet, SSH with SFTP and SCP, terminal types, test
menu). Next: the CT 316 deployment, then telnet over TLS, rlogin, serial
over telnet (RFC 2217) and proxies; see [PLAN.md](PLAN.md).

## Try it

```sh
go build -o pipelette ./cmd/pipelette
./pipelette list
cp pipelette.example.json pipelette.json      # passwords: change-me
./pipelette run -config pipelette.json -state ./state
```

Connect with PuTTY or any client (users `test` (shell), `menu` (test
menu), `echo` (hex dump), password `change-me`; `guest` needs none):

```sh
ssh -p 22 menu@host            # the test menu over SSH
ssh -p 2222 -o KexAlgorithms=diffie-hellman-group1-sha1 test@host   # legacy algorithms
sftp -P 22 test@host           # in-memory files; uploads vanish at logout
telnet host 23                 # full option negotiation
nc host 5002                   # raw TCP straight into the menu (vt100)
nc host 19                     # RFC 864 chargen
```

The example binds ports below 1024; run it as root for a quick test, or
change the ports. In production it runs as an unprivileged user with
`CAP_NET_BIND_SERVICE` (`deploy/pipelette.service`).

## What is there

| Listener `proto` | What |
|---|---|
| `ssh` | SSH-2 (Go team's x/crypto/ssh): password, keys, keyboard-interactive, pty, exec, SFTP, SCP, in-process forwarding, agent listing; `modern`, `legacy` or `custom` algorithms |
| `telnet` | RFC 854/855 with the Q method (RFC 1143) and 17 options: TTYPE, NAWS, TSPEED, NEW-ENVIRON, LINEMODE, ... |
| `raw` | raw TCP; login prompt, then a backend |
| `echo`, `discard`, `chargen`, `daytime`, `time` | RFC 862, 863, 864, 867, 868 |

Backends:

- `menu`: full-screen test menu. Test screens (attributes, 16/256/direct
  colours, DEC line drawing, double width and height lines, scrolling
  region, insert/delete, DECALN, UK character set, Unicode, ruler) drawn
  in the language of the session's terminal type (ansi, vt52, vt100,
  vt102, vt220, xterm, putty, linux: terminfo entries), a key inspector and
  terminal identification (device attributes).
- `shell`: emulated prompt (`help`, `info`, `stty`, `keys`, `chargen`,
  `ls`, `cat`...) on an in-memory file tree.
- `echo`: exact bytes back, or a hex dump.

`info` shows what the session negotiated; `stty` shows and changes the
emulated line discipline (POSIX termios), `keys` shows the bytes each key
sends.

## Install (CT 316 dev-pipelette)

```sh
useradd --system --no-create-home --shell /usr/sbin/nologin pipelette
install -m 0755 pipelette /usr/local/bin/pipelette
install -d -m 0750 -g pipelette /etc/pipelette
install -m 0640 -g pipelette pipelette.json /etc/pipelette/pipelette.json
install -m 0644 deploy/pipelette.service /etc/systemd/system/
systemctl daemon-reload && systemctl enable --now pipelette
```
