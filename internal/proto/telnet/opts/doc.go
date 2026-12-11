// Package opts holds the telnet options pipelette implements, one file
// per option, each registering itself in telnet.Options from its init.
// Adding an option (COM-PORT-OPTION, START_TLS...) is a new file here.
//
// Specifications, one per file:
//
//   - RFC 856 TRANSMIT-BINARY (binary.go)
//   - RFC 857 ECHO (echo.go)
//   - RFC 858 SUPPRESS-GO-AHEAD (sga.go)
//   - RFC 859 STATUS (status.go)
//   - RFC 860 TIMING-MARK (timingmark.go)
//   - RFC 727 LOGOUT (logout.go)
//   - RFC 1091 TERMINAL-TYPE (ttype.go)
//   - RFC 885 END-OF-RECORD (eor.go)
//   - RFC 1073 NAWS (naws.go)
//   - RFC 1079 TERMINAL-SPEED (tspeed.go)
//   - RFC 1372 TOGGLE-FLOW-CONTROL (lflow.go)
//   - RFC 1184 LINEMODE (linemode.go)
//   - RFC 1096 X-DISPLAY-LOCATION (xdisploc.go)
//   - RFC 1408 ENVIRON, with the RFC 1571 heuristics (environ.go, env.go)
//   - RFC 1572 NEW-ENVIRON (newenviron.go, env.go)
//   - RFC 2941 AUTHENTICATION, refused (authentication.go)
//   - RFC 2946 ENCRYPT, refused (encrypt.go)
//
// The core (negotiation, NVT rules, commands) is package telnet;
// CONFORMANCE.md there covers the options too.
package opts
