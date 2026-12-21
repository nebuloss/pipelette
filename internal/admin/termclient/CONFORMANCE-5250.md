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
| RFC 1205 2 | BINARY and EOR both ways, records ended by IAC EOR, IAC doubled | delegated: block.go's `telnetRecords` | `TestTN5250SignOn` |
| RFC 1572, RFC 2877 5, RFC 4777 | NEW-ENVIRON: WILL; every SEND answered with IS: VAR USER (`Term.User`, upper case) when set, USERVAR KBDTYPE, CODEPAGE, CHARSET of the code page | done | `TestEnviron5250`, `TestTN5250SignOn`, `TestTN5250Wide` |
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

## Deviations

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

## Interoperability notes

- Tested against pipelette's own tn5250 server and the forms
  application (sign-on, menu, fields, keys and terminal displays).
