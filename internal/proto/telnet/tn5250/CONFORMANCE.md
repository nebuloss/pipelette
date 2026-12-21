# Conformance: tn5250 (telnet block mode)

Implements: **RFC 1205** (5250 Telnet Interface), **RFC 2877** (5250
Telnet Enhancements) and **RFC 4777** (IBM's iSeries Telnet
Enhancements) for what the server receives, and **IBM SA21-9247** (5250
Functions Reference) for the data stream a test application needs. Text
is in the host's EBCDIC code page: telnet option `code_page`, 037 by
default (`TestCodePage`); the sign-on's password substitution and the
printer's SCS job stay in 037.

Status legend: **done** (implemented, test named), **refused** (on purpose,
the reason given), **delegated** (handled by another component, named),
**n/a** (does not apply to a server), **todo**.

| Section | Requirement | Status | Test |
|---|---|---|---|
| RFC 1205 2 | TERMINAL-TYPE IBM-5555-C01, IBM-3477-FC, IBM-3180-2, IBM-3179-2... | done (the types of RFC 1205, 2877 and 4777: the 5250 displays of `term.Profiles`, `term/res/profiles/ibm.json`, with their screens) | `TestWide`, `TestNarrow` |
| RFC 1205 2 | BINARY and EOR both ways | done: requested, the connection closed if refused | `TestWide` |
| RFC 1205 3 | GDS header: length, type 12A0, variable header (flags, opcode) | done | `TestRecord` |
| RFC 1205 3 | opcodes Put/Get (sent), No-op with ATN or SRQ flags (received) | done | `TestWide` |
| RFC 2877 / 4777 | NEW-ENVIRON USERVARs DEVNAME, KBDTYPE, CODEPAGE, CHARSET, IBM* | done: shown and logged; USER fills the sign-on | `TestWide` |
| RFC 4777 5 | automatic sign-on: the server seed (crypto/rand, 8 bytes) in `SEND USERVAR "IBMRSEED"<seed> USERVAR "IBMSUBSPW" USERVAR VAR`, asked once the 5250 block mode starts | done: a second SEND after the first NEW-ENVIRON exchange | `TestSeedRequest`, `TestAutoSignOnPlain` |
| RFC 4777 5 | plain-text password (IBMRSEED empty or zeros) checked against the account; the sign-on display skipped | done | `TestAutoSignOnPlain` |
| RFC 4777 5 | "if the password is not valid, the sign-on panel is not bypassed" | done: the sign-on display, its message giving the code | `TestAutoSignOnWrong` |
| RFC 4777 5.1, 5.2; bis-02 5.3 | DES (8 bytes), SHA-1 (20) and PBKDF2-HMAC-SHA-512 (64) password substitutes | done: computed (crypto/des, crypto/cipher CBC, crypto/sha1, crypto/sha256, crypto/sha512, crypto/pbkdf2), every published vector; told apart by length. Checked only for accounts without a password, see Deviations | `TestPasswordSubstitutes`, `TestPasswordForm`, `TestAutoSignOnSubstituteGuest`, `TestAutoSignOnSubstituteHashed` |
| RFC 4777 5, 10 | IBMSENDCONFREC=YES: Startup Response Record before the first display (I902, I906, 0004) | done | `TestStartupResponse`, `TestAutoSignOn*` |
| RFC 2877 8, RFC 4777 9 | printer terminal types IBM-3812-1, IBM-5553-B01; BINARY, EOR and TERMINAL-TYPE | done: a printer session; another IBM type with printer USERVARs is a printer refused (8903) | `TestPrinter`, `TestIsPrinter` |
| RFC 2877 7, RFC 4777 8 | printer USERVARs DEVNAME, IBMIGCFEAT, IBMMSGQNAME, IBMMSGQLIB, IBMFONT, IBMFORMFEED, IBMTRANSFORM, IBMMFRTYPMDL, IBMPPRSRC1/2, IBMENVELOPE, IBMASCII899, IBMWSCSTNAME, IBMWSCSTLIB | done: session facts `tn5250.printer.<name>` (the binary ones in hexadecimal), logged, shown on the test job | `TestPrinter` |
| RFC 2877 7, RFC 4777 8 | values: names of 10 characters at most, IBMFORMFEED C/U/A, IBMTRANSFORM and IBMASCII899 1/0, IBMIGCFEAT 2424x0, the paper source and envelope tables | done: 8925 (creation of device failed) otherwise | `TestPrinterRefused` |
| RFC 2877 8 | DBCS with host print transform makes a 3812: IBM-5553-B01 with IBMTRANSFORM=1 | done: 8903 (device not valid for session) | `TestPrinterRefused` |
| RFC 2877 9, RFC 4777 10 | Startup Response Record: I902 with the device name (DEVNAME, or PRTnnnn generated) and system PIPELETT | done (the record of signon.go) | `TestStartupResponse`, `TestPrinter`, `TestPrinterTransform` |
| RFC 2877 9.3 | I901 (less function than the source device) | done: host print transform asked (IBMTRANSFORM=1), not done: the job stays SCS | `TestPrinterTransform` |
| RFC 2877 9.3, 6 | 8902 device not available: a DEVNAME in use by another printer session | done; then the connection is closed (no DEVNAME retry) | `TestPrinterInUse` |
| RFC 2877 10 | print records: header 12A0, data flow 0101, LL 0A, flags (first of chain), opcode 01 Print, zeros to LL, then the data | done: a test job in SCS, 512 bytes a record | `TestPrintRecord`, `TestPrinter` |
| RFC 2877 10.2 | each print record waits for the printer's print complete (opcode 01); error and intervention flags | done: an error drops the job, both logged | `TestPrinter` |
| RFC 2877 10.3 | job end: the null print record (17 bytes, last of chain, one 00 byte), acknowledged | done | `TestPrintRecord`, `TestPrinter` |
| RFC 2877 10 | Clear Print Buffers (opcode 02) | n/a: no job is cancelled from the host | |
| RFC 2877 11 | the session stays open between jobs | done: idle until the printer leaves; `print_repeat_s` sends the job again | `TestPrinter`, `TestPrinterRepeat` |
| GA27-3832 (SCS) | NL, CR, LF, FF, HT, AVPP, AHPP, SIC, SHF, SVF, SLD, SCD, SGEA, transparent | done: written by and read back with internal/ibm/scs | `TestWriter`, `TestDecode`, `TestJobRenders` |
| SA21-9247 | Clear Unit, Clear Unit Alternate (27x132) | done | `TestWide`, `TestNarrow` |
| SA21-9247 | Write To Display, SOH, SBA, SF (FFW, attribute, length), IC, RA | done | `TestPanelsRender` |
| SA21-9247 | display attributes 20 to 3F (colour, reverse, underline, blink, non-display) | done | `TestPanelsRender` |
| SA21-9247 | Read MDT Fields; inbound cursor, AID, SBA + data | done | `TestWide` |
| SA21-9247 | Write Structured Field 5250 Query; the reply's device type and model | done | `TestWide` |

## Deviations

- What a display shows is the forms application (internal/backend/forms),
  shared with the 3270 and with character terminals: this package is its
  form terminal (`form.Terminal`: panels rendered as Write To Display,
  AIDs and the Attention and System Request flags read back as keys and
  named fields). Automatic sign-on stays here and runs first; the
  application starts with the user signed on, or shows its sign-on
  display with the RFC 4777 message. The 5250's own panels are
  `internal/backend/forms/res/panels/5250/`. F3 and F12 leave a display;
  on the menu, 90 (or X) signs off.
- **Password substitutes are not checked against accounts.** pipelette
  stores PBKDF2-SHA-256 hashes (internal/secret), and every RFC 4777
  substitute is computed from the clear password, so none can be checked
  against a stored hash. A substitute signs on to an account without a
  password (any password accepted, as typed sign-ons do; the check fact
  is "no password"); for an account with a
  password the server answers I906 ("automatic sign-on requested, but not
  allowed; a sign-on screen will be coming") and shows the sign-on
  display. The plain-text form is checked like a typed password. The
  session facts `tn5250.auto-signon.server-seed`, `.client-seed`,
  `.substitute`, `.form`, `.user`, `.check` and `tn5250.auto-signon` (the
  code) let a tester recompute what the client sent.
- **Codes.** A refused automatic sign-on, unknown user included, answers
  0004, as draft-garvey-networking-rfc4777bis-02 10.4 does (it deprecates
  RFC 4777's 0002, user unknown). The Startup Response Record's system
  name is PIPELETT, its device the client's DEVNAME or QPADEV0001.
- **Server seed bytes.** The seed travels unquoted inside a variable name
  (RFC 4777's traces), so its bytes are drawn from crypto/rand without
  NEW-ENVIRON's type codes 0 to 3 (about 63.8 bits of randomness).
- **Seed asked late.** IBM i puts the seed in its first SEND; pipelette's
  NEW-ENVIRON option is shared by every terminal, so the 5250 block mode
  asks again, with the seed, once the terminal type is known (RFC 1572
  lets the server send SEND at any time).
- **IBMRSEED and IBMSUBSPW are not kept as sent in the environment**: the
  session shows IBMRSEED in hexadecimal and IBMSUBSPW as its length; the
  value stays on the telnet connection (logs, the admin UI and the
  shell's `env` never see a password).

- Accounts are matched as typed, then in lower case: IBM i names are
  upper case, pipelette's need not be.

- **Printer sessions.** No host print transform: with IBMTRANSFORM=1 the
  start-up answer is I901 and the job is SCS all the same. A DEVNAME in
  use answers 8902 and closes, without RFC 2877 section 6's DEVNAME retry.
  A printer without DEVNAME gets PRTnnnn. The system name is PIPELETT
  (eight characters). Print-complete records are taken whatever their
  data flow bytes: lp5250d sends 0012, not the RFC's 0102.

## Interoperability notes

- No 5250 client was at hand when this was written (Debian 13 no longer
  ships tn5250): tested with a scripted client written from RFC 1205 and
  lib5250's behaviour. TTerm for Linux 2.1.2 is the first real client to
  try (docs/TTERM.md).
- Printer sessions: tn5250's lp5250d (github.com/tn5250/tn5250, commit
  b8448fe) built from source prints the test job through scs2ascii:
  text, ruler, line 50, the form feed and code page 037 (in ISO-8859-1)
  as expected; a second lp5250d with the same DEVNAME logs "8902 : Device
  not available." and exits; print_repeat_s gives it one spool file a job.
