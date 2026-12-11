# Decisions

Every deviation from PLAN.md and MODULES.md, and every choice they leave
open, with the reason. Newest first.

## 2026-12-11: milestone 1

- **Module path `github.com/nebuloss/pipelette`**, like ozone.
- **No dependency yet.** `go.mod` is empty; `golang.org/x/crypto` comes
  with SSH (milestone 2), as planned.
- **The menu backend moves to milestone 2.** It draws test screens, which
  need the terminal profiles (`term/`), planned for milestone 2. Milestone
  1 has the `shell` and `echo` backends; `shell` is the default.
- **No `unix` transport yet.** Nothing needs it; tests use TCP on
  loopback.
- **Users only in the configuration.** Passwords are PBKDF2-SHA256 with
  600,000 iterations (OWASP 2023), stored as
  `pbkdf2-sha256$<iter>$<salt>$<key>`. An unknown name costs the same
  time as a wrong password. A `guest` user accepts any password.
- **Line discipline details** (`internal/ldisc`):
  - one canonical line per `Read`, as Linux does, so a reader never
    consumes the next line by accident;
  - input beyond 1 MiB unread is dropped and counted ("overruns"), like a
    tty buffer, rather than blocking: blocking would also stop ^C;
  - `_POSIX_VDISABLE` is 0 (Linux);
  - a signal character makes the next `Read` return `ErrInterrupted`
    once (the EINTR of a blocked read) and posts a session event, so
    commands that are busy writing notice it too.
- **Raw TCP newlines.** In canonical mode CR LF and a bare CR both end a
  line (as a telnet NVT does), so PuTTY (CR LF) and netcat (LF) both work;
  in raw mode the program sees the exact bytes. The server does not echo
  by default, since raw clients echo locally.
- **The file quota counts bytes written** by the session, not the net
  size of the tree: simple, and enough to stop a client filling memory.
- **Seeded files** include a 100 MiB text file and a 10 MiB binary file
  generated on read (not stored), and names that are awkward on purpose
  (backslash, quotes, 244 characters, Unicode, RTL).
- **Small services are TCP only** (the UDP variants of RFC 862-868 can
  come with a UDP transport).
- **systemd unit:** a static system user `pipelette` rather than
  `DynamicUser`, so the configuration can be `root:pipelette 0640`.
