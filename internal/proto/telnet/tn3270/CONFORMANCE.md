# Conformance: tn3270 (telnet block mode and TN3270E option)

Implements: **RFC 1576** (TN3270 Current Practices), **RFC 2355** (TN3270
Enhancements), **IBM GA23-0059** (3270 Data Stream Programmer's
Reference) for what a test application needs, and code page 037.

Status legend: **done** (implemented, test named), **refused** (on purpose,
the reason given), **delegated** (handled by another component, named),
**n/a** (does not apply to a server), **todo**.

| Section | Requirement | Status | Test |
|---|---|---|---|
| RFC 1576 | TERMINAL-TYPE IBM-3278-n / 3279-n (-E), IBM-DYNAMIC | done | `TestClassic` |
| RFC 1576 | BINARY and EOR in both directions before 3270 data | done: requested, the connection closed if refused | `TestClassic` |
| RFC 1576 | records ended by IAC EOR, IAC doubled | done (telnet record mode) | `TestClassic` |
| RFC 2355 3 | DO TN3270E by the server; WILL by the client | done (default offer) | `TestEnhanced` |
| RFC 2355 5.1 | SEND DEVICE-TYPE; DEVICE-TYPE REQUEST [CONNECT/ASSOCIATE]; IS ... CONNECT name | done; a name is given when none is asked (PIPEnnnn) | `TestEnhanced` |
| RFC 2355 5.1 | REJECT REASON INV-DEVICE-TYPE, INV-NAME | done | `TestRejectDevice` |
| RFC 2355 7 | FUNCTIONS REQUEST, IS; counter-proposal with a subset | done: RESPONSES, SYSREQ, and SCS-CTL-CODES for printers | `TestEnhanced`, `TestPrinter` |
| RFC 2355 8 | the five-byte header: data type, request and response flags, sequence number | done; outbound 3270-DATA with NO-RESPONSE | `TestEnhanced` |
| RFC 2355 8 | RESPONSE records from the client | done: read and logged | |
| RFC 2355 8 | BIND-IMAGE, UNBIND, SSCP-LU-DATA | refused: no SNA host; BIND-IMAGE is declined in FUNCTIONS | |
| RFC 2355 10 | 3287 printer, SCS-DATA and PRINT-EOJ | done: a test page | `TestPrinter` |
| RFC 2355 | Express Logon Feature (RFC 2355 extension) | n/a: logged as a fact if asked; signing on is the panel's | |
| GA23-0059 | Erase/Write, Erase/Write Alternate, WCC | done | `TestClassic` |
| GA23-0059 | SF, SFE (colour, highlighting), SBA, IC, RA | done | `TestPanelsRender` |
| GA23-0059 | 12-bit and 14-bit addresses | done | `TestAddresses` |
| GA23-0059 | Read Modified answers (AID, cursor, SBA + data), short reads | done | `TestClassic` |
| GA23-0059 | Read Partition Query; Query Replies (Usable Area, Color, Highlighting, Implicit Partition) | done, for -E and DYNAMIC | `TestEnhanced` |
| CP037 | EBCDIC to Unicode | done (`cp037.txt`) | `TestEBCDIC` |
| IND$FILE (x3270 `ft_dft.c`) | DFT structured fields D0: open FT:DATA / FT:MSG, data insert, get, close, end-of-file error | done, on the session's file system; ASCII CRLF converted on the host side, binary unchanged | `TestIndFile`, `TestParseIndFile`, s3270 |
| IND$FILE | CUT mode (data through the screen buffer) | refused: DFT only; every emulator that queries the DDM reply takes DFT | |

## Deviations

- The application uses Erase/Write Alternate for every panel, so models
  3 to 5 (and IBM-DYNAMIC's query size) get their whole screen.
- IND$FILE has no published specification; the formats are those of
  x3270's emulator side, the reference implementation. The command is
  typed on the menu's Option line (TSO or CMS syntax), and file names are
  paths in the session's file system, tried as typed, then in lower case.
- No SNA: there is no BIND, so screen sizes come from the device type and
  the Query Replies.

## Interoperability notes

- s3270 4.3: TN3270E by default; `N:` before the host forces classic
  TN3270. In both, it sends IBM-3278-n-E and answers the query.
  `Transfer()` in DFT mode, ASCII CRLF and binary, both directions:
  files arrive identical (9000 random bytes, text with CRLF). x3270
  leaves the last Close of the message channel unanswered: the host waits
  2 s for it, no more.
- TTerm for Linux 2.1.2: TN3270 and TN3270E with LU name, associate and
  Express Logon Feature options (docs/TTERM.md).
