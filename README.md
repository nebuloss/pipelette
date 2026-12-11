# pipelette

A chatterbox for terminal emulators: one server that talks as many
terminal protocols as possible, so PuTTY and friends can be tested
against it. Everything behind the protocols is emulated (shell, files,
terminal), so a test password leaking over telnet gives access to
nothing.

Status: milestone 1 (core, raw TCP, small services, emulated shell).
Telnet and SSH come next; see [PLAN.md](PLAN.md).

## Try it

```sh
go build -o pipelette ./cmd/pipelette
./pipelette list
cp pipelette.example.json pipelette.json      # passwords: change-me
./pipelette run -config pipelette.json -state ./state
```

Connect with PuTTY, connection type **Raw**, port 5000 (user `test`), or:

```sh
nc localhost 5000          # login: test / change-me, then `help`
nc localhost 19            # RFC 864 chargen (^C to stop)
```

The example binds ports below 1024; run it as root for a quick test, or
change the ports. In production it runs as an unprivileged user with
`CAP_NET_BIND_SERVICE` (`deploy/pipelette.service`).

## What is there

| Listener `proto` | What |
|---|---|
| `raw` | raw TCP; login prompt, then a backend |
| `echo`, `discard`, `chargen`, `daytime`, `time` | RFC 862, 863, 864, 867, 868 |

Backends: `shell` (emulated prompt: `help`, `info`, `stty`, `keys`,
`chargen`, `ls`, `cat`... on an in-memory file tree) and `echo` (exact
bytes back, or a hex dump).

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
