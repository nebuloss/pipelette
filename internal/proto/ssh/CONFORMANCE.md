# Conformance: SSH

Implements: **RFC 4254** (connection protocol) and **RFC 4256**
(keyboard-interactive) policy, **RFC 4335** (break), **RFC 8160** (IUTF8),
on top of **golang.org/x/crypto/ssh**, which implements RFC 4250-4253,
RFC 4344, 4419, 5656, 6668, 8268, 8308, 8332, 8709, 8731,
draft-ietf-sshm-mlkem-hybrid-kex and OpenSSH strict key exchange. SFTP
and SCP have their own CONFORMANCE.md in `sftp/` and `scp/`.

Status legend as in `docs/templates/CONFORMANCE.md`; **delegated** means
x/crypto/ssh does it.

| Document / section | Requirement | Status | Test |
|---|---|---|---|
| RFC 4253 (transport), 4344, 4419, 5656, 6668, 8268, 8308, 8332, 8709, 8731, strict kex | version exchange, binary packets, algorithm negotiation, key exchange, key derivation, re-keying, host key signatures | delegated | `TestLegacyProfile`, all tests (every connection negotiates) |
| RFC 9142 | key exchange recommendations: SHA-1 kex SHOULD NOT | done: not in the `modern` profile, only in `legacy` | `TestLegacyProfile` |
| RFC 4253 4.2 | identification string | done: `server_version` option, checked to start with `SSH-2.0-` | `TestOptionErrors` |
| RFC 4252 5.1 | methods: password, publickey, keyboard-interactive, none (an account without a password nor keys; it also takes any password) | done (policy callbacks; "none" decided per user by NoClientAuthCallback) | `TestPasswordExec`, `TestPublicKeyAndAgent`, `TestNoneAndKeyboardInteractive`, `TestNoPasswordAndKeyOnly` |
| RFC 4252 5.4 | banner message | done: `banner` option | |
| RFC 4252 8 | password change request (SSH_MSG_USERAUTH_PASSWD_CHANGEREQ) | refused: x/crypto/ssh has no server API for it | |
| RFC 4252 9 | host-based authentication | refused (not offered) | |
| RFC 4256 | keyboard-interactive with several prompts | done: password, plus `extra_prompt` | `TestNoneAndKeyboardInteractive` |
| RFC 4254 5 | channels, windows, flow control | delegated | |
| RFC 4254 6.2 | pty-req: TERM, size in characters and pixels, encoded modes | done: TERM to the session, modes to the line discipline | `TestPtyShell` |
| RFC 4254 6.3 | x11-req | refused (no X server), recorded | |
| RFC 4254 6.4 | env | done: session environment, at most 64 a channel (more are refused) | `TestEnvBounded` |
| RFC 4254 6.5 | shell, exec, subsystem | done: backend, emulated shell commands, "sftp" | `TestPtyShell`, `TestPasswordExec` |
| RFC 4254 6.7 | window-change | done | `TestPtyShell` |
| RFC 4254 6.8 | xon-xoff | recorded (client side flow control is the client's) | |
| RFC 4254 6.9 | signal | done: session signal event (the shell's commands stop on INT) | |
| RFC 4254 6.10 | exit-status | done: status of the command, 0 for a shell | `TestPasswordExec` |
| RFC 4254 7.1 | tcpip-forward: reply with the port; forwarded-tcpip channels | done in-process: one channel back with a greeting, nothing listens | `TestRemoteForward` |
| RFC 4254 7.2 | direct-tcpip | done in-process: ports mapped to built-in services (23 to telnet by default, for "telnet through an SSH tunnel"), everything else "administratively prohibited" | `TestLocalForwardInProcess` |
| RFC 4254 8 | encoded terminal modes, TTY_OP_END, opcodes 160-255 stop parsing, 255 = disabled character | done | `TestPtyShell`, `TestModes` |
| RFC 8160 | IUTF8 (opcode 42) | done | `TestModes` |
| RFC 4335 | break request | done: session break event, logged with its length | |
| OpenSSH PROTOCOL 2.1 | keepalive@openssh.com answered with failure | done | |
| OpenSSH PROTOCOL.agent | auth-agent-req@openssh.com, auth-agent@openssh.com channel | done: public keys listed through x/crypto/ssh/agent, never a signature | `TestPublicKeyAndAgent` |
| OpenSSH PROTOCOL 2.5 | hostkeys-00@openssh.com | todo (x/crypto/ssh does not send it) | |

## Deviations

- Compression (`zlib@openssh.com`) is not offered: x/crypto/ssh only
  implements `none`.
- x11-req is refused rather than accepted, so clients do not wait for X11
  channels that would never come.
- Host key rotation is tested with a second listener using another
  `key_set`, since the server cannot push new keys (hostkeys-00).

## Interoperability notes

PuTTY sends `VERASE` = `^?` by default and `^H` when "Backspace key" is
Control-H; both reach the line discipline. Without a pty-req (`ssh -T`,
`plink -T`) the session has no echo and no output conversion, as on a
pipe.
