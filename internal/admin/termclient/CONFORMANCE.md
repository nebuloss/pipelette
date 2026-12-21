# Conformance: termclient (the admin UI's terminal, client side)

## IBM 3270 display

Implements: **RFC 1576** (TN3270 Current Practices), **RFC 2355**
(TN3270 Enhancements) without functions, **IBM GA23-0059** (3270 Data
Stream Programmer's Reference) for a display: `tn3270.go`, on the
block-mode core of `block.go` (screen, local field editing, telnet
records, the event loop).

Status legend: **done** (implemented, test named), **refused** (on purpose,
the reason given), **delegated** (handled by another component, named),
**n/a** (does not apply to a client), **todo**.

| Section | Requirement | Status | Test |
|---|---|---|---|
| RFC 1576 | TERMINAL-TYPE IBM-3278-n / IBM-3279-n (n 2 to 5, -E), IBM-DYNAMIC | done | `TestTN3270Classic`, `TestTN3270Model5` |
| RFC 1576 | BINARY and EOR both ways; records ended by IAC EOR, IAC doubled | done (`block.go`, `telnetRecords`) | `TestTN3270Classic` |
| RFC 2355 3 | WILL TN3270E when the server asks | done | `TestTN3270Enhanced` |
| RFC 2355 5.1 | DEVICE-TYPE REQUEST with the terminal type, no LU name asked; the LU name the server gives shown on the information line | done | `TestTN3270Enhanced` |
| RFC 2355 5.1 | DEVICE-TYPE REJECT | done: WONT TN3270E, the session goes on in classic TN3270 | |
| RFC 2355 7 | FUNCTIONS REQUEST | done: none asked; a counter-proposal is answered IS with none | `TestTN3270Enhanced` |
| RFC 2355 8 | the five-byte header; 3270-DATA records applied, other data types skipped; inbound 3270-DATA numbered | done | `TestTN3270EHeader`, `TestTN3270Enhanced` |
| RFC 2355 | RESPONSES, BIND-IMAGE, SYSREQ, SCS-CTL-CODES functions; printers (IBM-3287) | refused: a display needs none of them | |
| GA23-0059 3 | Write, Erase/Write, Erase/Write Alternate, Erase All Unprotected, Read Buffer, Read Modified, Read Modified All, Write Structured Field; local (F1 F5 7E 6F F2 F6 6E F3) and SNA (01 05 0D 0F 02 06 0E 11) codes | done | `TestWriteOrders`, `TestReadModified`, `TestReadBuffer`, `TestEraseAllUnprotected`, `TestQueryReplies` |
| GA23-0059 3 | WCC: reset MDT (before the orders), keyboard restore (unlock, AID reset), sound alarm (BEL to the browser) | done | `TestWriteOrders`, `TestWriteMoreOrders` |
| GA23-0059 3 | WCC reset, start printer, printer formatting | n/a: no partitions beyond the implicit one, no printer | |
| GA23-0059 4 | SF, SFE (basic attribute, colour, highlighting), SBA, SA, MF, IC, PT (nulls after characters), RA, EUA, GE | done | `TestWriteOrders`, `TestWriteMoreOrders`, `TestProgramTab` |
| GA23-0059 4 | 12-bit and 14-bit addresses (14-bit read always; 12-bit sent, as every model's buffer is under 4096) | done | `TestAddresses3270` |
| GA23-0059 4 | an address outside the buffer, an order cut short | done: the record is refused there, the error shown | `TestBadRecords` |
| GA23-0059 5 | field attributes: protected, numeric, normal / intensified / non-display, MDT; the MDT set when the operator changes a field | done | `TestWriteOrders`, `TestReadModified` |
| GA23-0059 5 | numeric fields take digits, sign, comma, period and space only (the numeric lock feature) | done (`fieldedit`) | `TestTN3270Classic` |
| GA23-0059 5 | colours F1 to F7 (F0 as white), highlighting F1 blink, F2 reverse, F4 underline; the 3279's base colours for fields without colour | done | `TestTN3270Colours`, `TestWriteOrders` |
| GA23-0059 6 | Read Modified: AID, cursor, SBA and data (nulls left out) of every field with MDT on; an unformatted screen's data whole | done | `TestReadModified` |
| GA23-0059 6 | short reads for CLEAR and PA1 to PA3; Read Modified All sends the fields anyway | done | `TestReadModified`, `TestTN3270Classic` |
| GA23-0059 6 | CLEAR blanks the screen at its default size before it is sent | done | `TestReadModified` |
| GA23-0059 6 | Read Buffer: every position, attributes as SF | done | `TestReadBuffer` |
| GA23-0059 5 | Read Partition Query and Query List: Summary, Usable Area, Color (3279 and IBM-DYNAMIC: eight pairs), Highlighting, Reply Modes, Implicit Partition (24x80 and the model's alternate size) | done | `TestQueryReplies`, `TestTN3270Enhanced` |
| GA23-0059 5 | Read Partition (Read Buffer, Read Modified, Read Modified All), Erase/Reset, Outbound 3270DS | done | `TestStructuredFields` |
| GA23-0059 5 | Set Reply Mode (character mode), other structured fields, IND$FILE (D0) | refused: ignored; reads are in field mode | |
| GA23-0059 | screen sizes: 24x80 default; alternate 24x80, 32x80, 43x80, 27x132 for models 2 to 5 | done | `TestQueryReplies`, `TestTN3270Model5` |

## Deviations

- IBM-DYNAMIC takes the largest model size that fits the browser's
  terminal when the session starts (24x80 at least), and reports it as
  the alternate size in the Usable Area and Implicit Partition replies.
- SYSREQ sends its AID (F0) alone, as a short read, not the test request
  read header: TN3270E's SYSREQ function is not asked, and the server
  reads F0 as SYSREQ.
- ATTN has no AID: it is a telnet command (IAC IP) the block core does
  not send; the information line says the key is not on the terminal.
- GE (graphic escape): the character is shown as the host's code page
  has it; the APL and line-drawing set (code page 310) is not mapped,
  and Read Buffer returns it without GE.
- Insert mode and the cursor's place in a field follow the local field
  editor (`fieldedit`): a host write restarts editing, with the cursor
  where the host left it.

## Interoperability notes

- pipelette's own TN3270 server (`internal/proto/telnet/tn3270`) with the
  forms application: sign-on, menu, fields, colours, keys, terminal and
  whole-screen panels, classic and TN3270E, models 2 and 5 and
  IBM-DYNAMIC (`tn3270_test.go`).
