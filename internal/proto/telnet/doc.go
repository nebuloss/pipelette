// Package telnet is a telnet server: the Network Virtual Terminal, option
// negotiation, and an option registry the options in opts/ register into.
//
// It implements:
//
//   - RFC 854 (Telnet Protocol Specification): the NVT, IAC commands (NOP,
//     DM, BRK, IP, AO, AYT, EC, EL, GA, SB, SE), IAC doubling, and the
//     CR LF / CR NUL rules in both directions (writer.go, parser.go);
//   - RFC 855 (Telnet Option Specifications): subnegotiation, and refusal
//     of every option nobody registered;
//   - RFC 1143 (The Q Method of Implementing TELNET Option Negotiation):
//     the option state machine, exactly as its section 7 describes, so
//     no client can start a negotiation loop (q.go);
//   - RFC 1184 section 2.5: the EOF, SUSP and ABORT commands.
//
// The options and their RFCs are in package opts, one file each; the
// listener's "offer" list names which are proposed at connection.
// CONFORMANCE.md lists every requirement and the test proving it.
//
// Client commands act on the emulated line discipline as typing the
// matching special character would (IP and VINTR, EC and VERASE...),
// which is what telnetd does by writing that character into the pty.
//
// No TCP urgent data: Go has no portable way to send or read it, so a
// Synch is only its DM, sent and received in band (see CONFORMANCE.md).
package telnet
