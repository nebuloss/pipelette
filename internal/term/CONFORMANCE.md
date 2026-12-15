# Conformance: terminal profiles

Implements the **terminfo source format** and **parameterized strings**
of X/Open Curses Issue 7 (terminfo(5)), to use the ncurses terminfo
database entries unchanged. Per terminal type, the documents followed are
in `profiles/profiles.json` (DEC manuals, ECMA-48, xterm ctlseqs, Linux
console_codes, PuTTY manual).

| Section | Requirement | Status | Test |
|---|---|---|---|
| terminfo(5) source format | names separated by `\|`, last one a description; boolean, numeric (`#`, decimal, octal, hex) and string (`=`) capabilities; `cap@` cancels (a string value ending in `@`, `ich1=\E[@`, does not); `use=` | done (`use=` kept for the loader; the shipped entries are expanded by `infocmp` or written whole) | `TestParseSource` |
| string escapes | `\E \e ^X \n \l \r \t \b \f \s \^ \\ \, \: \0 \nnn`, `^?` | done | `TestUnescape` |
| delays | `$<n>`, `$<n*>`, `$<n/>` | removed (no padding characters are sent) | `TestStripPadding` |
| parameterized strings | `%% %c %s %d %o %x %X` with flags and width, `%p1`-`%p9`, `%P`/`%g` dynamic and static variables, `%'c'`, `%{n}`, `%l`, arithmetic `%+ %- %* %/ %m`, bitwise `%& %\| %^ %~`, logical `%= %> %< %A %O %!`, `%i`, `%? %t %e %;` with else-if | done | `TestTparm` |
| key capabilities | `k*` strings decoded from client input | done, longest match, also for keys that start with a control character other than ESC (TeleVideo `^A @ CR`), application and normal cursor key forms (DECCKM, VT100 User Guide) | `TestDecoder`, `TestControlPrefixKeys`, `TestTTermKeys` |
| attributes | `sgr0` and one capability per attribute; `sgr` for several at once (separate capabilities need not combine: a TeleVideo `ESC G n` replaces the previous one) | done | `TestTTermAttributes` |
| `xmc` (magic cookie) | an attribute change takes `xmc` cells: always one `sgr`, no reset first, no "normal" cookie when nothing is set, none left after `clear` | done; text after a cookie shifts right by its cell, as on the terminal | `TestTTermAttributes` |
| line drawing | `acsc` pairs, `smacs`/`rmacs`, `enacs` sent once | done | `TestWriterSequences` |
| identification | DA1 (`u9`) reply matched per profile; DA1 parameters described (VT220 Programmer Reference, DEC STD 070, xterm ctlseqs) | done | `TestIdentity`, `TestDescribeDA1` |
| 8-bit controls (C1) | | todo: input is decoded in 7-bit form only | |

## Extra capabilities

terminfo has no names for some DEC features; `profiles.json` adds them
under user-defined names: `XDHLT`/`XDHLB` (DECDHL), `XDWL` (DECDWL),
`XSWL` (DECSWL), `XALN` (DECALN), `XG0UK`/`XG0US` (SCS G0), `XDA2`
(secondary DA), and ncurses' extended `setrgbf`/`setrgbb` for direct
colour. `XEOM` is sent after each block of output, for block-mode
terminals (ICL 7561, Unisys T27) whose keyboard stays locked until the
host ends its message with ETX.

## Entries written for pipelette

Nine entries have no ncurses source: `t27`, `vip7800`, `97801`, `v103`,
`v105`, `mcdp12`, `freedom100`, `icl7561`, `wang2110`. They are written
from the control sequences and key bytes TTerm for Linux's emulations
accept and send, cross-checked with the public entries and manuals cited
in their specs; each file's header says what was left out and where the
sources disagree.
