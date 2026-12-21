# Conformance: ibm3270 (the 3270 display, a form terminal)

Implements: **IBM GA23-0059** (3270 Data Stream Programmer's Reference)
for what a test application needs, code page 037 and the host's code
pages, and IND$FILE (DFT and CUT, as x3270's emulator side reads them).
The wire (TN3270, TN3270E) is `internal/proto/telnet/tn3270`. Tests
named `TestDevice*`, `TestAddresses`, `TestEBCDIC`, `TestPanelsRender`,
`TestParseIndFile`, `TestCut*` (but `TestIndFileCut*`) are this package's,
on a scripted record channel; the others are tn3270's, a scripted
terminal against a real server.

Status legend: **done** (implemented, test named), **refused** (on purpose,
the reason given), **delegated** (handled by another component, named),
**n/a** (does not apply to a server), **todo**.

| Section | Requirement | Status | Test |
|---|---|---|---|
| GA23-0059 | Erase/Write, Erase/Write Alternate, WCC | done | `TestClassic` |
| GA23-0059 | SF, SFE (colour, highlighting), SBA, IC, RA | done | `TestPanelsRender` |
| GA23-0059 | 12-bit and 14-bit addresses | done | `TestAddresses` |
| GA23-0059 | Read Modified answers (AID, cursor, SBA + data), short reads | done | `TestClassic` |
| GA23-0059 | Read Partition Query; Query Replies (Usable Area, Color, Highlighting, Implicit Partition) | done, for -E and DYNAMIC | `TestEnhanced` |
| CP037 | EBCDIC to Unicode | done (`cp037.txt`) | `TestEBCDIC` |
| Code pages | the host's page, telnet option `code_page` (037, 273...1149, `internal/ibm/ebcdic`) for screens and fields read back; IND$FILE CUT stays 037 | done | `TestCodePage` |
| IND$FILE (x3270 `ft_dft.c`) | DFT structured fields D0: open FT:DATA / FT:MSG, data insert, get, close, end-of-file error | done, on the session's file system; ASCII CRLF converted on the host side, binary unchanged | `TestIndFile`, `TestParseIndFile`, s3270 |
| IND$FILE (x3270 `ft_cut.c`, `ft_cut_ds.h`) | CUT mode: Erase/Write frames marked by a skip field at 1919; control (start 8181, complete 8189, abort 8194/8198 with the message), data request, data, retransmit; 6-bit sequence, checksum and length; the four translation quadrants; end of file `5C A9` | done, both directions, ASCII CRLF and binary; chosen when the query reply has no DDM reply, or by the listener's `ind_file` | `TestIndFileCut`, `TestCutTrace`, `TestCutCoding`, s3270 |
| IND$FILE CUT | the terminal's PF1 (and CLEAR, PA2) asks for a frame again; PF2 aborts | done: the frame is sent again (5 times at most); PF2 is answered with an abort frame | `TestIndFileCut` |
| IND$FILE CUT | a bad answer to a data request (sequence, length, checksum) | done: a retransmit frame ('<') asks for it again, 5 times at most, then a transmission-error abort | `TestIndFileCut` |
| IND$FILE | a terminal that stops answering | done: 30 s per frame, then the menu with the error | `TestIndFileCutStall` |
| Device | the screen from the terminal type's entry (`term.Profiles`: alternate size, colour, -E, DYNAMIC); Query Replies for -E and DYNAMIC; AIDs as form keys; the wire's facts on the Terminal panel | done | `TestDeviceQuery`, `TestDeviceShowRead` |

## Deviations

- This package is the forms application's form terminal
  (`form.Terminal`: panels rendered in the 3270 data stream, AIDs read
  back as keys and named fields) and adds IND$FILE to its command line
  (`form.Hooker`, `form.Hooks.Command`). It knows nothing of telnet: it
  reads and writes the session's record channel (`termio.Channel`).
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

## Interoperability notes

See `internal/proto/telnet/tn3270/CONFORMANCE.md`: s3270 and TTerm were
tried through the telnet wire, IND$FILE DFT and CUT included.
