# Conformance: hpvt

Implements: the **host side of HP NS/VT** (Network Services Virtual
Terminal, HP 3000), character at a time for stream backends, record at
a time for record backends (termio.Driver), and block reads for the HP
form terminal (form/hpblock), as VPLUS drives a terminal. HP's *NS Message Formats
Reference Manual* (5958-8523 / 91790-61024) is not public. The protocol
comes from two clients that agree on the wire:

- **freevt3k**'s layouts follow HP's manual "as modified by experience"
  against real HP 3000 hosts: they are the reference.
- **TTerm for Linux**, a working client (a private product, not a
  reference): where it differs, pipelette stays compatible with both
  when it can, and the difference is listed as a TTerm quirk.
- **freevt3k** (GPL, SVN revision 11, `freevt3k/vt.h` and `vtconn.c`),
  read as a specification; no code was copied.

The wire format (header, reader, the messages both ways) is the package
`vtwire`, shared by the host (this package) and the admin web
terminal's client (`internal/admin/termclient`); the tests named
`TestWorkedExchange*`, `TestAMNegotiation`, `TestReadMessageErrors`,
`TestMessageRoundTrip`, `TestReasonText` and `FuzzReadMessage` are
vtwire's. The scripted client of `hpvt_test.go` stays written from the
wire bytes, independently of vtwire.

Status legend: **done** (implemented, test named), **refused** (on purpose,
the reason given), **delegated** (handled by another component, named),
**n/a** (does not apply to a server), **todo**.

## Framing

| Item | Source | Status | Test |
|---|---|---|---|
| 2-byte BE length including itself, protocol id 2, class, unused byte (echoed), type, 2-byte request id | TTerm; freevt3k `VT_MESSAGE_HEADER` | done | `TestWorkedExchangeClientMessages`, `TestReadMessageErrors` |
| at most 8000 bytes per message, both ways | TTerm | done: writes are split at 7982 data bytes; a longer client message ends the connection | `TestMessageRoundTrip`, `TestReadMessageErrors` |
| a message with another protocol id is dropped | TTerm | done (logged at debug) | `TestReadMessageErrors` |
| the host speaks first; the client sends nothing on connect | TTerm; freevt3k `VTConnect` | done | `TestNegotiation` |
| a non-NS/VT client | | done: the length check fails, the connection ends | `TestNotNSVT` |
| fuzzing of the message reader and decoders | | done | `FuzzReadMessage` |

## Messages, host to client

| cls/typ | Message | Source | Status | Test |
|---|---|---|---|---|
| 0/1 | AM negotiation request: echo (16), echo control (17), character delete BS (18) echoed BS SP BS (19, style 3), line delete ^X (20), no type-ahead (22-24), break info block at 46, line-delete echo "!!!" CR LF after it (offset at 38, length at 40, from the message start) | TTerm; freevt3k `tVTMAMNegotiationRequest` | done, 59 bytes (51 without break) | `TestAMNegotiation`, `TestNegotiation` |
| 1/0 | TM negotiation reply: `80 00` accepted, `00` link accepted | TTerm; freevt3k `ProcessTMNegotiationResponse` | done, 14 bytes | `TestWorkedExchangeClientMessages`, `TestNegotiation` |
| 4/0 | set break: index 1 (system break) enabled | TTerm; freevt3k `ProcessSetBreakRequest` | done, unless `break: false` | `TestWorkedExchangeHostMessages`, `TestBreakDisabled` |
| 4/1 | terminal driver control: echo (1 off / 3 on), edit mode (1 edited, 2 unedited, 3 binary on, 4 binary off), byte 14 the terminator (CR for character mode; the record read's) | TTerm; freevt3k `ProcessDriverControlRequest` | done: sent only when the wanted state changes; echo, edit mode and terminator together (freevt3k takes the unedited terminator only with the edit mode); binary on and off as their own edit-mode values | `TestWorkedExchangeHostMessages`, `TestNegotiation`, `TestClientEcho`, `TestModeSwitch`, `TestMPERecordReads` |
| 4/1 | terminal driver control, driver mode (byte 12, mask 0x2000): 2 (block) alone, before the first block read, its reply awaited (10 s); 1 (vanilla) with the next character or record read's driver request | freevt3k `tVTMTerminalDriverControlRequest`, `ProcessDriverControlRequest` (`kDTCBlockMode`) | done | `TestFormsBlockMode`, `TestFormsBlockRefused` |
| 4/1 | terminal driver control for a block read: echo off (1), edited (1), byte 14 the alternate terminator RS (mask 0xd000): freevt3k ends a read on the alternate terminator in edited mode only (`AltEol`), and neither echoes nor edits in block mode | freevt3k `ProcessQueueToHost` | done | `TestFormsBlockMode` |
| 2/0 | read, block mode: flags 0xa000, the count (4000 for a form), no timeout | freevt3k `ProcessReadRequest` | done | `TestFormsBlockMode` |
| 2/0 | read, character mode: flags 0x2000 (no LF echo after CR), count 1, timeout 0 | TTerm; freevt3k `ProcessReadRequest` | done: pending while a stream reader waits | `TestWorkedExchangeHostMessages`, `TestPerKeyInput` |
| 2/0 | read, record mode: flags 0x8000 (type-ahead), plus 0x2000 when echo is off or binary; the record's count; the timeout in seconds (rounded up) | freevt3k `ProcessReadRequest`; MPE FREAD, FCONTROL 4 | done | `TestMPERecordReads`, `TestModeSwitch` |
| 2/1 | write, character mode: flags 0 (no carriage control, no completion), data as the line discipline produced it | TTerm; freevt3k `ProcessWriteRequest` | done | `TestWorkedExchangeHostMessages`, `TestLogonAndShell` |
| 2/1 | write, record mode: flags 0x8000 (CCTL: the first data byte is the carriage-control code of FWRITE's table 4-10), plus 0x4000 for prespace; a record longer than a message is split, the pieces but the one that moves carrying %320 | freevt3k `ProcessWriteRequest`, `ProcessCCTL`; MPE Intrinsics manual table 4-10 | done | `TestMPECarriageControl` |
| 0/2 | terminate: type 0 (agreed), a reason from the table below; then wait for the reply (5 s), then close | TTerm; freevt3k `ProcessTerminationRequest` | done | `TestLogonAndShell`, `TestLogonFailedTerminates`, `TestBadNegotiationTerminates`, `TestReasonText` |
| 2/3 | abort the pending read | TTerm | refused: never needed, the pending read stays valid (a new read replaces it); avoids TTerm's garbage completion | |
| 0/3 | logon info request | TTerm | n/a: carries nothing the host needs | |
| 7/0 | answer to a break | TTerm | refused: TTerm ignores it, freevt3k's docs say none exists | |
| 8/0 | MPE control (term type, type-ahead) | TTerm | n/a: TTerm only logs the term type; type-ahead is off | |
| 10/0 | undocumented / FDEVICECONTROL | TTerm; freevt3k `ProcessFDCControlReq` | n/a | |

## Messages, client to host

| cls/typ | Message | Source | Status | Test |
|---|---|---|---|---|
| 1/1 | AM negotiation reply: status `80 00` checked, the rest ignored | TTerm; freevt3k `ProcessAMNegotiationRequest` | done; another status ends the connection | `TestWorkedExchangeClientMessages`, `TestNegotiation` |
| 0/0 | TM negotiation request: node name (length at 18, name at 20) | TTerm; freevt3k `tVTMTMNegotiationRequest` | done: answered, node name kept as the fact `hpvt.node` | `TestWorkedExchangeClientMessages`, `TestLogonAndShell` |
| 3/0 | read completion, character mode: status, reason, count, data | TTerm; freevt3k `VTSendData` | done: data fed to the session; an empty completion is CR | `TestWorkedExchangeClientMessages`, `TestPerKeyInput` |
| 3/0 | read completion, record mode: the data is the record; success ends it by CR (the CR is not in the data) or by the count; 0x0008 (break-read) by the alternate terminator, which is in the data; 0x0800 by the timeout, with the keys typed so far | freevt3k `VTSendData`, `ProcessReadRequest` | done | `TestMPERecordReads` |
| 3/0 | read completion, block mode: 0x0008 (the alternate terminator, RS, which is in the data), the block as the terminal sent it (the fields separated by GS or US); the client answered the terminal's DC2 itself (ESC h ESC c DC1) and wrote the read trigger DC1 to its terminal at the read | freevt3k `ProcessQueueToHost`, `ProcessSocket` | done: a `termio.ReasonTerminator` record; nothing echoed, no CR LF written | `TestFormsBlockMode`, interop |
| 5/1 | driver control reply to driver mode 2: status other than `80 00` (freevt3k: `10 00` bad op, mask 0x1000 "driver mode failed" unless its terminal type is 10), or no reply in 10 s | freevt3k `ProcessDriverControlRequest` | done: block reads refused for the session (`termio.ErrBlockRefused`); the forms go on in character mode | `TestFormsBlockRefused`, interop |
| 3/0 | aborted (reason 0x0400) | TTerm | done: no data taken, the count ignored (TTerm leaves it uninitialised); a record read in progress ends with a break | `TestWorkedExchangeClientMessages` |
| 3/0 | a completion whose id is not the pending read's (sent before the client saw the read that replaced it) | | done: its keys are typed ahead, once: the start of the record read in progress, or the line discipline's input in character mode, or kept for the next read | `TestModeSwitch`, `TestMPEBreakAndStaleRead`, `TestBreakEndsRecordRead` |
| 3/1, 3/3 | write completion, abort reply | TTerm | done: consumed | |
| 5/0, 5/1 | set break and driver control replies | TTerm | done: a status other than `80 00` is logged; the reply to a driver mode request is awaited (above) | `TestNegotiation` |
| 6/x | break: index 1 (TTerm's Break and ^Y; freevt3k's ^Y), 0 (freevt3k's Break) | TTerm; freevt3k `GenerateApplControlReq` | done: the session's break event; in character mode the interrupt (VINTR) and a fresh read; in record mode the read in progress ends with a break (the backend's next read replaces the client's) | `TestBreakInterrupts`, `TestMPEBreakAndStaleRead`, `TestBreakEndsRecordRead`, interop |
| 1/2 | terminate reply | TTerm; freevt3k `ProcessTerminationRequest` | done: any status accepted | `TestLogonAndShell` |
| TCP close | the user disconnects | TTerm | done: the session ends | `TestClientCloses` |

## Terminate reasons and VT errors

The reasons (bytes 10-11 of a terminate request) are numbered as in
freevt3k; TTerm shows the same list. HP's *NS3000/iX Error Messages
Reference Manual* (B3692390021), chapter 6 "Virtual Terminal (VT ERROR)
Error Messages", describes the conditions; each reason is paired with the
VT error whose cause is the same condition. The pairing is by meaning:
no public document states it.

| Reason | Name | VT error (cause, from the manual) | pipelette sends it when |
|---|---|---|---|
| 0 | normal exit | 48 VT TERMINATED NORMALLY (no error) | the session ends (`exit`, the backend returns) |
| 1 | user abort | 33 REMOTE SESSION ABORTED (an operator command forced the session to be aborted) | never: an admin closing a session stops the host (reason 2) |
| 2 | control request | 46 REMOTE VT REQUESTED STOP (a condition on the remote system forced VT to terminate); 55 when NS goes down | the server stops, the listener is removed, or the session is closed from the admin |
| 3 | program error | 31 FATAL INTERNAL ERROR OCCURRED | never |
| 4 | bad negotiation | 36 VT NEGOTIATIONS FAILED (an option the other side cannot support) | the client's AM negotiation reply is not a success |
| 5 | VTS error | 37 VTS MESSAGE PROTOCOL ERROR (also 4-7: no parameters, invalid parameter, invalid format, bad response) | never: a malformed client message ends the connection |
| 6 | logon failed | 32 REMOTE SESSION LOGON FAILED (logon timed out, break during logon, CI aborted) | three failed HELLOs |
| 7 | init failed | 35 VT INITIALIZATION FAILED (internal error or resource shortage) | the backend cannot run (turned off, unknown) or fails |
| 8 | no device | 50 VT TERMINATED, PSEUDO TERMINAL UNAVAILABLE (also 26, 29, 34, 51, 52) | never: over `max_conns` the server closes the connection before NS/VT starts |

The logs name both: "Ended the NS/VT session" with `reason="logon failed
(VT 32)"`.

## Accounts and logon

The host's accounting structure is MPE's at its simplest (*MPE/iX
Commands Reference Manual*, HELLO): one account, PIPELINE, without a
password, whose users are the NS/VT server's accounts, each with the
home group PUB. A pipelette account is a name and a password: the name
is the MPE user (1-8 letters and digits, a letter first, stored upper
case, `res/account.json`), the password the user password. The dialog
is `internal/mpe`'s,
read with record reads (the terminal edits the line; passwords with its
echo off), whatever the emulation the session lands in (`login: true`,
the default).

| Item | Source | Status | Test |
|---|---|---|---|
| `MPE XL:` prompt, carriage control %320 | Commands Reference, HELLO | done | `TestNegotiation`, `TestHelloForms` |
| `HELLO [sessionname,]user[/userpass].acct[/acctpass][,group[/grouppass]][;TERM=nn][;keywords]`, also `:HELLO`, any case | HELLO | done: acct must be PIPELINE (another is CIERR 1437, NON-EXISTENT ACCOUNT); the user is matched in any case; the group is the home group PUB (the root directory) or a top-level directory; `;TERM=` kept as the fact `mpe.term`; other known keywords ignored | `TestHelloForms`, `TestHelloErrors`, `TestHelloGuestAndFacts` |
| the user password asked, unless given in the command | *Using Your System* (BA170790007), "To log on" | done | `TestHelloForms` |
| the prompt names the user: `ENTER USER (MANAGER) PASSWORD:` | *Communicator 3000/XL* Release 3.0 (B3021690056), "Enhanced Logon Password Prompting" | done | `TestHelloForms` |
| three tries, echo off; then CIERR 1441 | HELLO; Error Messages | done | `TestHelloForms`, `TestHelloErrors` |
| account and group passwords | HELLO; *Manager's Guide to MPE/iX Security* | not modelled: PIPELINE and its groups have none; one given is ignored, an empty one is CIERR 1427 or 1430 | `TestHelloForms`, `TestHelloErrors` |
| CIERR 1402, 1424, 1425, 1426, 1427, 1429, 1430, 1434-1438, 1441; CIWARN 1452 | *MPE/iX Error Messages Manual* Vol. I | done | `TestHelloErrors` |
| three failed HELLOs: CIERR 1408's text (shown without its number), then Terminate reason 6 | Error Messages | done | `TestLogonFailedTerminates`, `TestHelloErrors` |
| BYE before a session: nothing | BYE | done | `TestHelloErrors` |
| an account without a password: no user password asked (MPE asks only for the passwords that are set), one given in HELLO not checked | (pipelette) | done | `TestHelloNoPasswordAndFacts`, `TestHelloNoPasswordGiven` |
| `login: false`: no dialog, sessions run as the server's `account` (one of its accounts, an MPE user of PIPELINE; required) | (pipelette) | done | `TestMPEWithoutLogon`, `TestOptionErrors` |
| the admin web terminal, signed in already: no dialog | (pipelette) | done | `TestTerminalSignedIn` (admin) |

The forms backend's own sign-on panel is not shown on NS/VT: the forms
start signed on after HELLO.

## Character mode and record mode

A real MPE host reads lines that the terminal edits locally. Most
pipelette backends (the getty login, the shell, the menu) read a
character stream through the line discipline instead. The host serves
both, one read at a time with the client:

- **Character mode** (a stream reader): a read of count 1, unedited,
  echo off (or on with `echo: client`), is pending while the line
  discipline's reader waits (its idle hook), and re-armed before each
  key is fed to the line discipline. The login prompt, the shell's line
  editor and the full-screen menu work unchanged, with the server's
  echo. Writes carry flags 0, with the CR LF of the line discipline's
  output processing.
- **Record mode** (`session.ReadRecord`, the `mpe` backend): one read
  request carries the record's count, echo, edit mode, terminator and
  timeout; its completion is the record. The client edits the line with
  the AM negotiation's delete keys (BS, ^X). Nothing is re-armed: the
  next read is the backend's. Writes carry carriage control.

**The switch.** A new read request replaces the pending one in both
clients, so the host never aborts a read: it sends the driver control
that the new read needs, then the read. A completion that arrives for
the replaced read was sent before the client saw the new one; matched by
its id, its keys are typed ahead (with the CR that ended them, unless the
count or terminator did), never dropped and never given twice. Keys the
line discipline holds when a record read starts (typed in character
mode, already echoed) start the record. Break ends a record read in
progress with a break, which the backend handles (the MPE interpreter's
BREAK, then RESUME and READ PENDING); in character mode it remains the
interrupt character. In record mode with echo off, the client is asked
not to echo the CR (flag 0x2000: freevt3k would echo only an LF) and the
host writes CR LF itself, as MPE does after a password.

**Block mode** (form/hpblock: the forms backend on an HP 2392A). The
first block read asks for driver mode 2 alone and waits for the reply;
a refusal leaves the session in character mode and every later block
read is refused at once. In block mode the client's terminal does the
handshake of table 6-3 with the client itself: freevt3k (terminal type
10) writes DC1 to its terminal at each read, answers the terminal's DC2
with ESC h ESC c DC1 (home, keyboard locked, go) and sends the block
when the alternate terminator, RS, comes; the host sees only the
completion. The keys typed ahead in character mode stay for the next
character read. The next character or record read sets driver mode 1
again with its own driver request.

## Deviations

- **Delete keys in character mode.** The AM negotiation now names BS and
  ^X for record reads. A count-1 read is unedited, so the client never
  handles them there: the line discipline does.
- **Character-mode writes carry no carriage control.** The data has
  explicit CR LF, from the line discipline's output processing (ONLCR).
  Both clients show it as it is.
- **User block mode** (driver mode 3, FCONTROL 28/29) is not asked
  for: no backend needs it.
- **Block mode is asked for alone**, its reply awaited, the other
  driver settings in a second request: a refusal then changes nothing
  else in the client's driver (freevt3k applies the other bits of a
  request whose driver mode it refuses).
- **MPE control (8/0) is not sent**, even when HELLO gave `;TERM=`.
- **Passwords are case-sensitive** and have no MPE format check (MPE
  folds them to upper case, eight characters at most): an account's
  password is pipelette's, set in the admin UI.
- **One account, PIPELINE**: HELLO names it; the server's accounts are
  its users. There are no other accounts, no account or group
  passwords and no home group other than PUB.
- **TERM is the server's** `term` setting: NS/VT sends none. The admin
  web terminal is the exception: its TERM (xterm-256color unless
  another is chosen) comes as the connection's hint and is taken as the
  client's own, unless the server forces its term (`term_force`). The
  window is 80x24. The line discipline's erase character is BS, which HP
  terminals send for Backspace.
- **Where the two clients differ (pipelette works with both):**
  - Abort is type 3 in TTerm and type 4 (`kVTIOAbort`) in freevt3k.
    pipelette sends neither.
  - Driver control echo value 2 means "on" for TTerm and "off next" for
    freevt3k. pipelette sends 1 (off) or 3 (on), which both read the same.
  - TTerm takes echo from AM byte 16; freevt3k takes it from byte 17
    (echo control, off when 1). Both bytes are set.
  - The TM negotiation reply is the public 14-byte layout (terminal class
    4). TTerm reads only the status and link bytes and ignores the rest.
  - The terminate reply status is `80 00` from TTerm and `00 00` from
    freevt3k. Either is accepted.
  - The aborted-read status is `40 00` in TTerm and `80 00` in freevt3k.
    Only the reason (0x0400) is looked at.
  - The AM negotiation is 46 bytes in freevt3k's layout (TTerm needs 42),
    plus the break block. The block is freevt3k's and TTerm does not read
    it.
- **Break info "enabled" words are `01 01`.** freevt3k stores them in a
  one-byte boolean without a byte swap, so on a little-endian machine
  `00 01` would read as false. Found in the interop run, where ^Y did not
  break until this change.

## The admin web terminal's client

The admin UI's terminal (`internal/admin/termclient`, `hpvt.go`) is an
NS/VT client built on `vtwire`. It behaves as freevt3k does for a
terminal that is not an HP block-mode terminal (terminal type other than
10), xterm.js being none:

- AM negotiation answered (status `80 00`), TM negotiation request with
  the node name `PIPELETTE.ADMIN`.
- Reads edited locally as freevt3k's driver edits them: the echo of the
  driver control, BS (and DEL) and the AM negotiation's line delete
  (^X, echoed `!!!` CR LF) in edited reads, CR or the unedited
  terminator ending the line (not in the data; CR LF echoed unless the
  read has flag 0x2000), the alternate terminator ending an edited read
  (in the data, completion 0x0008), the count, the timeout (0x0800 with
  the keys typed so far), binary reads taking every byte. Keys typed
  while no read is pending are kept for the next one.
- Writes with carriage control framed as `termio.CarriageControl`
  does; a write completion sent when flag 0x1000 asks for one.
- Driver mode 2 refused with `10 00` / mask `10 00`, the other bits
  applied: the forms go on in character mode (`TestHPVTBlockModeRefused`
  in termclient).
- Ctrl-Y sends the break (class 6, index 1) while the host has enabled
  it, except in a binary read, where it is data; the read in progress
  ends and the keys typed ahead are dropped. Backspace sends BS, as an
  HP terminal's does (xterm.js sends DEL).
- Terminate answered (`80 00`), its reason shown, the session ended.
- No window size: the browser's size is not sent; the session is 80x24.

Tests: `TestMatrix` (every emulation over NS/VT, as over telnet, SSH
and raw TCP) and `TestHPVTRecordReads` in `internal/admin/termclient`.

## Interoperability notes

- **freevt3k** (SVN r11, built with `make linux` on dev-build) works
  end to end: sign-in, shell, per-key editing with BS, ^Y (index 1) and
  Break (its NUL key, index 0) interrupting `sleep`, and `exit` ending in
  Terminate, the reply, and a clean exit. freevt3k writes a DC1 to its
  local terminal before each read (its `-tt 10` default, the HP read
  trigger). On a VT-style terminal that is invisible. Without `-t` it
  drops keys typed while no read is pending. The host re-arms the read
  at once, and arms one as soon as the logon ends (before the backend
  writes), so only very fast typing could lose a key: a burst typed
  within a few tens of milliseconds of the first prompt after HELLO
  (keys 2 and 3 of "echo hello" at 20 ms each) is dropped by freevt3k
  itself, which reads it in one go while its count-1 read completes.
  Keys typed while a command prints are type-ahead, kept by the line
  discipline (`info` then `exit` typed at once logs out).
- **freevt3k and MPE accounts** (same build): a wrong password in
  HELLO gives CIERR 1441 and `MPE XL:` again; `HELLO TEST.PIPELINE`
  asks `ENTER USER (TEST) PASSWORD:`; HELLO in the session as
  MANAGER.PIPELINE asks `ENTER USER (MANAGER) PASSWORD:`, not echoed,
  and SHOWME shows `MANAGER.PIPELINE,PUB`; `HELLO MANAGER.SYS` gives
  CIERR 1437.
- **freevt3k in record mode** (the `mpe` backend, same build): HELLO
  with the password read echo off, SHOWME, LISTF, an unknown command,
  `RUN TESTCC` and every `RUN TESTREAD` read work: the terminator read
  returns `ab;` ended by the terminator (0x0008), the count read 5
  bytes, the echo-off read `hide` (BS edited by freevt3k, nothing
  echoed), the unedited read `x` BS `y`, the binary read CR BS ^Y and
  five letters, the timed read its partial `par` after 10 s (0x0800).
  ^Y during a read gives the BREAK prompt; RESUME shows READ PENDING and
  the read completes; BYE ends with Terminate and freevt3k exits 0.
  freevt3k echoes CR LF after a read ended by the count or the
  terminator, where MPE's FREAD moves nothing (FCONTROL 25): the line
  after such a read shows one blank line more than on an HP terminal.
- **freevt3k in block mode** (the `forms` backend, same build, driven
  by a script acting as an HP 2392A on freevt3k's terminal side): with
  `-tt 10` (its default) driver mode 2 is accepted; each block read
  shows the DC1 trigger, the script's DC2 is answered with ESC h ESC c
  DC1, and the GS-separated fields ended by RS come back as completion
  0x0008: sign-on (refused, then accepted), the menu, the fields panel
  (five fields), f5 and f3 (ESC t RS, ESC r RS), the terminal panel,
  sign-off with Terminate. freevt3k flushes what is typed after DC2
  until it has answered it: a terminal (or script) must wait for the
  DC1. With `-tt 18` it refuses driver mode 2 (status `10 00`, mask
  `10 00`): the forms go on in character mode, sign-on and menu by
  keys.
- **xhpterm** (freevt3k's HP 700/92 emulator, built on dev-build and
  run on Xvfb, keys sent with XTest, the screen read with its PrintScrn
  dump): over NS/VT (it only uses port 1570, terminal type 10) the
  sign-on, Tab between fields, Enter, f3, f5 and the fields typed in
  the hidden field all work; it answers ESC * s ^ with "X-hpterm" and
  separates fields with GS.
- **TTerm**: the scripted client in `hpvt_test.go` replays the bytes it
  sends. A manual TTerm check is in
  `docs/TESTING.md`. TTerm tries port 1570, then 1537 ("message mode").
  The protocol is the same on both, so a second server on 1537 covers
  the fallback.
- **Record mode with TTerm** (from its observed behaviour, not a
  reference): edit mode 3 only stops its LF echo instead of making the
  read binary, its terminator byte is used only in block mode, and its
  completions can exceed the count. The host takes the data as it
  comes: a binary or terminated read may end differently there.
- A key typed while a command is being interrupted (between the break
  and the next prompt) can be lost. This is the shell and line
  discipline's behaviour for any interrupt, telnet IP included, and is
  not specific to NS/VT.
