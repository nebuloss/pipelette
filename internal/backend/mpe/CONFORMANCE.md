# Conformance: mpe

Implements: an **MPE/iX-style command interpreter** (HP 3000), from
HP's manuals: *MPE/iX Commands Reference Manual* (32650-90003), *MPE/iX
Intrinsics Reference Manual* (32650-90028: FREAD, FWRITE carriage
control table 4-10, FCONTROL), *Command Interpreter Access and Variables
Programmer's Guide* (32650-90011: predefined variables) and *MPE/iX Error
Messages Manual* Volume I (32650-90066: CI errors). It is a test
interpreter for terminal emulators, not an MPE: it imitates the dialog
and the record I/O, nothing of the operating system.

Status legend: **done** (implemented, test named), **refused** (on purpose,
the reason given), **delegated** (handled by another component, named),
**n/a** (does not apply to a server), **todo**.

Tests: `mpe_test.go` runs on telnet (termio.Stream, the server edits
lines); `internal/proto/hpvt/records_test.go` runs on NS/VT (the client
edits lines).

## Logon and identity

The logon is the host's, not this backend's: on NS/VT the protocol runs
MPE's logon (`internal/mpe`, see `internal/proto/hpvt/CONFORMANCE.md`)
whatever the emulation, and the session starts logged on. This backend
reads who it is from the session (the facts `mpe.user`, `mpe.account`,
`mpe.group`, `mpe.home`, `mpe.session`, `mpe.term`).

| Item | Source | Status | Test |
|---|---|---|---|
| the identity of an NS/VT logon: USER.PIPELINE, logon group, home group PUB, session name | HELLO | done (from the session) | `TestHelloForms` (hpvt) |
| on telnet, raw and SSH: the protocol's own sign-in (getty login, SSH auth); the identity is the account's name upper case when it is an MPE user name, else a user named from it (letters and digits, upper case, eight at most), of the account PIPELINE, as on NS/VT; home and logon group PUB | (pipelette) | done | `TestIdentityOnTelnet`, `TestCommands` |
| NS/VT without logon (`login: false`): the server's `account` (one of its accounts), a user of PIPELINE | (pipelette) | done | `TestMPEWithoutLogon` (hpvt) |
| the banner: `HP3000 Release: ... User Version: ... date`, then a line naming the system | HELLO example | done: the second line says the system is pipelette's | `TestCommands` |
| HELLO in a session: BYE's line, then a new logon | HELLO | done when the session was logged on by MPE's logon (NS/VT); else CIERR 1403 (no accounts to check against) | `TestHelloForms` (hpvt), `TestIdentityOnTelnet`, `TestMPEWithoutLogon` |
| HELP CIERR of a logon error (1402, 1424-1441, CIWARN 1452) | Error Messages | done (texts of `internal/mpe`) | `TestIdentityOnTelnet` |

## Commands

Command names are whole words (MPE takes no abbreviations), in any case;
a leading `:` is dropped; `!name` is replaced by the variable's value and
`!!` by `!` before the command runs.

| Command | Status | Test |
|---|---|---|
| SHOWME (user, release, current and logon times, CPU and connect, LDEVs) | done | `TestCommands` |
| SHOWJOB [STATUS / @ / @S / #Snnn] | done: this session only | `TestCommands` |
| SHOWTIME | done | `TestCommands` |
| LISTF [fileset][,0/1/2][;listfile]: @ # ? wildcards, FILE.GROUP.ACCOUNT | done: byte-stream files shown as 1B BA; -1 and -3 give CIERR 422; the list file is ignored | `TestCommands` |
| PRINT file [;START=][;END=] | done (;OUT, ;PAGE, ;NUM, ;UNN accepted and ignored) | `TestCommands` |
| SETVAR, SHOWVAR (@ shows the predefined ones too), DELETEVAR | done: strings, integers (decimal, %octal, $hex), booleans, a variable's value; no expressions (CIERR 8118) | `TestCommands`, `TestExpand` |
| predefined variables CIERROR, HPCIERR, HPCIERRMSG, HPACCOUNT, HPUSER, HPGROUP, HPHGROUP, HPJOBNAME, HPJOBNUM, HPJOBTYPE, HPINBREAK, HPINTERACTIVE, HPLDEVIN, HPLDEVLIST, HPCONNMINS, HPCPUSECS, HPDATEF, HPTIMEF, HPPROMPT, HPREDOSIZE, HPSYSNAME, HPVERSION, HPUSERVERSION | done; read-only ones give CIERR 8115, a wrong type 8137/8138/8139 | `TestCommands` |
| ECHO | done | `TestCommands` |
| HELP [command / program / CIERR n / CIWARN n] | done: pipelette's own texts | `TestCommands` |
| LISTREDO, DO [n / -n / text] | done | `TestCommands` |
| RUN prog [;PARM=n], and the implied RUN (a program's name alone) | done for the test programs; another name gives CIERR 622 | `TestCommands`, `TestRecordReadsOnTelnet` |
| BYE, EXIT: `CPU=n. CONNECT=n. date` | done (CPU is one second per ten commands; connect minutes rounded up) | `TestCommands` |
| unknown command: `UNKNOWN COMMAND NAME. (CIERR 975)` | done | `TestCommands` |

## BREAK

| Item | Status | Test |
|---|---|---|
| Break during a program's read suspends it; the CI prompts in BREAK (HPINBREAK, SHOWME's IN BREAK) | done: Break on NS/VT, telnet BRK, SSH break; the interrupt character (^C, telnet IP) on stream transports | `TestMPEBreakAndStaleRead`, `TestRecordReadsOnTelnet` |
| RESUME: `READ PENDING`, the same read again | done | same |
| ABORT: CIERR 989 | done; parameters give 991 | `TestMPEBreakAndStaleRead` |
| BYE, HELLO or RUN in BREAK: `ABORT? (YES/NO)`; NO gives CIERR 986 | done | `TestRecordReadsOnTelnet` |
| RESUME or ABORT outside BREAK: CIERR 1686 | done | `TestCommands` |
| Break during a command's output (no program) | done: the command stops, the prompt returns | |
| Break at the prompt: a new prompt | done | `TestMPEBreakAndStaleRead` |

## Record I/O (the test programs)

`RUN TESTCC` writes one record per carriage-control family of FWRITE's
table 4-10, each saying what the terminal should have done: page eject
(%61) with prespace, single (%40), double (%60), triple (%55), skip 0
(%200: CR only, the next line overwrites), no space (%53 "+"), skip n
(%202), no space no return (%320: three records on one line), prespace
double and skip (%60 and %203 with flag), control 0 and another code
(%104: single). Tests: `TestMPECarriageControl`,
`TestCarriageControlOnTelnet`.

`RUN TESTREAD` (`;PARM=n` for one) runs six reads and shows for each the
byte count, how it ended, the time, a hex dump and the printable text:

| n | Read | MPE equivalent | Test |
|---|---|---|---|
| 1 | timed, 10 s | FCONTROL 4 | `TestMPERecordReads`; `TestStreamTimeoutBreakCancel` |
| 2 | echo off | FCONTROL 13 | both |
| 3 | binary, 8 bytes, 60 s | FCONTROL 27: only the count ends it | both |
| 4 | edited, `;` alternate terminator, in the data | FCONTROL 25 | both |
| 5 | count of 5 | FREAD's length | both |
| 6 | unedited, BS is data | FCONTROL 41 | `TestMPEBreakAndStaleRead` |

## Deviations

- Files are the session's in-memory files: the home group is the root
  directory, other groups its top-level directories. A file name becomes
  an MPE name (letters and digits before the first ".", upper case,
  eight at most); names that give none, or one already taken, are not
  shown.
- No options: the account and group the backend once took as options
  come from the logon (NS/VT) or the account's name (other protocols).
  On telnet and raw the sign-in is the getty login, not HELLO: the
  backend is no longer a Greeter.
- No capabilities, no group passwords, no UDCs, no command files, no
  expressions in SETVAR, no `:JOB`.
- On stream transports the first record read puts the line discipline
  in raw input for the rest of the session, so keys typed between reads
  reach the next read as typed. The interrupt character typed while no
  read is in progress therefore breaks the next read, not the output in
  progress (telnet BRK and SSH break act at once).
- The texts of CIERR 1428 and 1501 and of CIERR/CIWARN 8121, 8124, 8136
  and 8139 were not checked against the manual (res/text/errors.txt).

## Interoperability notes

- freevt3k: see `internal/proto/hpvt/CONFORMANCE.md` and the report of
  the interop run.
