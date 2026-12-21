# Conformance: termclient (the admin UI's terminal, client side)

The web terminal has the server's layers (`client.go`,
docs/ARCHITECTURE.md "Terminal types and device binding"): client
protocols by name (`telnet`, `ssh`, `raw`, `hpvt`), each giving a byte
stream and, for telnet, a record channel (`telnetrec.go`); client
devices by the terminal type's class and family in `term.Profiles`: the
character terminal (any stream type, an HP one included) and the 3270
and 5250 displays below, which need the record channel. A display on a
protocol without one, or a printer type, is refused before connecting
(`TestBind`, `TestTerminalRefusesBlockOnStream`).

## Telnet record channel (telnetrec.go)

What the displays run on; it knows nothing of 3270 or 5250: the device's
`Identity` (terminal type, device type, environment) says what to
negotiate.

| Section | Requirement | Status | Test |
|---|---|---|---|
| RFC 856, RFC 885 | BINARY and EOR agreed both ways; records ended by IAC EOR, IAC doubled | done | `TestTelnetRecordsIdentity`, `TestTN3270Classic` |
| RFC 1091 | TERMINAL-TYPE IS the identity's terminal type | done | `TestTelnetRecordsIdentity` |
| RFC 2355 | TN3270E agreed only when the identity names a device type; refused after a DEVICE-TYPE REJECT | done | `TestTelnetRecordsTN3270E`, `TestTelnetRecordsTN3270ERejected`, `TestTelnetRecordsIdentity` |
| RFC 2355 8 | the header taken off 3270-DATA records, other data types dropped; added to what is sent, numbered | done | `TestTelnetRecordsTN3270E` |
| RFC 1572 | NEW-ENVIRON agreed only when the identity gives an environment; every SEND answered IS with all its values, VAR or USERVAR, codes escaped | done | `TestTelnetRecordsEnviron`, `TestEnviron5250` |
| | text the host sends while records are off (a refused terminal) given apart, for the information line | done | `TestTelnetRecordsText` |

## IBM 3270 display (tn3270.go)

Implements: **RFC 1576** (TN3270 Current Practices), **RFC 2355**
(TN3270 Enhancements) without functions, **IBM GA23-0059** (3270 Data
Stream Programmer's Reference) for a display: `tn3270.go`, on the
block-mode core of `block.go` (screen, local field editing, the event
loop) and telnet's record channel (`telnetrec.go`, which negotiates
TN3270E for the device type the display names and frames its records).

Status legend: **done** (implemented, test named), **refused** (on purpose,
the reason given), **delegated** (handled by another component, named),
**n/a** (does not apply to a client), **todo**.

| Section | Requirement | Status | Test |
|---|---|---|---|
| RFC 1576 | TERMINAL-TYPE IBM-3278-n / IBM-3279-n (n 2 to 5, -E), IBM-DYNAMIC | done | `TestTN3270Classic`, `TestTN3270Model5` |
| RFC 1576 | BINARY and EOR both ways; records ended by IAC EOR, IAC doubled | delegated: the record channel (`telnetrec.go`) | `TestTN3270Classic` |
| RFC 2355 3 | WILL TN3270E when the server asks | done | `TestTN3270Enhanced` |
| RFC 2355 5.1 | DEVICE-TYPE REQUEST with the terminal type, no LU name asked; the LU name the server gives shown on the information line | done | `TestTN3270Enhanced` |
| RFC 2355 5.1 | DEVICE-TYPE REJECT | done: WONT TN3270E, the session goes on in classic TN3270 | |
| RFC 2355 7 | FUNCTIONS REQUEST | done: none asked; a counter-proposal is answered IS with none | `TestTN3270Enhanced` |
| RFC 2355 8 | the five-byte header; 3270-DATA records applied, other data types skipped; inbound 3270-DATA numbered | delegated: the record channel (`telnetrec.go`) | `TestTelnetRecordsTN3270E`, `TestTN3270Enhanced` |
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

### Deviations (3270)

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

### Interoperability notes (3270)

- pipelette's own TN3270 server (`internal/proto/telnet/tn3270`) with the
  forms application: sign-on, menu, fields, colours, keys, terminal and
  whole-screen panels, classic and TN3270E, models 2 and 5 and
  IBM-DYNAMIC (`tn3270_test.go`).

## IBM 5250 display (tn5250.go)

The admin terminal as a 5250 display, a client: **RFC 1205** (5250
Telnet Interface), **RFC 2877** and **RFC 4777** (the environment it
sends), **IBM SA21-9247** (5250 Functions Reference) for the data
stream. The screen, local field editing and the event loop are
block.go's; tn5250.go decodes the host's records onto it and builds the
inbound ones. Text goes through the host's EBCDIC code page
(`Term.CodePage`, 037 by default).

Status legend: **done** (implemented, test named), **refused** (on purpose,
the reason given), **delegated** (handled by another component, named),
**n/a** (does not apply to a client), **todo**.

| Section | Requirement | Status | Test |
|---|---|---|---|
| RFC 1205 2 | TERMINAL-TYPE IBM-3179-2, IBM-5555-C01, IBM-5251-11, IBM-5291-1, IBM-5292-2 (24x80); IBM-3477-FC, IBM-3477-FG, IBM-3180-2 (27x132) | done | `TestTN5250SignOn`, `TestTN5250Exit`, `TestTN5250Wide` |
| RFC 1205 2 | BINARY and EOR both ways, records ended by IAC EOR, IAC doubled | delegated: the record channel (`telnetrec.go`) | `TestTN5250SignOn` |
| RFC 1572, RFC 2877 5, RFC 4777 | NEW-ENVIRON: the display's environment (its `Identity`), which the record channel sends as IS to every SEND: VAR USER (`Term.User`, upper case) when set, USERVAR KBDTYPE, CODEPAGE, CHARSET of the code page | done | `TestEnviron5250`, `TestTN5250SignOn`, `TestTN5250Wide` |
| RFC 4777 5 | automatic sign-on (IBMRSEED, IBMSUBSPW) | refused: the terminal holds no password; the host's sign-on display follows (or none, the connection being signed in) | `TestTN5250SignOn` |
| RFC 4777 10 | Startup Response Record | done: a failure code shown on the information line, the record not taken for data | `TestDecode5250CancelStartup` |
| RFC 1205 3 | GDS header: length, record type 12A0, variable header length, flags, opcode; checked inbound, built outbound | done | `TestDecode5250Orders`, `TestDecode5250Fields` |
| RFC 1205 3 | opcodes No-op, Invite, Output only, Put/Get, Restore Screen: their data run as commands | done | `TestDecode5250Fields`, `TestDecode5250SaveRestore` |
| RFC 1205 3 | Save Screen: answered (opcode Save) with the commands that rebuild the screen, fields and pending read | done | `TestDecode5250SaveRestore` |
| RFC 1205 3 | Read Immediate: the input fields at once; Read Screen: every cell's byte | done | `TestDecode5250Reads` |
| RFC 1205 3 | Cancel Invite: answered with Cancel Invite, keyboard locked | done | `TestDecode5250CancelStartup` |
| RFC 1205 3 | Turn on / off message light: MW on the information line | done | `TestDecode5250ControlCharacters` |
| SA21-9247 | Clear Unit (24x80); Clear Unit Alternate (27x132 on a wide type, an error on a 24x80 one); Clear Format Table | done | `TestDecode5250Alternate` |
| SA21-9247 | Write To Display: CC1 (lock, reset MDT in non-bypass / all fields, null fields), CC2 (unlock, alarm, message light) | done | `TestDecode5250ControlCharacters` |
| SA21-9247 | orders SOH (function key mask, format table cleared), RA, EA, TD, SBA, IC, MC, SF | done | `TestDecode5250Orders`, `TestDecode5250Fields` |
| SA21-9247 | WEA, WDSF (windows, selection fields, scroll bars) | todo: skipped by length, not drawn | |
| SA21-9247 | SF: FFW bypass (protected), MDT, shift numeric only / digits only / signed numeric (digits typed), monocase (sent in upper case), right adjust zero / blank fill (sent adjusted); FCWs kept | done | `TestDecode5250Fields`, `TestDecode5250Reads` |
| SA21-9247 | SF: dup, field exit required, auto-enter, mandatory enter, mandatory fill, alpha only, signed numeric's sign position | todo: parsed, not enforced (fieldedit has no such rules) | |
| SA21-9247 | display attributes 20 to 3F: green, white, red, turquoise, yellow, pink, blue; reverse, underline, blink; non-display; in effect up to the next attribute | done | `TestDecode5250Fields` |
| SA21-9247 | column separators (30 to 37) | todo: not drawn | |
| SA21-9247 | Write Error Code (and to Window): its text on the information line | done | `TestDecode5250Reads` |
| SA21-9247 | Read Input Fields: cursor, AID, every input field's full length in format table order when one is modified | done | `TestDecode5250Reads` |
| SA21-9247 | Read MDT Fields (and Alternate): cursor, AID, SBA + text of each field modified or tagged | done | `TestDecode5250Fields`, `TestTN5250SignOn` |
| SA21-9247 | AIDs: Enter F1, F1-F12 31-3C, F13-F24 B1-BC, Clear BD, Help F3, Roll Down F4, Roll Up F5, Print F6, Record Backspace F8; Clear, Help, Print and Record Backspace without field data | done | `TestDecode5250Fields` |
| SA21-9247, RFC 1205 | Attention and System Request: a No-op record with the ATN or SRQ header flag | done | `TestDecode5250Fields`, `TestTN5250SignOn` |
| SA21-9247 | Write Structured Field 5250 Query (D9 70): the query reply, device type and model from the terminal type | done | `TestDecode5250Query`, `TestTN5250Wide` |
| SA21-9247 | Roll command | todo: parameters skipped, rows not moved | |
| SA21-9247 | Save / Restore Partial Screen, Read Screen to Print, DBCS | todo | |

### Deviations (5250)

- **The keyboard's error state.** Write Error Code shows its message
  but leaves the keyboard as it was: the browser has no Reset key, and
  the next key typed clears the message. Help in error state (the HLP
  header flag) is not sent.
- **A key with no read pending** goes to the host at once, as Read MDT
  Fields, instead of waiting for the next read command.
- **The query reply** claims nothing beyond the device type and model,
  the keyboard (02) and 256 input fields: its capability bytes are zero.
- **The cursor** set by Insert Cursor inside a field goes to the field's
  start (fieldedit puts it there).
- **Nulls** in Read Input Fields pad each field to its length as nulls,
  as the device holds them; Read MDT Fields sends a field's text without
  trailing nulls.

### Interoperability notes (5250)

- Tested against pipelette's own tn5250 server and the forms
  application (sign-on, menu, fields, keys and terminal displays).
