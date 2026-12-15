# Conformance: hp (HP terminal escape sequences)

Implements: **HP 2392A Display Terminal Reference Manual** (HP
02390-90001, April 1984; "RM"), and for fields with edit checks and
transmit-only fields, which only the 2394A has, the **HP 2392A/2394A
Reference Manual** (HP 02394-90001, April 1985; "RM94"). Both on
bitsavers, `pdf/hp/terminal/2392/`.

Status legend: **done** (implemented, test named), **refused** (on
purpose, the reason given), **todo**.

| Section | Requirement | Status | Test |
|---|---|---|---|
| RM 4-20, 4-21, A-9, table 4-1 | ESC & d `@`..`O`: blink, inverse, underline, half-bright combined; ESC & d S security; ESC & d s<letter> security with others | done | `TestEnhancementTable` |
| RM 4-8..4-11, A-4 | ESC & a addressing: screen (y/Y), memory (r/R), cursor-relative (signed), column (c/C), combined; the manual's examples | done | `TestAddressing` |
| RM 4-8 | cursor sensing ESC a / ESC \`, reply ESC & a ccc c rrr R/Y | done | `TestAddressing` |
| RM 3-12, 3-13, A-8 | ESC & f a k d L label string: user key definition; the LOG-ON example; the definition the user keys menu sends back | done | `TestSoftKeys` |
| RM 3-14, A-7 | ESC & j @ A B C R S, ESC & j n L message | done | `TestSoftKeys` |
| RM A-8 | ESC & f k E key trigger (-1 Enter), string length -1 clears | done | `TestSoftKeys` |
| RM 7-2 | ESC * s ^ terminal ID, 5 characters, default 2392A | done | `TestStatus` |
| RM 7-3..7-11 | ESC ^ primary status (ESC \ + bytes 0-6), ESC ~ secondary (ESC \| + bytes 7-13), figure 7-1 example | done | `TestStatus` |
| RM 6-15, 6-16, table 6-3 | short block, long block, long character transfers; DC1 / DC1-DC2-DC1 / no handshake from straps G and H | done | `TestHandshakeTable` |
| RM A-4, A-5 | ESC & k <0/1> mode letters, ESC & s <0/1> strap letters; block line / page | done | `TestModes` |
| RM 4-23, 4-26, A-7 | ESC W / ESC X format mode, ESC [ unprotected field, ESC ] end | done | `TestFields` |
| RM94 4-40, 4-46 | ESC { transmit-only field (an unprotected field on the 2392A, RM 4-26) | done | `TestFields` |
| RM94 4-40..4-47, table 4-3 | ESC & e r j t p <type> e: required, justify, total fill, permanent MDT, field types 0-11; valid input characters per type | done | `TestFields` |
| RM 3-17..3-20, table 3-1; RM 2-9 | block data: fields separated by US, ended by RS (block page, format mode); lines ended by CR LF (block page) | done | `TestParseBlock` |
| RM 6-15, table 6-3, A-3 | a block read's handshake from the host: DC1; on the terminal's DC2, ESC h (cursor home up) ESC c (keyboard lock) DC1, as MPE's driver and freevt3k in block driver mode answer; straps G and H off and block page mode for a form | done | `TestBlockHelpers` |
| RM 2-9; 700/92 | the field separator of a block: GS when the block has one (the 700/92's and xhpterm's, the one VPLUS expects), else US (the 2392A as shipped) | done | `TestBlockHelpers` |
| RM 3-22, A-3 | the default strings of f1 to f8, ESC p to ESC w, back to the key number | done | `TestBlockHelpers` |
| RM94 4-48 | ESC & q <m> t e 2 { <x> Z: transmit modified fields only | todo | |
| RM94 4-49..4-52 | forms cache: ESC & p 9 u ... L define, ... F display, purge, status | todo | |
| RM94 4-47 | ESC 6 / 7 / 8, the 264x field types | todo | |
| RM 5-1..5-7, A-6 | ESC & p printer: copy line/page/memory, record mode, device control | todo: no printer port is emulated | |

## Deviations

- Format rules of the 2394A field types (one decimal point, where the
  sign may be, implied decimal digits) are left to the user of the
  package: `FieldType.Accepts` checks single characters only.
- RM 2-9 says the field separator follows each "protected" field;
  table 3-1 (3-20) says each unprotected field, which is what makes
  sense and what `ParseBlock` does.
- Figure 7-2 prints byte 8 of the secondary status as "5" with the
  binary 0011 0100; the binary is followed ("4").

## Interoperability notes

The default straps (G and H off) make every status or ID reply wait for
a DC1 from the host: a host that sends the request alone sees nothing
until it sends DC1 (MPE does, as its read trigger).
