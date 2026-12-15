# Conformance: tn5250 (telnet block mode)

Implements: **RFC 1205** (5250 Telnet Interface), **RFC 2877** (5250
Telnet Enhancements) and **RFC 4777** (IBM's iSeries Telnet
Enhancements) for what the server receives, and **IBM SA21-9247** (5250
Functions Reference) for the data stream a test application needs. Text
is EBCDIC code page 037.

Status legend: **done** (implemented, test named), **refused** (on purpose,
the reason given), **delegated** (handled by another component, named),
**n/a** (does not apply to a server), **todo**.

| Section | Requirement | Status | Test |
|---|---|---|---|
| RFC 1205 2 | TERMINAL-TYPE IBM-5555-C01, IBM-3477-FC, IBM-3180-2, IBM-3179-2... | done (the types of RFC 1205, 2877 and 4777) | `TestWide`, `TestNarrow` |
| RFC 1205 2 | BINARY and EOR both ways | done: requested, the connection closed if refused | `TestWide` |
| RFC 1205 3 | GDS header: length, type 12A0, variable header (flags, opcode) | done | `TestRecord` |
| RFC 1205 3 | opcodes Put/Get (sent), No-op with ATN or SRQ flags (received) | done | `TestWide` |
| RFC 2877 / 4777 | NEW-ENVIRON USERVARs DEVNAME, KBDTYPE, CODEPAGE, CHARSET, IBM* | done: shown and logged; USER fills the sign-on | `TestWide` |
| RFC 4777 5 | automatic sign-on: the server seed (crypto/rand, 8 bytes) in `SEND USERVAR "IBMRSEED"<seed> USERVAR "IBMSUBSPW" USERVAR VAR`, asked once the 5250 block mode starts | done: a second SEND after the first NEW-ENVIRON exchange | `TestSeedRequest`, `TestAutoSignOnPlain` |
| RFC 4777 5 | plain-text password (IBMRSEED empty or zeros) checked against the account; the sign-on display skipped | done | `TestAutoSignOnPlain` |
| RFC 4777 5 | "if the password is not valid, the sign-on panel is not bypassed" | done: the sign-on display, its message giving the code | `TestAutoSignOnWrong` |
| RFC 4777 5.1, 5.2; bis-02 5.3 | DES (8 bytes), SHA-1 (20) and PBKDF2-HMAC-SHA-512 (64) password substitutes | done: computed (crypto/des, crypto/cipher CBC, crypto/sha1, crypto/sha256, crypto/sha512, crypto/pbkdf2), every published vector; told apart by length. Checked only for guest accounts, see Deviations | `TestPasswordSubstitutes`, `TestPasswordForm`, `TestAutoSignOnSubstituteGuest`, `TestAutoSignOnSubstituteHashed` |
| RFC 4777 5, 10 | IBMSENDCONFREC=YES: Startup Response Record before the first display (I902, I906, 0004) | done | `TestStartupResponse`, `TestAutoSignOn*` |
| RFC 2877 | printer sessions (IBMIGNORE, IBMFONT...) | todo | |
| SA21-9247 | Clear Unit, Clear Unit Alternate (27x132) | done | `TestWide`, `TestNarrow` |
| SA21-9247 | Write To Display, SOH, SBA, SF (FFW, attribute, length), IC, RA | done | `TestPanelsRender` |
| SA21-9247 | display attributes 20 to 3F (colour, reverse, underline, blink, non-display) | done | `TestPanelsRender` |
| SA21-9247 | Read MDT Fields; inbound cursor, AID, SBA + data | done | `TestWide` |
| SA21-9247 | Write Structured Field 5250 Query; the reply's device type and model | done | `TestWide` |

## Deviations

- **Password substitutes are not checked against accounts.** pipelette
  stores PBKDF2-SHA-256 hashes (internal/secret), and every RFC 4777
  substitute is computed from the clear password, so none can be checked
  against a stored hash. A substitute signs on to a guest account (any
  password accepted, as typed sign-ons do); for an account with a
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

## Interoperability notes

- No 5250 client was at hand when this was written (Debian 13 no longer
  ships tn5250): tested with a scripted client written from RFC 1205 and
  lib5250's behaviour. TTerm for Linux 2.1.2 is the first real client to
  try (docs/TTERM.md).
