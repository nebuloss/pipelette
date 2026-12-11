# Configuration reference

pipelette reads one JSON file (`-config`, default
`/etc/pipelette/pipelette.json`). Parsing is strict: an unknown field is an
error, so a typo never goes unnoticed. Check a file without starting
anything:

```sh
pipelette check-config -config pipelette.json
```

`check-config` also builds every listener, so a wrong option of a
protocol, transport or backend is reported too. `pipelette.example.json`
is a complete example.

## Top level

```json
{
  "version": 1,
  "log": { ... },
  "files": { ... },
  "users": [ ... ],
  "listeners": [ ... ]
}
```

| Field | Meaning |
|---|---|
| `version` | must be `1` |
| `log.level` | `debug`, `info` (default), `warn`, `error`. `debug` logs every resize, telnet option and SSH request |
| `log.format` | `text` (default) or `json` |
| `log.file` | file to append to; standard error if absent |
| `files.quota_bytes` | bytes one session (one SSH connection) may upload into the in-memory files; default 64 MiB |

## Users

Accounts exist only in this file; pipelette never looks at the host's
accounts.

```json
{ "name": "test", "password": "pbkdf2-sha256$600000$...", "keys": ["ssh-ed25519 AAAA... me@pc"],
  "backend": "shell", "backend_options": { } }
```

| Field | Meaning |
|---|---|
| `name` | login name |
| `password` | a stored hash, never a clear password. Make one with `read -rs p; printf '%s\n' "$p" \| pipelette hash-password` |
| `guest` | `true`: any password (or none, over SSH) is accepted; no `password` then |
| `keys` | SSH public keys, one `authorized_keys` line each |
| `backend`, `backend_options` | what the user gets after login, unless the listener forces a backend; default `shell` |

A user needs a password, a key or `guest`.

## Listeners

```json
{ "name": "ssh", "proto": "ssh", "addr": ":22", "transport": "tcp",
  "options": { }, "transport_options": { },
  "backend": "", "backend_options": { },
  "term": { "default": "vt100" }, "max_conns": 32 }
```

| Field | Meaning |
|---|---|
| `name` | shown in logs; default `<proto>@<addr>` |
| `proto` | the protocol: see below, or `pipelette list` |
| `addr` | `host:port`; `:23` listens on every address |
| `transport` | `tcp` (default) |
| `options` | the protocol's options (below) |
| `backend` | forces a backend for everyone on this listener; otherwise the user's |
| `term.default` | TERM when the protocol carries none (raw TCP, SSH exec) |
| `max_conns` | concurrent connections; more are closed at once; default 32 |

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
| `forward_ports` | `{"7":"echo","9":"discard","13":"daytime","19":"chargen","37":"time"}` | which port a local forward may reach, and the built-in service behind it |
| `agent` | true | list the keys of a forwarded agent (never asks for a signature) |
| `sftp`, `scp` | true | file transfer on the in-memory files |
| `hostname` | `pipelette` | shell prompt name for SSH exec |

### `telnet`

| Option | Default | Meaning |
|---|---|---|
| `login` | true | ask a name and password; `false` needs `user` |
| `user` | | account used when `login` is false |
| `banner` | | text sent before the login prompt |
| `offer` | echo, sga, terminal-type, naws, terminal-speed, x-display-location, new-environ | options proposed at connection (names or aliases: `pipelette list`); `[]` proposes nothing. Options not offered are still accepted when the client asks, if the option allows it |
| `linemode` | false | also offer LINEMODE (RFC 1184) and TOGGLE-FLOW-CONTROL, for clients' local line editing |
| `negotiation_timeout_ms` | 1000 | how long to wait for answers before the login prompt, so TERM and USER are known; 0 does not wait |

### `raw`

| Option | Default | Meaning |
|---|---|---|
| `login` | true | ask a name and password; `false` needs `user` |
| `user` | | account used when `login` is false |
| `echo` | false | the server echoes (raw clients usually echo themselves) |
| `banner` | | text sent first |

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

### `echo`

| Option | Default | Meaning |
|---|---|---|
| `hex` | false | show a hex dump of each read instead of echoing (three ^D quit) |

## Command line

```text
pipelette run          -config FILE -state DIR   serve
pipelette check-config -config FILE -state DIR   validate
pipelette list                                   extensions and specifications
pipelette hash-password                          read a password on stdin
pipelette version
```

`-state` (default `/var/lib/pipelette`) holds generated host keys. The
service needs to write there and nowhere else.
