# Conformance: form/hpblock (HP block-mode form terminal)

Implements: a form terminal on an **HP 2392A** (or HP 700/92) in format
mode and page block mode, driven as **VPLUS/V** drives one: the **HP
2392A Display Terminal Reference Manual** (HP 02390-90001, April 1984;
"RM"), the **HP 2392A/2394A Reference Manual** (HP 02394-90001, 1985;
"RM94") for field types, and **VPLUS/V** (*HP Data Entry and Forms
Management System*, B3220990001, MPE/iX 5.0) for what the host does:
VSHOWFORM, VREADFIELDS, the keyboard lock and the function keys. The
escape sequences are built by `internal/hp`; the block read is
`termio.ReadOpts.Block` (natively on NS/VT, the handshake on a stream).

Status legend: **done** (implemented, test named), **refused** (on
purpose, the reason given), **todo**.

| Section | Requirement | Status | Test |
|---|---|---|---|
| RM 7-2 | the terminal ID (ESC * s ^ and the DC1 a short block waits for), read once at the start, ended by CR, 2 s at most | done: a five-character model names the terminal on panels; any other reply is a fact only | `TestShow`, `TestRead`, `TestHPBlockOverTelnet` |
| VPLUS VSHOWFORM, VREADFIELDS | the keyboard locked (ESC c) while the form is drawn, unlocked (ESC b) when it is shown; locked again by the host's answer to DC2 until the next form | done | `TestShow`, `TestStreamBlockRead` |
| RM 2-6, 2-7, A-5, table 6-3 | straps G and H off (DC1/DC2/DC1 for every long block), page strap, block mode on, at each form | done | `TestShow` |
| RM 4-23, 4-26, A-1 | the form drawn with format mode off, after home and clear display (in format mode clear display clears the unprotected fields only), then format mode on | done | `TestShow` |
| RM 4-26 | ESC [ unprotected field, ESC ] its end, at the panel's input field, with its initial contents padded to its length | done | `TestShow` |
| RM 4-20, 4-21, table 4-1; VPLUS FORMSPEC | display enhancements: input fields half-bright inverse (VPLUS's default "HI") with the panel's highlight; reverse, underline, blink on text; hidden input as security; hidden text not written; colour and "high" not shown (the 2392A is monochrome, without bold) | done | `TestShow` |
| RM94 4-40..4-47 | field types: numeric is type 11 (ESC & e 11 E), mdt is permanent MDT (ESC & e p), on terminals that have them (ID 2394A or 70094) | done | `TestShowEdits` |
| RM 3-12..3-14, A-7, A-8 | f1 to f8 programmed at each form: transmit only, their default strings ESC p..ESC w, the panel's key lines as labels (two lines of eight), ESC & j B | done | `TestShow`, `TestLabel` |
| RM 4-9 | the cursor put in the panel's cursor field (ESC & a r y c C, screen-relative) | done | `TestShow` |
| RM table 3-1 (3-20), 6-15 | Enter in block page format mode: the unprotected fields, each but the last followed by the field separator, the last by RS | done: GS or US, the fields in screen order, trailing blanks dropped | `TestRead`, interop |
| RM 3-13, 6-15, A-3; VPLUS VREADFIELDS | a transmit user key in block page mode: a long block, DC1/DC2/DC1, its string and the block terminator; no field | done: ESC p..ESC w RS is f1..f8, without fields; any other string is "other" | `TestRead`, interop |
| RM 3-9 | Send Cursor Position mode: ESC & a ccc c rrr R before the block | done when the terminal sends it (the cursor of the reply); not turned on: xhpterm reads ESC & x as text | `TestRead` |
| | Break during a block read | done: the reply's key is ATTN ("Break") | `TestRead` |
| | a terminal that refuses block reads | done: `termio.ErrBlockRefused` from Read; the forms backend goes on in character mode | `TestRead`, `TestHPBlockFallback`, `TestFormsBlockRefused` |
| VPLUS VCLOSETERM | at the end: format and block mode off, the screen cleared, the keyboard unlocked | done | `TestHPBlockFallback` |
| RM94 4-49..4-52 | forms cache | todo | |
| VPLUS | the window line for edit errors, field edits on the host (VFIELDEDITS) | todo: a 2392A sends a numeric field as typed | |

## Deviations

- **Enter and function keys.** RM 3-13 says a transmit key "may invoke a
  block transfer handshake and append the appropriate terminator"; RM
  6-15 lists transmit keys in block page mode among long block
  transfers; neither says whether field data comes with them. VPLUS
  says the screen is not read when a function key is pressed
  (VREADFIELDS; AUTOREAD exists to read it with ESC d). xhpterm sends
  the key's string and the terminator, no field (`send_function_key`).
  pipelette takes a block that starts with ESC as a key and reads no
  field from it.
- **Field separator.** RM 2-9 gives US as the 2392A's default; the HP
  700/92 as xhpterm emulates it, and VPLUS (error 152, "an RS or a GS
  was expected"), use GS. Both are read.
- **Terminal ID.** Asked in character mode before block mode is set, so
  the reply ends with CR. A terminal that does not answer costs 2 s at
  the start.

## Interoperability notes

- **freevt3k** (NS/VT, terminal type 10) and **xhpterm** (NS/VT, and a
  raw TCP session through a pty for the DC1/DC2/DC1 handshake on the
  stream) run the whole application; see `proto/hpvt/CONFORMANCE.md`.
  xhpterm answers the terminal ID with "X-hpterm" and would show
  ESC & e and ESC & x sequences as text: neither is sent to it.
