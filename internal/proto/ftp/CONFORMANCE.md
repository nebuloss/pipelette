# Conformance: ftp

Implements: **RFC 959** (File Transfer Protocol), **RFC 1123** section 4.1
(Requirements for Internet Hosts, FTP), **RFC 2389** (FEAT, OPTS),
**RFC 2428** (EPSV; EPRT refused), **RFC 3659** (SIZE, MDTM, REST STREAM,
MLST, MLSD, TVFS), **RFC 2640** (UTF-8 path names only). Server side only, on the session's in-memory files.
Not FTPS (RFC 4217).

Status legend: **done** (implemented, test named), **refused** (on purpose,
the reason given), **delegated** (handled by another component, named),
**n/a** (does not apply to a server), **todo**.

Tests are in `ftp_test.go` (a real server, `plugintest.Start`) and
`internal_test.go` (converters and parsers, with fuzzing).

| Section | Requirement | Status | Test |
|---|---|---|---|
| RFC 959 3.1.1.1 | TYPE A: NVT-ASCII, CR LF line ends on the wire | done: LF becomes CR LF on RETR, CR LF becomes LF on STOR | `TestRetrTypes`, `TestStorRetr`, `TestASCII`, `FuzzASCII` |
| RFC 959 3.1.1.3 | TYPE I: bytes unchanged | done | `TestStorRetr` |
| RFC 959 3.1.1.4 | TYPE L 8 | done, same as I | `TestRetrTypes` |
| RFC 959 3.1.1.2 | TYPE E (EBCDIC); format controls T and C | refused: 504 | `TestReplies` |
| RFC 959 3.1.2 | STRU F (default) | done | `TestReplies` |
| RFC 959 3.1.2 | STRU R, STRU P | refused: 504; the in-memory files have no records (RFC 1123 4.1.2.13 requires R only where the file system has records) | `TestReplies` |
| RFC 959 3.2 | passive data connection: the server listens, the client connects | done: PASV and EPSV, one connection, 30 s | `TestList` |
| RFC 959 3.2 | active data connection (PORT, default port 20) | refused: 502, pipelette opens no outgoing connection | `TestActiveRefused` |
| RFC 959 3.3 | the server closes the data connection at the end of a stream-mode transfer | done | `TestStorRetr` |
| RFC 959 3.4.1 | MODE S (default) | done | `TestReplies` |
| RFC 959 3.4 | MODE B, MODE C | refused: 504 | `TestReplies` |
| RFC 959 4.1.1 | USER, PASS: 331 then 230, 530 on failure; 503 PASS without USER; 202 PASS when signed in | done, against the server's accounts; an account without a password gets 230 straight after USER (RFC 959 4.1.1 allows USER alone), and a PASS sent anyway 202 | `TestSignIn`, `TestSignInRefused`, `TestNoPasswordAndAnonymous` |
| RFC 959 4.1.1 | ACCT | refused: 502, no account is ever asked for | `TestReplies` |
| RFC 959 4.1.1 | CWD 250, CDUP 200 (5.4) | done; XCWD, XCUP too | `TestDirectories` |
| RFC 959 4.1.1 | SMNT, REIN | refused: 502 | |
| RFC 959 4.1.1 | QUIT: 221, then close (after a transfer in progress) | done | `TestSignIn` |
| RFC 959 4.1.2 | PASV: 227 with h1,h2,h3,h4,p1,p2 | done; `passive_address` replaces the address | `TestList`, `TestPassiveOptions` |
| RFC 959 4.1.2 | TYPE, STRU, MODE: 200, 504 unsupported, 501 unknown | done | `TestReplies` |
| RFC 959 4.1.3 | RETR, STOR (replaces), APPE (creates if missing): 150, then 226; 425 without a data connection; 550 file unavailable; 552 quota | done | `TestRetrTypes`, `TestStorRetr` |
| RFC 959 4.1.3 | STOU | refused: 502 | |
| RFC 959 4.1.3 | ALLO: 202 when not needed | done | `TestReplies` |
| RFC 959 4.1.3 | REST then the transfer command; 350 | done, stream mode per RFC 3659 | `TestRest` |
| RFC 959 4.1.3 | RNFR 350, RNTO 250; RNTO only right after RNFR (503) | done; 553 when the target is refused | `TestRename` |
| RFC 959 4.1.3 | ABOR during a transfer: 426 then 226; without one: 226 | done | `TestAbort`, `TestReplies` |
| RFC 959 4.1.3 | DELE 250, RMD 250, MKD 257, PWD 257 | done; XMKD, XRMD, XPWD too; DELE refuses directories, RMD files | `TestDirectories` |
| RFC 959 4.1.3 | LIST: human-readable listing over the data connection | done: `ls -l` lines, `-a` shows dot files; 450 when missing | `TestList` |
| RFC 959 4.1.3 | NLST: names only | done; a `*`/`?` pattern in the last element is matched (mget) | `TestList` |
| RFC 959 4.1.3 | SITE | refused: 502, none defined | `TestReplies` |
| RFC 959 4.1.3 | SYST: 215 | done, `UNIX Type: L8` | `TestSignIn` |
| RFC 959 4.1.3 | STAT: 211 server status; 212/213 for a path; during a transfer, its progress | done | `TestStatus`, `TestDuringTransfer` |
| RFC 959 4.1.3 | HELP: 214 | done; `HELP cmd`, 502 for an unknown one | `TestFeatOpts` |
| RFC 959 4.1.3 | NOOP: 200 | done | `TestSignIn` |
| RFC 959 4.2 | reply format; multi-line replies `code-` ... `code ` | done | `TestSignIn` (banner), `TestFeatOpts` |
| RFC 959 5.3.1 | commands case-insensitive | done | `TestReplies` |
| RFC 959 5.4 | 530 for commands before sign-in; 500 unknown; 501 syntax; 502 not implemented | done | `TestSignIn`, `TestReplies` |
| RFC 959 App. II | 257 path in quotes, embedded quotes doubled | done | `TestDirectories` |
| RFC 1123 4.1.2.6 | MUST implement PASV | done | `TestList` |
| RFC 1123 4.1.2.7 | NLST returns names only, usable by mget | done | `TestList` |
| RFC 1123 4.1.2.10 | no assumption about read boundaries vs CR LF | done: a buffered line reader, bare LF accepted | `TestReadLine` |
| RFC 1123 4.1.2.11 | Telnet option negotiation on the control connection | done: refused (DONT / WONT); IAC IAC is a 0xFF byte | `TestTelnetControl`, `FuzzReadLine` |
| RFC 1123 4.1.2.12 | Telnet IP and Synch before ABOR | done: dropped, including the IAC left once the kernel takes out the urgent DM | `TestReadLine` |
| RFC 1123 4.1.2.13 | minimum implementation: TYPE A N, I, L 8; MODE S; STRU F (R where the file system has records); USER PASS ACCT PORT PASV TYPE MODE STRU RETR STOR APPE RNFR RNTO DELE CWD CDUP RMD MKD PWD LIST NLST SYST STAT HELP NOOP QUIT | done, except ACCT and PORT (502, see Deviations) | the tests above |
| RFC 1123 4.1.3.1 | the X forms (XCWD XCUP XPWD XMKD XRMD) | done | `TestDirectories` |
| RFC 1123 4.1.3.2 | idle timeout, configurable, at least 5 minutes | done: `idle_seconds`, default 900, 421 then close; before sign-in the server's login timeout applies | `TestIdle` |
| RFC 1123 4.1.3.3 | serve the control connection during a transfer (ABOR, STAT) | done; other commands wait for the transfer's end | `TestAbort`, `TestDuringTransfer` |
| RFC 2389 3 | FEAT: 211, one feature per line, each starting with a space | done | `TestFeatOpts` |
| RFC 2389 4 | OPTS: 200, 501 for an unknown command or option | done | `TestFeatOpts` |
| RFC 2428 2 | EPRT | refused: 502, as PORT | `TestActiveRefused` |
| RFC 2428 3 | EPSV: 229 `(\|\|\|port\|)`; `EPSV 1`/`EPSV 2`; 522 naming the supported protocol | done | `TestEPSV`, `TestList` |
| RFC 2428 4 | EPSV ALL: only EPSV afterwards | done: PASV 503 | `TestEPSV` |
| RFC 3659 2.3 | times in UTC, YYYYMMDDHHMMSS | done | `TestMachineListings` |
| RFC 3659 3 | MDTM: 213 time, 550 not a file | done | `TestMachineListings`, `TestStorRetr` |
| RFC 3659 4 | SIZE: 213, the size in the current TYPE | done: TYPE A counts the CR added per line | `TestRetrTypes`, `FuzzASCIIOffset` |
| RFC 3659 5 | REST STREAM: marker = octets in the data stream, then RETR or STOR; FEAT "REST STREAM" | done, in TYPE A too; 554 for a marker past the end | `TestRest`, `FuzzASCIIOffset` |
| RFC 3659 6 | TVFS: `/`-separated paths from one root | done | `TestDirectories` |
| RFC 3659 7.2 | MLST on the control connection: 250 multi-line, the entry on a line starting with a space | done | `TestMachineListings` |
| RFC 3659 7.2 | MLSD over the data connection; 501 for a file | done | `TestMachineListings` |
| RFC 3659 7.5 | facts type, size, modify, perm | done (`perm` from the mode bits and the directory's) | `TestMachineListings` |
| RFC 3659 7.8, 7.9 | FEAT MLST with `*` on the facts given; OPTS MLST selects them | done | `TestFeatOpts` |
| RFC 2640 | UTF-8 path names; FEAT UTF8; `OPTS UTF8 ON` | done: paths are bytes, the seeded names are UTF-8 | `TestList`, `TestFeatOpts` |

## Deviations

- **PORT and EPRT are refused with 502**, though RFC 1123 4.1.2.13 lists
  PORT in the minimum implementation: pipelette opens no outgoing
  connection (AGENTS.md, "Nothing reaches the host"). The reply says so
  and points to PASV and EPSV. EPRT gets 502, not RFC 2428's 522, which
  would claim that some other network protocol works.
- **ACCT is answered 502**, not RFC 959's 202 (superfluous): no account
  step exists.
- **Data connections come only from the control connection's IP**; any
  other is closed and logged, and the port keeps waiting (up to 30 s) for
  the right one (RFC 2577's advice against port stealing).
- **Three wrong passwords end the connection** after the third 530
  (RFC 2577 suggests limiting attempts).
- **TYPE A sends a CR LF already in the file unchanged**, adding CR only
  before a bare LF, so a file with DOS line ends arrives as it is rather
  than with CR CR LF.
- **STOR after REST truncates the file at the marker** and writes the
  data from there: a resumed upload is the rest of the file. APPE ignores
  a marker.
- **PASV on an IPv6 control connection** is 425 unless `passive_address`
  gives an IPv4 address: PASV can only express IPv4; EPSV works.
- **LIST and NLST read a leading `-word` as ls options** (`-a`, `-la`),
  as most servers do, so a path starting with `-` must be given with its
  directory (`./-starts-with-dash`).

## Interoperability notes

- curl 8 (EPSV, then PASV with `--disable-epsv`), Python 3 `ftplib`:
  listing, transfers in both types, REST (`curl -C`), SIZE and MDTM
  (`curl -I`), MLSD, rename and mkdir work. Active mode (`curl -P -`,
  `ftplib` `set_pasv(False)`) gets the 502 and fails, as intended.
- Clients send `OPTS UTF8 ON` (Windows) and `AUTH TLS` (FileZilla, lftp)
  first: the first gets 200, the second 502, and they go on in clear.
