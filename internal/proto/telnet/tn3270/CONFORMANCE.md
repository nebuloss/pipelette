# Conformance: tn3270 (telnet block mode and TN3270E option)

Implements: **RFC 1576** (TN3270 Current Practices) and **RFC 2355**
(TN3270 Enhancements): the wire. The 3270 data stream, the query
replies, the code page and IND$FILE are the device's,
`internal/form/ibm3270` (its CONFORMANCE.md); the tests named here run
a scripted terminal against a real server.

Status legend: **done** (implemented, test named), **refused** (on purpose,
the reason given), **delegated** (handled by another component, named),
**n/a** (does not apply to a server), **todo**.

| Section | Requirement | Status | Test |
|---|---|---|---|
| RFC 1576 | TERMINAL-TYPE IBM-3278-n / 3279-n (-E), IBM-DYNAMIC | done (the 3270 displays of `term.Profiles`, `term/res/profiles/ibm.json`, with their screens; the TN3270E device types are those and the 3287 printer) | `TestClassic` |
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
| IBM host only | telnet option `ibm` 3270: other terminal types told and disconnected | done | `TestIBMMode` |
| Binding | a display's session gets the record channel (TN3270E headers stripped and added here), signs on with the forms application's sign-on, and runs its backend; a backend that is no form application gives way to the forms one | done (`telnet.ServeBlock`, `form.Open`) | `TestClassic`, `TestBackendGivesWay` |
| Settings | telnet options `code_page` and `ind_file` passed to the device (`termio.Wire.Settings`) | done | `TestCodePage`, `TestIndFileMode` |

## Deviations

- A display's session runs its backend like any other
  (`plugin.Env.RunBackend`); what it shows is the forms application
  (internal/backend/forms), shared with the 5250 and with character
  terminals, on the 3270 device (`form/ibm3270`). The 3270's own panels
  are `internal/backend/forms/res/panels/3270/`. PF3 leaves a panel, PF12
  (Cancel) too; on the menu, X or 90 signs off.
- No SNA: there is no BIND, so screen sizes come from the device type and
  the Query Replies.

## Interoperability notes

- s3270 4.3: TN3270E by default; `N:` before the host forces classic
  TN3270. In both, it sends IBM-3278-n-E and answers the query.
  `Transfer()` in DFT mode, ASCII CRLF and binary, both directions:
  files arrive identical (9000 random bytes, text with CRLF). x3270
  leaves the last Close of the message channel unanswered: the host waits
  2 s for it, no more.
- s3270 4.3 in CUT mode (`ind_file: cut`; its query reply has a DDM
  reply, so `auto` gives it DFT): ASCII CRLF and binary, both directions,
  files identical (2617 bytes of text, 10024 bytes with every byte
  value); a missing file shows TRANS34. x3270 reports success when it
  acknowledges the complete frame, before the host has redrawn its
  screen: a script running transfers back to back must wait for the
  redraw (`Wait(2,Seconds)`), or the next command is typed into the
  frame's response field.
- ASCII mode: x3270 maps text through the host's IND$FILE ASCII table
  (`Remap=yes`), in DFT and CUT alike; pipelette stores the bytes it
  receives, so a few characters (brackets with some code pages) are
  stored as that table's bytes. They come back unchanged.
- TTerm for Linux 2.1.2: TN3270 and TN3270E with LU name, associate and
  Express Logon Feature options (docs/TTERM.md).
