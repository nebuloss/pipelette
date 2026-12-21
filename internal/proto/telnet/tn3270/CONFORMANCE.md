# Conformance: tn3270 (telnet block mode and TN3270E option)

Implements: **RFC 1576** (TN3270 Current Practices), **RFC 2355** (TN3270
Enhancements), **IBM GA23-0059** (3270 Data Stream Programmer's
Reference) for what a test application needs, and code page 037.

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
| GA23-0059 | Erase/Write, Erase/Write Alternate, WCC | done | `TestClassic` |
| GA23-0059 | SF, SFE (colour, highlighting), SBA, IC, RA | done | `TestPanelsRender` |
| GA23-0059 | 12-bit and 14-bit addresses | done | `TestAddresses` |
| GA23-0059 | Read Modified answers (AID, cursor, SBA + data), short reads | done | `TestClassic` |
| GA23-0059 | Read Partition Query; Query Replies (Usable Area, Color, Highlighting, Implicit Partition) | done, for -E and DYNAMIC | `TestEnhanced` |
| CP037 | EBCDIC to Unicode | done (`cp037.txt`) | `TestEBCDIC` |
| Code pages | the host's page, telnet option `code_page` (037, 273...1149, `internal/ibm/ebcdic`) for screens and fields read back; IND$FILE CUT stays 037 | done | `TestCodePage` |
| IBM host only | telnet option `ibm` 3270: other terminal types told and disconnected | done | `TestIBMMode` |
| IND$FILE (x3270 `ft_dft.c`) | DFT structured fields D0: open FT:DATA / FT:MSG, data insert, get, close, end-of-file error | done, on the session's file system; ASCII CRLF converted on the host side, binary unchanged | `TestIndFile`, `TestParseIndFile`, s3270 |
| IND$FILE (x3270 `ft_cut.c`, `ft_cut_ds.h`) | CUT mode: Erase/Write frames marked by a skip field at 1919; control (start 8181, complete 8189, abort 8194/8198 with the message), data request, data, retransmit; 6-bit sequence, checksum and length; the four translation quadrants; end of file `5C A9` | done, both directions, ASCII CRLF and binary; chosen when the query reply has no DDM reply, or by the listener's `ind_file` | `TestIndFileCut`, `TestCutTrace`, `TestCutCoding`, s3270 |
| IND$FILE CUT | the terminal's PF1 (and CLEAR, PA2) asks for a frame again; PF2 aborts | done: the frame is sent again (5 times at most); PF2 is answered with an abort frame | `TestIndFileCut` |
| IND$FILE CUT | a bad answer to a data request (sequence, length, checksum) | done: a retransmit frame ('<') asks for it again, 5 times at most, then a transmission-error abort | `TestIndFileCut` |
| IND$FILE | a terminal that stops answering | done: 30 s per frame, then the menu with the error | `TestIndFileCutStall` |

## Deviations

- What a display shows is the forms application (internal/backend/forms),
  shared with the 5250 and with character terminals: this package is its
  form terminal (`form.Terminal`: panels rendered in the 3270 data
  stream, AIDs read back as keys and named fields) and adds IND$FILE to
  its command line (`form.Hooks.Command`). The 3270's own panels are
  `internal/backend/forms/res/panels/3270/`. PF3 leaves a panel, PF12
  (Cancel) too; on the menu, X or 90 signs off.
- The application uses Erase/Write Alternate for every panel, so models
  3 to 5 (and IBM-DYNAMIC's query size) get their whole screen.
- IND$FILE has no published specification; the formats are those of
  x3270's emulator side, the reference implementation. The command is
  typed on the menu's Option line (TSO or CMS syntax), and file names are
  paths in the session's file system, tried as typed, then in lower case.
- IND$FILE CUT mode: no IBM description exists. The layout is what
  x3270's emulator side reads, and the frames the host sends are byte
  for byte those of a VM/CMS host in x3270's trace `ft_cut.trc`
  (`testdata/ft_cut.hex`). What a host does on a bad checksum or a PF1 is
  not in the trace: the retransmit frame ('<') has the data request's
  layout here, and x3270 aborts on it rather than send again. Each data
  frame the host sends starts with a quadrant selector, so it decodes the
  same when sent again. CUT needs the 24x80 default screen: frames are
  Erase/Write; a terminal whose query gives another default size gets an
  error instead.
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
