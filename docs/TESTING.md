# Testing a terminal emulator with pipelette

This is a checklist for testing PuTTY (or any other emulator) against
pipelette. The ports are those of the servers a new database starts with
(see docs/CONFIGURATION.md). A new database has one account, `guest` (test
menu, no password: anyone who knows the name logs on); add these in the admin UI, **Accounts**, to follow
the checklist: `test` (password, backend `shell`: the emulated shell),
`menu` (password, backend `menu`) and `echo` (password, backend `echo`,
option "Hex dump": a hex dump of what you type). Servers are changed in
**Servers**, live: no restart between two checks.

Two things help everywhere:

- In the **shell**, `info` shows what the session negotiated (protocol,
  TERM, size, speed, every telnet option or SSH algorithm), `stty` shows
  the emulated line discipline, `keys` shows the bytes each key sends.
- In the **menu**, `1` shows the same session details, `2` is the key
  inspector (key names decoded with your terminal type), `3` asks the
  terminal to identify itself.

The server log (`log.level: debug`) records every negotiation step.

## SSH (port 22, legacy on 2222)

| Check | How | Expected |
|---|---|---|
| Host key prompt | first connection | PuTTY shows the fingerprint; `ssh-keygen -lf` on the server's key gives the same |
| Host key changed | connect to 22, then to 2222 under the same host name | 2222 has another key set: PuTTY warns |
| Algorithm choice | PuTTY Connection > SSH > Kex / Cipher / Host keys order; then `info` | `ssh.kex`, `ssh.cipher`, `ssh.mac`, `ssh.hostkey` match the first common choice; `ssh.client-offer.*` shows PuTTY's full lists |
| Old algorithms | port 2222, move "Diffie-Hellman group 1" or "3DES" to the top | negotiated there; refused on 22 |
| Password, key, keyboard-interactive | users `test` (password), a key added to the account (Accounts > SSH keys), PuTTY's "Attempt keyboard-interactive auth" | `ssh.auth` shows the method; `extra_prompt` adds a second question |
| Banner | set the server's Banner (Servers > ssh) | shown before the password |
| Terminal type | Connection > Data > Terminal-type string | `TERM` in `info`; the menu picks that terminal type |
| Terminal modes | Connection > SSH > TTY, Terminal > Keyboard > Backspace key | `ssh.modes` and `stty` show them; with Control-H, `erase = ^H` |
| Resize | resize the window | `info` and the menu follow (the menu redraws) |
| Break | Special Command > Break | logged as a break event |
| Keepalives | Connection > Seconds between keepalives, then `sleep 60` | the connection stays up |
| Local tunnel | Tunnels: L 7007 → anything:7, then telnet/nc to localhost:7007 | echo service; port 19 gives chargen; others are refused |
| Remote tunnel | Tunnels: R 8080 → some local port | the server opens one connection back with a greeting |
| Agent forwarding | Pageant with a key, "Allow agent forwarding" | `ssh.agent` lists the key (the server never asks it to sign) |
| X11 forwarding | "Enable X11 forwarding" | refused, recorded as `ssh.x11-req` |
| Compression | "Enable compression" | silently not used (no server support) |
| psftp / pscp / WinSCP | user `test` | in-memory files: `/README.txt`, `/big/100MiB.txt`, awkward names in `/names`, read-only `/readonly`, writable `/upload`; uploads vanish at disconnect |
| pscp in scp mode | `pscp -scp` | the old scp protocol |
| plink command | `plink -ssh test@host info` | runs the built-in command, exit status returned |

## Telnet (port 23, line mode on 2323)

| Check | How | Expected |
|---|---|---|
| Negotiation | connect, then `info` | `telnet.*` facts: who agreed to what, on both sides |
| Terminal type | Connection > Data > Terminal-type string | `telnet.terminal-type` and its `.names` (the whole list PuTTY cycled through) |
| Window size | resize | NAWS updates the size |
| Speed | Connection > Data > Terminal speeds | `telnet.terminal-speed`, `speed` in `info` |
| Environment | Connection > Data > Environment variables, auto-login user name | NEW-ENVIRON variables; USER fills the login name |
| Echo | default | the server echoes; the password is not echoed |
| Local line editing | port 2323, or PuTTY Terminal > Line discipline options forced on | LINEMODE: PuTTY edits lines itself, special characters from the server's table |
| Special commands | Special Command > Interrupt Process, Are You There, Erase Character, Erase Line, Break, Abort Output | ^C behaviour, "[pipelette: yes]", line editing, break event, output discarded until the next prompt |
| Binary | send UTF-8 text | goes through unchanged (TRANSMIT-BINARY if negotiated) |
| Return key | Telnet > "Return key sends Telnet New Line instead of ^M" on and off | both end a line |

## Raw TCP (5000 shell, 5002 menu, 5001 echo)

No negotiation: TERM is the listener's `term.default` (vt100). PuTTY's
local echo and line editing are on by default for Raw; the echo listener
shows exact bytes.

## Terminal rendering (menu)

Open the menu over any protocol (user `menu` or `guest`) with the terminal
type you want to test, then go through the screens:

| Screen | What to look at |
|---|---|
| Character attributes | each rendition looks as named; "invisible" hides its text |
| 16 / 256 / direct colours | palettes complete, gradients without steps |
| DEC Special Graphics | each glyph matches its name |
| Screen frame | four complete sides touching the edges (size right, last column handled) |
| Double width / height | both halves of double height lines line up |
| Scrolling region | the lines above and below the region did not move |
| Insert and delete | each result matches the expected line above it |
| DECALN | the screen filled with E |
| National set (UK) | `#` shown as a pound sign in the second line |
| Unicode | wide characters keep the bars aligned, combining marks sit on their letter |
| Character set of the host, Line drawing four ways, East Asian ambiguous width | see "Character set translation with PuTTY" below |
| Ruler | the last numbers match the window size |

A screen your terminal type does not declare is still drawn on request,
with a note: emulators often do more than their TERM says. The key
inspector shows how each key is named for that terminal type (for
example, cursor keys in application or normal mode).

## Character set translation with PuTTY

Each of PuTTY's Translation settings against a host that sends a given
character set. The keys are the ZeeOS PuTTY package's
(`putty<I>_LineCodePage`...); the GUI names are PuTTY's, all under
Window > Translation.

| Key | GUI name | Values |
|---|---|---|
| `LineCodePage` | Remote character set | `UTF-8`, `ISO-8859-1`, `CP437`, `HP ROMAN8`... |
| `UTF8Override` | Override with UTF-8 if locale says so (Unix) | written `0` by the package when `LineCodePage` names another set |
| `UTF8linedraw` | Enable VT100 line drawing even in UTF-8 mode | `0`, `1` |
| `FontVTMode` | Handling of line drawing characters: `4` "Use Unicode line drawing code points", `3` "Poor man's line drawing (+, - and \|)" | `4`, `3` |
| `CJKAmbigWide` | Treat CJK ambiguous characters as wide | `0`, `1` |
| `RawCNP` | Copy and paste line drawing characters as lqqqk | `0`, `1` |

Set up: one server per character set, the server's `charset` in its
Emulation settings ("Character set the host sends: what PuTTY's Remote
character set must be"), or one server and an account per set
(`PUT /api/accounts/{id} {"charset":"iso-8859-1"}`). Sign in to the menu
(`menu` backend) or the shell; the shell's `info` and the menu's Session
information say the session's set, Sessions in the admin UI too, with
how many characters went out as `?` and how many bytes read were not in
the set. The screens are in the menu (Character set of the host; Line
drawing: ESC ( 0, SO/SI, box characters; East Asian ambiguous width),
and in the shell: `charset`, `charset lines`, `charset width`,
`charset list` (every character of the set with its name).

On **Line drawing** the frame is drawn four ways: (a) `ESC ( 0` in G0,
(b) `ESC ) 0` in G1 with SO/SI, (c) single and (d) double box drawing
characters of the server's set (U+250C... in UTF-8, the set's own bytes
in CP437, CP850, CP852, CP866, KOI8-R/U, `?` in any other set).

### The matrix

The server's set across, PuTTY's settings down. "Lines" are real
corners and lines; "letters" is `lqqqqk`, `x`, `mqqqqj`.

| PuTTY | Server UTF-8 | Server ISO-8859-1 | Server CP437 |
|---|---|---|---|
| `LineCodePage=UTF-8` (default) | **Character set**: U+00A0-U+00FF all right, sample "Crème brûlée, garçon, œuvre, 25 €" whole ("Every character of the sample is in UTF-8."). **Line drawing**: (a), (b) letters; (c), (d) lines | wrong set: every accent a shaded block `▒`, sample "Cr▒me br▒l▒e...". (a), (b) letters; (c), (d) `??????` | wrong set: shaded blocks in the chart; (c), (d) blocks |
| `LineCodePage=UTF-8`, `UTF8linedraw=1` | as above, but (a), (b) lines | (a), (b) lines; accents still blocks | (a), (b) lines |
| `LineCodePage=ISO-8859-1` (`UTF8Override=0`) | wrong set: each accent two characters ("CrÃ¨me"); (c), (d) a letter and stray characters each | **right**: A0-FF all right, sample "Crème brûlée, garçon, ?uvre, 25 ?", "Not in ISO-8859-1, sent as ?: ? ?". (a), (b) lines; (c), (d) `??????` | wrong set: box bytes as accented capitals (`ÚÄÄÄ¿`) |
| `LineCodePage=ISO-8859-1`, `UTF8Override=1` | right (PuTTY uses UTF-8 in a UTF-8 locale whatever the set) | as with UTF-8: blocks | as with UTF-8 |
| `LineCodePage=CP437` | wrong set | wrong set | **right**: chart 80-FF (accents, Greek, box drawing); sample "Crème brûlée, garçon, ?uvre, 25 ?" (CP437 has è û é ç, not œ €); (a), (b), (c), (d) all lines |
| any of the above, `FontVTMode=3` | (a), (b) `+`, `-`, `\|` where they were lines; letters stay letters | same | same; (c), (d) are characters, not VT100 line drawing: expected to stay lines (to confirm) |
| any, `RawCNP=1` | copying (a) or (b) pastes `lqqqk` where it showed lines; `RawCNP=0`: the Unicode lines | same | same |

Other sets the same way: `ISO-8859-15` (sample whole: œ is BD, € A4),
`CP850`, `CP1252` (sample whole), `KOI8-R` (box drawing its own bytes,
Latin accents `?`), `HP ROMAN8`, `DEC MCS` (œ is F7: only € is `?`). A wrong Remote character set always shows on the Character set
chart first: blocks (`▒`) when PuTTY is in UTF-8, other letters when it
is in another single-byte set.

**East Asian ambiguous width** (any set): `CJKAmbigWide=0`: every bar
`|` lines up. `CJKAmbigWide=1`: rows A (è é ê à...) and B (€ ← → ① ■ ─
┌...) are 15 columns longer; the wide row (漢字) is 30 columns either way.
In a set that lacks a row's characters, they are `?` and narrow.

**Typing** (`keys` in the shell, or the menu's Key inspector): type é.

| PuTTY sends | Server | Shown |
|---|---|---|
| ISO-8859-1 | ISO-8859-1 | `e9 = é  LATIN SMALL LETTER E WITH ACUTE (U+00E9, ISO-8859-1)` |
| UTF-8 | UTF-8 | `c3 a9 = é  LATIN SMALL LETTER E WITH ACUTE (U+00E9, UTF-8)` |
| ISO-8859-1 | UTF-8 | `e9: not UTF-8: the client sends another character set` |
| UTF-8 | ISO-8859-1 | two characters: `c3 = Ã ...`, `a9 = © ...` |
| CP437 | CP437 | `82 = é  LATIN SMALL LETTER E WITH ACUTE (U+00E9, CP437)` |

In the shell, a line typed in the right set comes back as typed
(`echo café`), and BACKSPACE after é removes one character. `echo` in
hex mode shows the bytes on the wire with the same names.

## Progress-style application with PuTTY

Create an account (or a server) whose emulation is `progress`
("Progress-style character application"), and connect with PuTTY over
telnet or SSH. The application is what a Progress OpenEdge character
client shows on UNIX: frames, side labels, underlined fields, the
two-line message area and the status line at the bottom. Its keys are
the key functions of the PROTERMCAP entry for the terminal type, as
Progress binds them (`internal/backend/progress/res/keys.json`): first
open **6, Inspecteur des touches**, which shows for every key its bytes,
its key label and its key function, or "(aucune fonction)".

PuTTY settings:

| Setting | Where | Value | Effect |
|---|---|---|---|
| Terminal type | Connection > Data, "Terminal-type string" | `xterm` (PuTTY's default) or `vt220` | picks the PROTERMCAP entry: `xterm` (F1 GO, F2 HELP, F4 END-ERROR) or `vt220` (PF1 GO, PF2 HELP, PF4 END-ERROR, F11 as ESC) |
| Function keys | Terminal > Keyboard, "The Function keys and keypad" | `ESC[n~` with `xterm`; `Xterm R6` with `vt220` | ESC[n~ sends F1 = `\E[11~`, exactly the xterm entry; Xterm R6 sends F1-F4 = `\EOP`..`\EOS`, the PF1-PF4 both entries bind (on vt220, ESC[n~ leaves F1-F5 without function); `Linux` matches only TERM `linux`; `VT100+` gives PF1-PF4 but nothing for F5-F10; `SCO` matches nothing |
| Cursor keys | Terminal > Keyboard, "Initial state of cursor keys" | Normal (default) | PROTERMCAP's cursor keys are `\E[A`..: in application mode (`\EOA`) the arrows have no key function, as with Progress |
| Backspace | Terminal > Keyboard, "The Backspace key" | `Control-?` (default) or `Control-H` | both are BACKSPACE; the inspector shows the label (BACKSPACE, or CTRL-H) |
| Line drawing | Window > Translation, "Handling of line drawing characters" | "Use Unicode line drawing code points" (default) | frames in DEC line drawing; "Poor man's" gives `+ - |`. The `line_drawing` option forces `ascii`, or `unicode` (box drawing characters, with UTF-8) |
| Character set | Window > Translation, "Remote character set" | the server's (or the account's) character set: UTF-8, ISO-8859-1, ISO-8859-15... | accents right on **8, Jeu de caractères**: with ISO-8859-1, € and œ are `?` (absent from that code page) |

What to check:

| Check | How | Expected |
|---|---|---|
| Key table | 6, then F1, F2, F4, PF keys, arrows, Insert, Delete, Home, End, Page Up/Down | xterm: F1 GO, F4 END-ERROR, Delete DELETE-CHARACTER, End "(aucune fonction)" (PuTTY sends `\E[4~`, the entry wants `\E[8~`); vt220: F1 nothing in ESC[n~ mode, PF1/PF4 in Xterm R6 mode, Delete DELETE-LINE (REMOVE) |
| ESC prefix | 6, then ESC (or F11 on vt220), then `?` | "en attente de la touche suivante", then HELP (ESC-?) |
| Ctrl keys | 6, then Ctrl-X, Ctrl-E, Ctrl-C, Ctrl-D | GO, END-ERROR, STOP and UNIX-END (the last two from stty) |
| Menu | arrows or a number, RETURN or GO | the highlight moves in reverse video; GO opens the item; END-ERROR asks to quit |
| Entry form | 1: type in each field, TAB between them, GO | refused characters in numbers with a "**" message; numbers laid out `1.234`, `-12,50`; dates `jj/mm/aaaa`; a DLC before the date of manufacture refused on GO; "Lot ... enregistré." |
| UNDO | 1: type something, END-ERROR, END-ERROR | "Saisie annulée (UNDO)", then back to the menu |
| Help | in a field: F2 (PF2, ESC ?) | a box "Aide" with the field's format and help; the field's help is on the status line while it has the cursor |
| Insert mode | in a field: Insert, F9 or Ctrl-T | "Insert" at the right of the status line; typed characters push the rest right |
| Browse | 3: arrows, Page Up/Down, a letter (É and E alike), RETURN | the highlighted row moves and scrolls; the detail in an alert box |
| Alert boxes | 5, RETURN for each | framed box, title in the border, buttons `< Oui >`, the focused one reversed; arrows, TAB, initials, END-ERROR (the last button) |
| Message area | 4, RETURN eight times | messages scroll up within two lines; the 4th rings the bell, the 6th waits for a key, a long one is cut at the right edge |
| Resize | resize PuTTY's window on any screen | the screen is laid out again: status line on the new last row |
| Accents | 8, and type é è à ç ô œ in 1's Désignation | the letters as typed, in the session's character set |

## HP NS/VT (TTerm)

Add an `hpvt` server on 1570 with term `hp2392` (and one on 1537 to test
the "message mode" fallback). In TTerm, make an "HP VT" connection to the
host, port 1570 (stream mode on), emulation HP 700/92 or 2392. Add an
account `test` (stored `TEST`: an MPE user of the account PIPELINE).
Check: `MPE XL:` appears, `HELLO TEST.PIPELINE` is echoed by TTerm,
`ENTER USER (TEST) PASSWORD:` takes the password without echo;
`HELLO TEST.SYS` gives `NON-EXISTENT ACCOUNT. (CIERR 1437)`; the shell
prompt; keys typed while a command still prints (`info`, then `exit`
at once) are kept, as type-ahead; each key echoes as typed, Backspace erases, arrows and
Tab work in the editor; `echo hello` prints hello on its own line, with
no blank line after Enter; `info` shows TERM hp2392 and `hpvt.node` =
TTerm's "Local NS nodename"; Break (and ^Y) stops `sleep 30`; the menu
backend draws and takes arrow keys; `exit` makes TTerm disconnect
cleanly; three failed HELLOs give `TOO MANY FAILED ATTEMPTS` and
"Logon Failed". With `echo: client`,
TTerm echoes locally. Turn stream mode off to check the 1537 server.

MPE interpreter over NS/VT (record mode): a server `hpvt` landing in
`mpe`. `MPE XL:` appears; `HELLO TEST.PIPELINE` asks for the password
without echo; SHOWME shows `TEST.PIPELINE,PUB`, LISTF `ACCOUNT=
PIPELINE`; `HELLO TEST.PIPELINE,BIG` logs on to the group BIG (a
top-level directory); `RUN TESTCC` (each line says what should happen); `RUN
TESTREAD` and its six reads, each showing what came back and how the
read ended; ^Y or Break during a read, then SHOWME (IN BREAK) and RESUME
(READ PENDING); `BYE` ends the session cleanly.

HP block-mode forms: a server `hpvt` landing in `forms`. In TTerm (HP
700/92 or 2392): HELLO first, then the forms start signed on; Tab moves between
fields, Enter sends them, f1–f8 show their labels, f3 goes back; the
Terminal panel says the NS/VT client's block driver mode is in use. Not
yet seen with TTerm: whether it accepts driver mode 2, which field
separator it sends. A telnet session with TERM hp2392 on a non-HP
terminal falls back to character mode at the first key.

HP terminal features (any protocol, TERM `hp2392`): menu → Identify sends
`ESC * s ^` DC1 and expects `2392A` (or `70092`/`70094`); the
soft-labels screen shows SOFTKEY / LABEL n on the eight labels; the
enhancements screen shows HP's 15 combinations A–O. The menu turns on
keypad transmit mode (`ESC & s 1 A`), so the key inspector sees the
cursor and editing keys.

## The admin web terminal on every protocol

On a telnet, SSH, raw TCP and NS/VT server, for each emulation (shell,
menu, echo, mpe, forms): Sessions, New session (the dialog's terminal
type left at xterm-256color), sign in when asked. `info` (or the menu's
status line) shows TERM xterm-256color on every protocol, including raw
and NS/VT, which negotiate none; with the server's term forced, the
server's. The screen shows no stray bytes. On NS/VT the page says that
Ctrl-Y is the break: it stops `sleep 30` in the shell and gives MPE's
BREAK during a `RUN TESTREAD`; Backspace erases; `exit` (or `BYE`) shows
"NS/VT session ended: normal exit (VT 48)". The forms on an NS/VT
server whose term is forced to hp2392 fall back to character mode (the
web terminal refuses block mode). A proxy, small service or FTP server
offers no New session. Automated: `TestMatrix` in
`internal/admin/termclient` (each protocol's sign-in, a script per
emulation), and the generated matrix in `internal/matrix`: every
protocol that runs terminal sessions, one terminal type of each kind
(vt100, hp2392, a 3270, an extended 3270, a 5250) and every application,
read from the registries, signed in already; a block terminal with an
application that is no form application runs the forms (logged), and
printers, which the web terminal cannot be, are listed as refused.

## 5250 printer

Connect the emulator as a 5250 printer session (terminal type
IBM-3812-1; for tn5250, `lp5250d outputcommand="scs2ascii > out.txt"
host:port`), optionally with a DEVNAME. Expect the session to start
(I902, or I901 if host print transform is asked), then one test job: a
title naming the device, text, a two-line column ruler (marks at 1, 11,
21, 41, 61, 80), code page 037 from 40 to FE, an accents line, single and
double spacing, "Line 50" at line 50, a form feed, then "PAGE 2". The
session then stays open, idle. A second printer with the same DEVNAME is
refused with 8902. With `print_repeat_s` set, each job starts a new spool
file.

## File transfer in the session

- **Kermit** (any shell server): `kermit -s /README.txt /big/1MiB.bin`
  then the emulator's receive; `kermit -r` then its send. Files arrive
  identical; Ctrl-C twice cancels; the shell prompt comes back with one
  line saying what was transferred.
- **IND$FILE** (telnet, 3270 device): sign on, then type
  `IND$FILE PUT name ASCII CRLF` (or GET) on the menu's Option line, or
  use the emulator's file transfer dialog. TRANS03 means success.
- **FTP** (an `ftp` server): passive transfers both ways, `ls`, resume;
  active mode is refused with a message.

## Small services (7, 9, 13, 19, 37)

Echo, discard, daytime, chargen (endless lines: a scrolling and
throughput test) and time, over TCP: PuTTY Raw, or netcat.

## Real clients on dev-build

`scripts/remote.sh scripts/interop.sh` checks OpenSSH `ssh`, `sftp`,
`scp`, a tunnel, telnet and raw logins against a freshly built server.
