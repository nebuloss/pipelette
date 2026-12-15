# TTerm for Linux against pipelette

TTerm (Turbosoft) is the second emulator pipelette has to test, after
PuTTY: ZeeOS ships it. This is what it can speak, read from the
2.1.2-12767 CentOS 8 RPM (its module table and its settings files), and
how much of it pipelette serves.
The plan that follows from it is in PLAN.md, "TTerm coverage".

## What TTerm speaks

| Kind | TTerm modules |
|---|---|
| Connections | `telnet`, `ssh`, `hpvt` (HP NS/VT), `serial` (a local COM port) |
| Telnet modes | NVT, IBM-3270 (TN3270 and TN3270E: LU name, associate, Express Logon Feature), IBM-5250 (TN5250, with the `IBMCURLIB`, `IBMIMENU`, `IBMPROGRAM`, `KBDTYPE`, `CODEPAGE`, `CHARSET`, `MSGQLIB`... environment variables) |
| Telnet options and settings | BINARY, LINEMODE, NAWS, TTYPE, NEW-ENVIRON, SEND-LOCATION (string, hex IP or decimal IP), break as IP, BRK, AO or SYNCH; CR as CR NUL, CR or CR LF; keepalive |
| Telnet security | "SSL" (TLS from the first byte; defaults SSL3 and TLS 1.0 on, TLS 1.1 and 1.2 off; client certificates PEM, DER, P12) or "SSH Tunnel" (telnet through an SSH local forward) |
| Proxies (telnet and SSH) | HTTP tunnel (CONNECT), SOCKS4, SOCKS4A, SOCKS5 |
| SSH | password, public key, keyboard-interactive, no authentication, forwarded credentials (Kerberos), FIPS 140-2 mode, keepalive, banner |
| File transfer | `ftp`, `sftp`/`scp`, `ind$file` (3270), `kermit` |
| Terminal types | ADDS Viewpoint, ADM11, ANSI, AT386, Data General, Liberty Freedom One, HP, IBM 3151, IBM 3164, IBM 3270, IBM 3287 printer, IBM 5250, ICL 7561, Linux, McDonnell Douglas P12, Prime PT25 and PT250S, QNX, SCO ANSI, Siemens 97801, Tandem T653X, Televideo 955, Unisys T27, Stratus V102, V103 and V105, DEC VT, ICL VT220 Plus, Bull VIP7800, Wang 2110, Wyse |

No rlogin, SUPDUP, raw TCP, rsh, RFC 2217 or WebSocket.

## Coverage

| TTerm feature | pipelette today | Planned |
|---|---|---|
| Telnet NVT, BINARY, LINEMODE, NAWS, TTYPE, NEW-ENVIRON | yes | |
| SSH: password, key, keyboard-interactive, none | yes | |
| SFTP, SCP | yes | |
| Telnet through an SSH tunnel | yes: port 23 forwards to telnet by default | |
| Telnet over TLS | yes: `transport: tls` (TLS 1.0 to 1.3, old suites included; SSL 3.0 refused, Go has none) | |
| SOCKS4/4A/5, HTTP CONNECT | yes: `socks`, `httpconnect`, to pipelette's own servers by port | |
| TN3270, TN3270E (RFC 1576, 2355) | yes: the telnet listener (sign-on, test panels, 3287 test page); tested with s3270 | |
| TN5250 (RFC 1205, 2877, 4777) | yes: the telnet listener (sign-on, automatic sign-on, test displays, IBM environment shown; printer sessions with a test job, checked with lp5250d) | substitute passwords sign on only to accounts without a password (pipelette keeps hashes) |
| SEND-LOCATION (RFC 779) | yes: recorded (`info`), hex or decimal IP decoded | |
| CHARSET (RFC 2066) | yes: answered when the client asks (not offered) | |
| Kermit | yes: the shell's `kermit -s` / `kermit -r` | checked with C-Kermit 10.0 over raw, telnet, SSH |
| IND$FILE | yes: DFT and CUT modes, from the 3270 menu's command line (telnet option `ind_file`) | checked with s3270 in both modes |
| FTP (RFC 959) | yes: passive only, on the session's files | checked with curl and ftplib |
| Serial | no (local port) | RFC 2217 with a virtual COM driver, already planned |
| HP NS/VT | yes: protocol `hpvt` (port 1570, and 1537 as a second server), character at a time | checked with freevt3k; recovered from TTerm and freevt3k |
| SSH GSSAPI (Kerberos) | no | not served: needs a Kerberos realm (DECISIONS.md) |
| Terminal types | ansi, vt52, vt100, vt102, vt220, xterm, putty, linux, and from ncurses: wy50, wy60, wy160, wyse-vp, hp2392, ibm3151, ibm3164, tvi955, adm11, d210, d211, att6386 (at386), scoansi, qnx, pt250, tandem653 (t653x), vp60 (addsvp60); written from manuals and ncurses, tested with TTerm: t27 (UNISYS-T27), vip7800, 97801, v103 (STRATUS-V103), v105, mcdp12 (MCDONNELL-DOUGLAS-P12), freedom100, icl7561 and wang2110 (both partial); 3270 and 5250 in their block modes | character mode only: T27, ICL 7561 and VIP7800 forms modes are not served |

The terminal types without a terminfo entry (Unisys T27, Bull VIP7800,
Siemens 97801, ICL 7561, Wang 2110, McDonnell Douglas P12, Liberty Freedom
One, Stratus V10x) have entries written for pipelette from the
manufacturers' manuals, ncurses and Terms entries and open-source
emulators. TTerm is a client they are tested with: where it differs from
a source, the source is followed and the difference is listed as a TTerm
quirk in internal/term/CONFORMANCE.md. Parts with no public source (most
of ICL 7561, some keys and replies) come from TTerm and say so
(DECISIONS.md).
