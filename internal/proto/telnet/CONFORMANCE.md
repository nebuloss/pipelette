# Conformance: telnet

Implements: **RFC 854** (Telnet Protocol Specification), **RFC 855**
(Telnet Option Specifications), **RFC 1143** (The Q Method of
Implementing TELNET Option Negotiation), and the options in `opts/`:
RFC 856, 857, 858, 859, 860, 727, 885, 1091, 1073, 1079, 1372, 1184,
1096, 1408 with RFC 1571, 1572, 779, 2066; RFC 2941 and RFC 2946 refused.
TN3270/TN3270E and TN5250 are block modes: `tn3270/`, `tn5250/`.

Status legend: **done** (implemented, test named), **refused** (on purpose,
the reason given), **delegated** (handled by another component, named),
**n/a** (does not apply to a server), **todo**.

Tests are in `telnet_test.go` (end to end, byte level, through
`plugintest`), `q_test.go`, `parser_test.go` (with `FuzzParser`),
`writer_test.go`, `conn_test.go`, `opts/opts_test.go`, and
`internal/ldisc/special_test.go`.

## RFC 854: Telnet Protocol Specification

| Section | Requirement | Status | Test |
|---|---|---|---|
| General considerations | a party may refuse a request to enable, and MUST never refuse a request to disable | done (Q method: WONT/DONT always accepted) | `TestQMethodTables`, `TestRefusedOptions` |
| 3a | parties may only request a change in option status, not announce the current mode | done (Q method: no request for the current state) | `TestQMethodTables` |
| 3b | a request to enter the current mode SHOULD not be acknowledged; a response is required to requests for a change, even if refused | done | `TestQMethodLoopPrevention`, `TestRefusedOptions` |
| 3c | an option command MUST be inserted in the data stream where it takes effect | done (BINARY switches the NVT rules at the exact point; ECHO switches the line discipline's echo at the state change) | `TestNewlinesAndBinary`, `TestWriterBinary` |
| General considerations | rejected requests SHOULD not be repeated until something changes | done (offers sent once; LINEMODE echo requests only on a mode change) | `TestQMethodLoopPrevention`, `TestLinemode` |
| NVT, GA | without SUPPRESS-GO-AHEAD, the server MUST transmit GA when it waits for input | done (when the program's read blocks) | `TestGoAheadAndEndOfRecord` |
| IP | SHOULD be implemented | done: like typing VINTR (signal, line flushed, next read interrupted; the character itself without ISIG) | `TestCommands`, `TestInterruptProcess`, `TestSpecialInterrupt` |
| AO | let the process run without sending its output, clear pending output, "send a Synch to the user" | done: output discarded until the program waits for input again (nothing if it already waits); IAC DM sent in band | `TestCommands`, `TestAbortOutputUntilIdle` |
| AYT | send back visible evidence | done (`[pipelette: yes]`, from `text/ayt.txt`) | `TestCommands` |
| EC, EL | delete the last character / the current line | done: the line discipline's erase / kill (as data in non-canonical mode) | `TestCommands`, `TestSpecialEraseAndKill` |
| BRK | the Break key | done (`session.Break`) | `TestBreakIsASessionEvent` |
| NOP, GA (received), DM in normal mode | no operation | done | `TestCommands`, `TestParser` |
| Synch | sent with TCP urgent mode, DM as the last urgent octet | refused: Go has no portable access to TCP urgent data; DM is sent in band | `TestCommands` |
| Synch | on Urgent, discard data (not commands) until DM | refused: urgent mode cannot be detected; DM is a no-op. An IAC whose DM the socket removed (urgent byte out of band) is detected and the following byte kept as data | `TestParser` ("orphan IAC") |
| NVT printer | CR LF MUST be the new line; CR NUL a bare CR; a NUL MUST follow a CR not followed by LF | done (server to client, non-binary) | `TestWriterNVT`, `TestNewlinesAndBinary` |
| NVT printer | a NUL received after a CR SHOULD be stripped | done (CR LF and CR NUL both reach the line discipline as CR) | `TestParser`, `TestNewlinesAndBinary` |
| Command structure | IAC as data MUST be doubled; commands only follow IAC | done, both directions and in subnegotiations | `TestParser`, `TestWriterNVT`, `TestNewlinesAndBinary`, `TestInitialNegotiation` (NAWS 255) |
| Command structure | codes 240 to 255 | done (plus EOF, SUSP, ABORT of RFC 1184 and EOR of RFC 885) | `TestParser` |

## RFC 855: Telnet Option Specifications

| Section | Requirement | Status | Test |
|---|---|---|---|
| 1 | an unknown option requested with WILL is refused with DONT, with DO by WONT | done | `TestRefusedOptions` |
| 3 | subnegotiation `IAC SB option ... IAC SE`, IAC doubled inside | done | `TestParser`, `TestInitialNegotiation` |
| 3 | subnegotiation only after the option is agreed | done (ignored and logged otherwise) | `TestRefusedOptions` |
| 3 | anything but IAC IAC or IAC SE inside SB is undefined | done: taken as a lost IAC SE (as BSD telnetd), the command is processed; logged | `TestParser` |
| | subnegotiations longer than 8192 bytes | dropped and logged (a limit of ours) | `TestParserOversizedSub` |

## RFC 1143: the Q method

| Section | Requirement | Status | Test |
|---|---|---|---|
| 7 | implementations SHOULD follow the example state machine: us/him NO, YES, WANTNO, WANTYES, with the queue bit | done, every row | `TestQMethodTables` |
| 7 | an option is enabled if and only if its state is YES | done (handlers are told on entering and leaving YES) | `TestQMethodTables`, `TestTimingMark` |
| 7 | "Error" cases: diagnostics MAY be produced | done (`telnet.q-error` warning) | |
| 4-6 | no negotiation loop whatever the peer sends | done | `TestQMethodNoLoop`, `TestQMethodLoopPrevention`, `FuzzParser` |

## Options

| Spec | Requirement | Status | Test |
|---|---|---|---|
| RFC 856 BINARY | each direction negotiated separately; in binary, the NVT CR rules do not apply (IAC still doubled) | done, accepted both ways | `TestNewlinesAndBinary`, `TestWriterBinary` |
| RFC 857 ECHO | the side that WILL ECHO echoes; the default is no echo by the remote side | done: WILL ECHO offered, the line discipline echoes only while enabled | `TestEchoOnOff`, `TestInitialNegotiation` |
| RFC 857 ECHO | both sides echoing is to be avoided | done: the client's WILL ECHO is refused | `TestEchoOnOff` |
| RFC 858 SGA | each direction separately; GA sent when not suppressed | done | `TestGoAheadAndEndOfRecord`, `TestInitialNegotiation` |
| RFC 859 STATUS | only the DO side sends SEND, only the WILL side IS | done | `TestStatus` |
| RFC 859 STATUS | IS lists WILL / DO of every option in effect, SE doubled | done | `TestStatus` |
| RFC 859 STATUS | IS MAY carry SB parameters | refused: not needed, the facts show them | |
| RFC 860 TIMING-MARK | DO answered WILL at the appropriate place; DONT notifies an ignored WILL | done (every DO answered) | `TestTimingMark` |
| RFC 727 LOGOUT | DO LOGOUT answered WILL LOGOUT, then logout, even if the client closes at once | done | `TestLogout` |
| RFC 727 LOGOUT | server auto-logout warning (WILL LOGOUT) | n/a: no idle logout | |
| RFC 885 EOR | each direction separately; IAC EOR treated as NOP when off | done (off unless offered; sent when the program waits for input). In record mode (a block-mode terminal: `tn3270/`), IAC EOR ends each record both ways | `TestGoAheadAndEndOfRecord`, `TestParser`, `tn3270.TestClassic` |
| RFC 1091 TTYPE | only the server sends SEND, only in response the client sends IS | done | `TestInitialNegotiation` |
| RFC 1091 TTYPE | the list ends when the same name comes twice; servers MUST not loop on old clients | done (also ends when the first name comes back, and after 16 names) | `TestTerminalTypeEnds` |
| RFC 1091 TTYPE | names are case-insensitive, at most 40 characters | done (TERM lower-cased; longer names truncated, logged) | `TestTerminalTypeEnds`, `TestNvtName` |
| RFC 1091 TTYPE | servers SHOULD keep the current name and the list available | done (`TERM`, fact `telnet.terminal-type.names`) | `TestInitialNegotiation` |
| RFC 1073 NAWS | width and height as 16-bit values, 255 doubled | done | `TestInitialNegotiation` |
| RFC 1073 NAWS | zero means unknown | done (that dimension is kept) | `TestInitialNegotiation` |
| RFC 1079 TSPEED | SEND / IS "tx,rx", only in response | done | `TestInitialNegotiation`, `TestParseSpeed` |
| RFC 1372 LFLOW | no subnegotiation before DO and WILL; the DO side SHOULD send RESTART-ANY or RESTART-XON | done: the line discipline's IXON / IXANY are sent, and updated when a program changes them | `TestLinemode` |
| RFC 1372 LFLOW | the WILL side applies ON / OFF / RESTART-ANY / RESTART-XON | done (IXON / IXANY of the line discipline) | `TestFlowControl` |
| RFC 1184 LINEMODE | DO LINEMODE only from the server, never in both directions | done (off unless `"linemode": true`; DO from the client refused) | `TestLinemodeOffByDefault`, `TestLinemode` |
| RFC 1184 2.2 | MODE: the server initiates; the client MUST agree with EDIT and TRAPSIG; ACK rules; a mode in use is ignored | done (EDIT = ICANON, TRAPSIG = ISIG) | `TestLinemode` |
| RFC 1184 2.2 | with LINEMODE, TOGGLE-FLOW-CONTROL SHOULD also be negotiated | done (offered together) | `TestLinemode` |
| RFC 1184 2.3, 5.7 | FORWARDMASK only from the DO side | done: never requested; a client's DO FORWARDMASK answered WONT FORWARDMASK | `TestLinemode` |
| RFC 1184 2.4, 5.5, 5.9 | SLC: 0 DEFAULT 0 / 0 VALUE 0 answered with every function; agreeing replies carry ACK; disagreeing at a lower level; ACKed triples not answered; unsupported functions as SLC_DEFAULT | done, mapped to the line discipline's characters | `TestLinemode` |
| RFC 1184 2.5 | EOF, SUSP, ABORT | done (VEOF, VSUSP, VQUIT) | `TestParser`, `TestSpecialEOF` |
| RFC 1184 5.2, 5.3 | end of line CR LF; the server does all output processing | done (line discipline and NVT writer) | `TestLinemode` |
| RFC 1184 5.8 | whenever an IAC AO is received, a Synch MUST be returned | done, DM in band (see RFC 854 Synch) | `TestCommands` |
| RFC 1096 XDISPLOC | SEND / IS | done, recorded as `DISPLAY` | `TestInitialNegotiation` |
| RFC 779 SEND-LOCATION | the WILL side sends its location unasked | done: offered (DO), recorded; an IPv4 address in hex or decimal (TTerm) is decoded | `TestSendLocationAndCharset`, `TestLocationIP` |
| RFC 2066 CHARSET | REQUEST answered ACCEPTED (one of the list) or REJECTED | done: accepted when the client asks, not offered; UTF-8, US-ASCII, ISO-8859-1 known | `TestSendLocationAndCharset` |
| RFC 2066 CHARSET | TTABLE-IS | refused: TTABLE-REJECTED (no translation tables) | |
| RFC 1408 ENVIRON | SEND / IS / INFO, VAR VALUE ESC USERVAR | done; not offered by default | `TestOldEnvironReversedCodes` |
| RFC 1571 3 | server heuristics to detect reversed VAR / VALUE | done, every rule of section 5 | `TestEnvReversedHeuristics`, `TestOldEnvironReversedCodes` |
| RFC 1572 NEW-ENVIRON | only the DO side sends SEND, only the WILL side IS / INFO | done | `TestNewEnvironUserSkipsLoginName` |
| RFC 1572 NEW-ENVIRON | undefined (no VALUE) vs empty variables; ESC quoting | done | `TestNewEnvironUserSkipsLoginName`, `TestEnvParse` |
| RFC 1572 7 | care with variables set before login | done: USER only pre-fills the name, the password is still asked; at most 64 variables | `TestNewEnvironUserSkipsLoginName` |
| RFC 4777 5 (with RFC 1572) | IBMRSEED / IBMSUBSPW are binary or a password | done: the environment shows IBMRSEED in hexadecimal and IBMSUBSPW as its length; the value sent stays on the connection for the 5250 block mode (`Conn.EnvRaw`), which can SEND again (`Conn.AskEnv`) | `TestAutoSignOnPlain` (tn5250) |
| RFC 2941 AUTHENTICATION | | refused (DONT / WONT, logged): no telnet authentication | `TestRefusedOptions` |
| RFC 2946 ENCRYPT | | refused (DONT / WONT, logged): no home-made cryptography | `TestRefusedOptions` |

## Deviations

- **No TCP urgent data.** Sending a Synch needs `MSG_OOB` and detecting
  one needs `SIOCATMARK`, neither portable in Go. pipelette sends the DM
  in band (after AO) and treats a received DM as a no-op. Since Linux
  removes the urgent byte (the DM) from the stream, a client's Synch
  arrives as an orphan IAC: the parser keeps the following byte as data.
- **AO** discards the program's output until it next waits for input, so
  the prompt printed just before that wait is discarded too (RFC 854's
  example keeps it); a program already waiting has nothing discarded.
- **TERMINAL-TYPE:** after a list that ended by a repeat, one more SEND
  brings a new-style client back to its first name (RFC 1091 section 6),
  which is the TERM pipelette uses; its answer is not acted upon.
- **Client CR LF in binary mode** is passed unchanged (RFC 856): with the
  line discipline's ICRNL, CR LF then makes two line ends.
- **LINEMODE and login:** the server waits (negotiation timeout) for the
  client's SLC so that special characters are set before the login dialog
  saves and later restores the modes.

## Interoperability notes

- inetutils `telnet` 2.x answers every default offer, sends NAWS 0x0 when
  its terminal has no size, sends `DISPLAY` twice in NEW-ENVIRON, sends
  USER only with `-l`, exports a full SLC table under LINEMODE and acks
  MODE EDIT|TRAPSIG. Checked by hand against this server.
- PuTTY: not tried yet (needs the deployed server, milestone 4).
