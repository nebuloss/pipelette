# Conformance: hpvt

Implements: the **host side of HP NS/VT** (Network Services Virtual
Terminal, HP 3000), character at a time. HP's *NS Message Formats
Reference Manual* (5958-8523 / 91790-61024) is not public. The protocol
comes from two clients that agree on the wire:

- **freevt3k**'s layouts follow HP's manual "as modified by experience"
  against real HP 3000 hosts: they are the reference.
- **TTerm for Linux**, a working client (a private product, not a
  reference): where it differs, pipelette stays compatible with both
  when it can, and the difference is listed as a TTerm quirk.
- **freevt3k** (GPL, SVN revision 11, `freevt3k/vt.h` and `vtconn.c`),
  read as a specification; no code was copied.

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
| 0/1 | AM negotiation request: echo (16), echo control (17), delete keys 0 (18-21), no type-ahead (22-24), break info block at 46 | TTerm; freevt3k `tVTMAMNegotiationRequest` | done, 54 bytes (46 without break) | `TestAMNegotiation`, `TestNegotiation` |
| 1/0 | TM negotiation reply: `80 00` accepted, `00` link accepted | TTerm; freevt3k `ProcessTMNegotiationResponse` | done, 14 bytes | `TestWorkedExchangeClientMessages`, `TestNegotiation` |
| 4/0 | set break: index 1 (system break) enabled | TTerm; freevt3k `ProcessSetBreakRequest` | done, unless `break: false` | `TestWorkedExchangeHostMessages`, `TestBreakDisabled` |
| 4/1 | terminal driver control: echo (1 off / 3 on), edit mode 2 (unedited), byte 14 CR | TTerm; freevt3k `ProcessDriverControlRequest` | done | `TestWorkedExchangeHostMessages`, `TestNegotiation`, `TestClientEcho` |
| 2/0 | read: flags 0x2000 (no LF echo after CR), count 1, timeout 0 | TTerm; freevt3k `ProcessReadRequest` | done, one always pending | `TestWorkedExchangeHostMessages`, `TestPerKeyInput` |
| 2/1 | write: flags 0 (no carriage control, no completion), data as the line discipline produced it | TTerm; freevt3k `ProcessWriteRequest` | done | `TestWorkedExchangeHostMessages`, `TestLoginAndShell` |
| 0/2 | terminate: type 0 (agreed), a reason from the table below; then wait for the reply (5 s), then close | TTerm; freevt3k `ProcessTerminationRequest` | done | `TestLoginAndShell`, `TestLoginFailedTerminates`, `TestBadNegotiationTerminates`, `TestReasonText` |
| 2/3 | abort the pending read | TTerm | refused: never needed, the pending read stays valid (a new read replaces it); avoids TTerm's garbage completion | |
| 0/3 | logon info request | TTerm | n/a: carries nothing the host needs | |
| 7/0 | answer to a break | TTerm | refused: TTerm ignores it, freevt3k's docs say none exists | |
| 8/0 | MPE control (term type, type-ahead) | TTerm | n/a: TTerm only logs the term type; type-ahead is off | |
| 10/0 | undocumented / FDEVICECONTROL | TTerm; freevt3k `ProcessFDCControlReq` | n/a | |

## Messages, client to host

| cls/typ | Message | Source | Status | Test |
|---|---|---|---|---|
| 1/1 | AM negotiation reply: status `80 00` checked, the rest ignored | TTerm; freevt3k `ProcessAMNegotiationRequest` | done; another status ends the connection | `TestWorkedExchangeClientMessages`, `TestNegotiation` |
| 0/0 | TM negotiation request: node name (length at 18, name at 20) | TTerm; freevt3k `tVTMTMNegotiationRequest` | done: answered, node name kept as the fact `hpvt.node` | `TestWorkedExchangeClientMessages`, `TestLoginAndShell` |
| 3/0 | read completion: status, reason, count, data | TTerm; freevt3k `VTSendData` | done: data fed to the session; an empty completion is CR | `TestWorkedExchangeClientMessages`, `TestPerKeyInput` |
| 3/0 | aborted (reason 0x0400) or timed out (0x0800) | TTerm | done: no data taken, the count ignored (TTerm leaves it uninitialised) | `TestWorkedExchangeClientMessages` |
| 3/1, 3/3 | write completion, abort reply | TTerm | done: consumed | |
| 5/0, 5/1 | set break and driver control replies | TTerm | done: a status other than `80 00` is logged | `TestNegotiation` |
| 6/x | break: index 1 (TTerm's Break and ^Y; freevt3k's ^Y), 0 (freevt3k's Break) | TTerm; freevt3k `GenerateApplControlReq` | done: the session's break event and interrupt (VINTR), then a fresh read | `TestBreakInterrupts`, interop |
| 1/2 | terminate reply | TTerm; freevt3k `ProcessTerminationRequest` | done: any status accepted | `TestLoginAndShell` |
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
| 6 | logon failed | 32 REMOTE SESSION LOGON FAILED (logon timed out, break during logon, CI aborted) | three wrong passwords, or the login timeout |
| 7 | init failed | 35 VT INITIALIZATION FAILED (internal error or resource shortage) | the backend cannot run (turned off, unknown) or fails |
| 8 | no device | 50 VT TERMINATED, PSEUDO TERMINAL UNAVAILABLE (also 26, 29, 34, 51, 52) | never: over `max_conns` the server closes the connection before NS/VT starts |

The logs name both: "Ended the NS/VT session" with `reason="logon failed
(VT 32)"`.

## Deviations

- **Character at a time, not line at a time.** A real MPE host reads
  lines that the terminal edits locally. pipelette's backends read a
  character stream through its line discipline. So the host keeps a read
  of count 1 pending, with the client's echo and line editing off. The
  login prompt, the shell's line editor and the full-screen menu then work
  unchanged, with the server's echo. The AM negotiation's delete keys are
  0 and edit mode is off: with count 1 the client's line buffer is always
  empty, so a delete key it handled itself would just be lost.
- **No carriage control.** Writes carry flags 0. The data has explicit
  CR LF, from the line discipline's output processing (ONLCR). Both
  clients show it as it is.
- **TERM is the server's** `term` setting: NS/VT sends none. The window
  is 80x24. The line discipline's erase character is BS, which HP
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

## Interoperability notes

- **freevt3k** (SVN r11, built with `make linux` on dev-build) works
  end to end: sign-in, shell, per-key editing with BS, ^Y (index 1) and
  Break (its NUL key, index 0) interrupting `sleep`, and `exit` ending in
  Terminate, the reply, and a clean exit. freevt3k writes a DC1 to its
  local terminal before each read (its `-tt 10` default, the HP read
  trigger). On a VT-style terminal that is invisible. Without `-t` it
  drops keys typed while no read is pending. The host re-arms the read
  at once, so only very fast typing could lose a key.
- **TTerm**: the scripted client in `hpvt_test.go` replays the bytes it
  sends. A manual TTerm check is in
  `docs/TESTING.md`. TTerm tries port 1570, then 1537 ("message mode").
  The protocol is the same on both, so a second server on 1537 covers
  the fallback.
- A key typed while a command is being interrupted (between the break
  and the next prompt) can be lost. This is the shell and line
  discipline's behaviour for any interrupt, telnet IP included, and is
  not specific to NS/VT.
