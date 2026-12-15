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
| RFC 4777 5 | automatic sign-on (IBMRSEED, IBMSUBSPW password substitution) | refused: IBM's DES-based scheme would be home-made protocol cryptography (AGENTS.md); USER is used, the password is asked | |
| RFC 2877 | printer sessions (IBMIGNORE, IBMFONT...) | todo | |
| SA21-9247 | Clear Unit, Clear Unit Alternate (27x132) | done | `TestWide`, `TestNarrow` |
| SA21-9247 | Write To Display, SOH, SBA, SF (FFW, attribute, length), IC, RA | done | `TestPanelsRender` |
| SA21-9247 | display attributes 20 to 3F (colour, reverse, underline, blink, non-display) | done | `TestPanelsRender` |
| SA21-9247 | Read MDT Fields; inbound cursor, AID, SBA + data | done | `TestWide` |
| SA21-9247 | Write Structured Field 5250 Query; the reply's device type and model | done | `TestWide` |

## Deviations

- Accounts are matched as typed, then in lower case: IBM i names are
  upper case, pipelette's need not be.

## Interoperability notes

- No 5250 client was at hand when this was written (Debian 13 no longer
  ships tn5250): tested with a scripted client written from RFC 1205 and
  lib5250's behaviour. TTerm for Linux 2.1.2 is the first real client to
  try (docs/TTERM.md).
