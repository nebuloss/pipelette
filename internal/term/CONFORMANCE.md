# Conformance: terminal profiles

Implements the **terminfo source format** and **parameterized strings**
of X/Open Curses Issue 7 (terminfo(5)), to use the ncurses terminfo
database entries unchanged. Per terminal type, the documents followed are
in `profiles/profiles.json` (DEC manuals, ECMA-48, xterm ctlseqs, Linux
console_codes, PuTTY manual).

| Section | Requirement | Status | Test |
|---|---|---|---|
| terminfo(5) source format | names separated by `\|`, last one a description; boolean, numeric (`#`, decimal, octal, hex) and string (`=`) capabilities; `cap@` cancels; `use=` | done (`use=` kept for the loader; the shipped entries are expanded by `infocmp`) | `TestParseSource` |
| string escapes | `\E \e ^X \n \l \r \t \b \f \s \^ \\ \, \: \0 \nnn`, `^?` | done | `TestUnescape` |
| delays | `$<n>`, `$<n*>`, `$<n/>` | removed (no padding characters are sent) | `TestStripPadding` |
| parameterized strings | `%% %c %s %d %o %x %X` with flags and width, `%p1`-`%p9`, `%P`/`%g` dynamic and static variables, `%'c'`, `%{n}`, `%l`, arithmetic `%+ %- %* %/ %m`, bitwise `%& %\| %^ %~`, logical `%= %> %< %A %O %!`, `%i`, `%? %t %e %;` with else-if | done | `TestTparm` |
| key capabilities | `k*` strings decoded from client input | done, longest match, application and normal cursor key forms (DECCKM, VT100 User Guide) | `TestDecoder` |
| line drawing | `acsc` pairs, `smacs`/`rmacs`, `enacs` sent once | done | `TestWriterSequences` |
| identification | DA1 (`u9`) reply matched per profile; DA1 parameters described (VT220 Programmer Reference, DEC STD 070, xterm ctlseqs) | done | `TestIdentity`, `TestDescribeDA1` |
| 8-bit controls (C1) | | todo: input is decoded in 7-bit form only | |

## Extra capabilities

terminfo has no names for some DEC features; `profiles.json` adds them
under user-defined names: `XDHLT`/`XDHLB` (DECDHL), `XDWL` (DECDWL),
`XSWL` (DECSWL), `XALN` (DECALN), `XG0UK`/`XG0US` (SCS G0), `XDA2`
(secondary DA), and ncurses' extended `setrgbf`/`setrgbb` for direct
colour.
