# Conformance: emulated line discipline

Implements the parts of the **POSIX General Terminal Interface** (IEEE
Std 1003.1-2017, Base Definitions chapter 11, and `<termios.h>`) that
exist without hardware, with **Linux** behaviour where POSIX leaves a
choice (ECHOCTL, ECHOKE, IUTF8 are Linux extensions).

| Section | Requirement | Status | Test |
|---|---|---|---|
| 11.1.6 canonical mode | input assembled in lines, delimited by NL, EOL, EOL2 or EOF; a read returns at most one line | done | `TestCanonicalLineAndEcho`, `TestOneLinePerRead` |
| 11.1.6 | ERASE and KILL edit the current line | done | `TestEraseDELAndCaret`, `TestWordEraseAndKill` |
| 11.1.6 | MAX_CANON limit: excess characters discarded | done (4095, Linux) | `TestLineLimitAndOverrun` |
| 11.1.7 non-canonical mode | input available without line assembly | done (MIN=1, TIME=0 behaviour) | `TestRawMode` |
| 11.1.7 | MIN / TIME values | todo (no protocol needs them yet) | |
| 11.1.9 special characters | INTR, QUIT, SUSP generate signals with ISIG and are discarded | done (signal is a session event; Read returns ErrInterrupted) | `TestInterrupt` |
| 11.1.9 | ERASE, KILL, EOF, EOL, START, STOP | done | `TestEOF`, `TestFlowControl` |
| 11.1.9 | `_POSIX_VDISABLE` disables a character | done (value 0) | `TestStty` (shell) |
| 11.1.9 | NL and CR are not changeable | done | |
| 11.2.2 input modes | ICRNL, INLCR, IGNCR, ISTRIP, IXON, IXANY | done | `TestInputMapping`, `TestFlowControl` |
| 11.2.2 | IXOFF, BRKINT, IGNBRK, INPCK, PARMRK, IGNPAR | n/a (no line; BREAK is a session event) | |
| 11.2.3 output modes | OPOST, ONLCR, OCRNL, ONOCR, ONLRET | done | `TestOutputProcessing` |
| 11.2.3 | delays (NLDLY, CRDLY...), OFILL | n/a | |
| 11.2.4 control modes | baud rate, CSIZE, parity | todo (milestone 5, `linespeed`) | |
| 11.2.5 local modes | ECHO, ECHOE, ECHOK, ECHONL, ICANON, ISIG, IEXTEN, NOFLSH | done | `TestServerEchoOff`, `TestEchoNL`, `TestInterrupt` |
| 11.2.5 | TOSTOP | n/a (no job control) | |
| protocol hooks | functions carried as commands (telnet IP, EC, EL, ABORT, SUSP, EOF) act as typing the special character, even when it is disabled (`Special`); AO's output discarding (`SetDiscard`); "program waits for input" notification (`OnIdle`, `Waiting`) | done (pipelette extension, no POSIX equivalent) | `TestSpecialInterrupt`, `TestSpecialEraseAndKill`, `TestSpecialEOF`, `TestSetDiscard`, `TestOnIdle`, `TestWaiting` |
| Linux | ECHOCTL (^X echo), ECHOKE, IUTF8 (erase a whole UTF-8 character), VWERASE, VREPRINT, VLNEXT, VDISCARD | done | `TestEraseUTF8`, `TestReprint`, `TestLiteralNext`, `TestDiscard` |

## Deviations

- Input not read within 1 MiB is dropped and counted (`Overruns`); a
  kernel drops at a smaller buffer size.
- With ECHOE, erasing a tab moves back one column (Linux recomputes the
  tab's width).
- Wide characters erase as one column.

## Interoperability notes

SSH clients send their special characters in `pty-req`; PuTTY sends
`VERASE` = `^?` by default and `^H` when "Backspace key" is set to
Control-H. A mismatch with what the key actually sends is visible with
the shell's `keys` and `stty` commands.

## Raw input for a program's own line editor

`SetRawInput` is not a termios mode: it stands for a program that puts
the terminal in raw mode for its own line editing (bash's readline) and
back afterwards, without touching the stored modes, so `stty` and the
protocol's changes made meanwhile hold. Bytes reach `Read` untouched; a
telnet EC, EL or IP (`Special`) arrives as the erase, kill or interrupt
character. A partial line typed before, in canonical mode (keys typed
while a command still ran, echoed already), becomes readable first, as
when ICANON is turned off (`SetModes`): type-ahead is never lost. Tests:
`TestRawInput`, `TestRawInputKeepsTypeAhead`.

## Read deadline

`SetReadDeadline` gives a program the timed read POSIX offers with
`VMIN = 0`, `VTIME > 0` or `select(2)`: past the deadline a `Read` with
nothing queued returns `os.ErrDeadlineExceeded` (as a `net.Conn` does);
queued input is returned first. The shell's `kermit` uses it for the
Kermit protocol's timeouts. Test: `TestReadDeadline`.
