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
| identification | DA1 (`u9`) reply matched per profile; DA1 parameters described (VT220 Programmer Reference, DEC STD 070, xterm ctlseqs); HP terminal ID (ESC * s ^) | done | `TestIdentity`, `TestDescribeDA1`, `TestHP2392Identity` |
| 8-bit controls (C1) | | todo: input is decoded in 7-bit form only | |

## Extra capabilities

terminfo has no names for some DEC features; `profiles.json` adds them
under user-defined names: `XDHLT`/`XDHLB` (DECDHL), `XDWL` (DECDWL),
`XSWL` (DECSWL), `XALN` (DECALN), `XG0UK`/`XG0US` (SCS G0), `XDA2`
(secondary DA), and ncurses' extended `setrgbf`/`setrgbb` for direct
colour. `XEOM` is sent after each block of output, for block-mode
terminals (ICL 7561, Unisys T27) whose keyboard stays locked until the
host ends its message with ETX.
`XACSL` (present, empty) marks a terminal whose line-drawing set ends
at the end of each line and at each attribute change (HP 2392A, 4-24
and B-1): the writer selects it again after a cursor move or an
attribute. `soft-labels` is a screen feature: `pln` and `smln`.

## Device class and block facts

Every entry says its device class (`Profile.Device`, `plugin.TerminalMeta`,
in the catalog as `terminal`): `stream` for the terminfo entries,
`block` and `printer` for the IBM types of `profiles/ibm.json`, which
have no terminfo. A block display gives its family (3270 or 5250), the
TERM as the terminal announces it, model, default and alternate screens
(IBM GA23-0059 for the 3278/3279 models 2 to 5: 24x80, 32x80, 43x80,
27x132 alternate on a 24x80 default; IBM-DYNAMIC from the query), colour,
`-E` (extended attributes, query), DBCS; the 5250 types are those RFC
1205, RFC 2877 and RFC 4777 name, 3477-FC/FG and 3180-2 with the 27x132
alternate. A stream entry with `"block": {"family": "hp"}` (hp2392) has
HP format mode and page block mode. `Lookup` finds a block or printer
type by its exact name only (case ignored): the "-suffix" fallback lands
on stream entries alone, so IBM-3279-2-X is unknown, not IBM-3279-2.
`LookupStream` and `StreamNames` are for code that draws: they never
return a block or printer type, whose profile has no capability, no
feature and no key (its writer returns `screen.ErrUnsupported` for every
drawing operation but text). Tests: `TestBlockEntries`,
`TestBlockScreens`, `TestBlockLookup`, `TestHPBlockFamily`,
`TestBlockProfileInert`, `TestLoadBlockProfilesErrors`.

## Entries corrected from the manuals

`hp2392` started as ncurses' entry and now follows the HP 2392A Display
Terminal Reference Manual (HP 02390-90001); its `.ti` header gives the
page of each capability. Where the manual and ncurses differ, the
manual is followed:

| Capability | ncurses hp2392 | pipelette | Manual |
|---|---|---|---|
| `knp`, `kpp` | `\Eu`, `\Ev` (the default f6, f7 strings) | `\EU`, `\EV` | A-2, 4-5: Next, Prev |
| `kind`, `kri` | `\EU`, `\EV` (Next, Prev) | `\ET`, `\ES` | A-2, 4-4: Shift-Down rolls down, Shift-Up rolls up; named as xterm and ncurses' hp2624 do |
| `sgr0` | `\E&d@` | `\E&d@^O` | B-1: also back to the base set |

Added from the manual: `blink`, `dim`, `rev`, `invis` and `sgr` (table
4-1: ESC & d `@`..`O` combine blink, inverse, underline, half-bright;
ESC & d S and s<letter> security), `acsc`/`smacs`/`rmacs` (figure B-2,
the map of ncurses' hp70092), relative moves, `home`, `hts`/`tbc`, the
editing keys, soft labels (`nlab#8`, `lh#2`, `lw#8`, `pln`, `smln`,
`rmln`, `pfkey`, `pfloc`, `pfx`; 3-12 to 3-14). `pln` also gives the key
its default string (ESC p for f1) and the transmit attribute back, since
the terminal has no way to set a label alone. There is no bold.
Identification: ESC * s ^ and DC1 (the handshake of the default
straps, 6-15), answered by the 5-character Terminal Id, `2392A`
(`70092`, `70094` on the 700/9x). The names `hp70092` and `hp70092a`
point at this entry: the 700/92 User's Manual (5957-9971) shows the
2392A's configuration; its reference manual is not public.
Checked by `TestHP2392Capabilities`, `TestHP2392Keys`,
`TestHP2392Identity`, `TestLineDrawingPerLine`.

## Entries written for pipelette

Nine entries have no ncurses source: `t27`, `vip7800`, `97801`, `v103`,
`v105`, `mcdp12`, `freedom100`, `icl7561`, `wang2110`. They are written
from public sources, in this order: the manufacturer's manuals, then
terminfo entries (ncurses, Terms' 97801 entry), then open-source
emulators (C-Kermit for Windows). TTerm for Linux, a commercial
emulator, is a client they are tested with, not a reference: where it
differs from the public sources, the sources are followed and the
difference is listed below. TTerm is the only source of what has no
public one, and each entry's specs say which parts those are (most of
`icl7561`, the Wang part of `wang2110`, the keys of `mcdp12` and `v105`).
Each `.ti` header gives the sources per capability and what was left
out.

| Entry | Reference | Checked by |
|---|---|---|
| `t27` | T27 Programming Reference (Unisys 1196904) section 3; TD830 System Reference (Burroughs 1093788) appendix E | `TestTTermCursorAddress`, `TestTTermAttributes`, `TestTTermSequences`, `TestEndOfMessage` |
| `vip7800` | ncurses `vip` and its command list; Datapro C25-480 | the same, `TestTTermKeys` |
| `97801` | Terms' 97801 terminfo; ckwin's 97801 emulation | the same |
| `v103` | V103 Terminal Programmer's Guide (Stratus R242-00); ncurses `tvi955` | the same |
| `v105` | VT220 Programmer Reference; R242-00 table 2-1 (shifted arrows); keys otherwise TTerm | `TestTTermKeys` |
| `mcdp12` | ncurses `p12-m`, `p4`, `p8`; keys, G1 set and DA reply TTerm | `TestTTermAttributes`, `TestTTermKeys`, `TestTTermIdentity` |
| `freedom100` | Freedom ONE Series User's Guide (LIT001-01-1); ncurses `f100`, `f110`, `f200` | `TestTTermAttributes`, `TestTTermKeys` |
| `icl7561` | TTerm only (partial) | `TestTTermCursorAddress`, `TestTTermAttributes`, `TestEndOfMessage` |
| `wang2110` | Wang 741-1740 (operating modes); VT220 Programmer Reference; Wang modes, keys and DA reply TTerm (partial) | `TestTTermKeys`, `TestTTermIdentity`, `TestPartialNote` |

### TTerm quirks

Where TTerm for Linux 2.1.2 differs from the public sources. The entries
follow the sources; test screens do not depend on these points.

- **T27:** EOT clears the page (the manual makes it a sequence error);
  ESC N / ESC O (page reverse video), ESC ' (attribute by code) and
  ESC R P (save the configuration) are ignored.
- **VIP7800:** ESC [ row ; column H is read with no -1 (0-based), and a
  1-based 24;80 puts TTerm in its error state: `cup` uses the
  ESC [ rrr ccc f form, which TTerm reads 1-based. The line-drawing
  block (p) shows as a space. A line-drawing run in transmitted data
  ends with one wrong character instead of ESC F (ncurses' line-graphic
  mode reset).
- **97801:** CSI c is answered with a DA string (ckwin treats it as a
  reset; the entry never sends it), and TTerm's DA parameters
  (?62;1;2;6;7;8;9) differ from ckwin's (?62;1;2;6;8;9;15;44). ESC R k
  is read as "program key k"; ckwin reads the byte after ESC R as a PU2
  sub-command.
- **V103:** ESC o / ESC n are screen off / on (the TeleVideo pairing);
  the manual has ESC n off, ESC o on. Neither is used, and screen off
  has no visible effect in TTerm. Low intensity is TTerm's ESC ) (write
  protect, shown dim), not the manual's ESC [ = 5 h, which the entry
  uses. The ESC [ ? 6 n reply is ESC [ rr ; ccc R with no page, the
  manual's is ESC [ page ; line ; col R; ESC [ 6 n is not answered.
  ESC \ only sets the page length (the manual's default meaning, with
  enhancements on, is the overscan attribute); ESC e ( ) * + set the
  number of lines, which the manual has no host sequence for. Line
  graphics Y is a right bar (the manual's is a left bar), and P and Q
  are drawn as the middle line. Ctrl-F12 sends a garbled string; the
  manual's is SOH = CR. TTerm's V102 announces itself as v103.
- **V105:** the DEC line sizes (ESC # 3..6) are ignored.
- **Freedom One:** Left Arrow sends CAN, which TTerm's own parser does
  not handle, so a host that echoes it sees no movement. ESC d (normal
  video) is a no-op and ESC b (reverse video) does not reverse the
  screen.
