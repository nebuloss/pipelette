package telnet

import "fmt"

// Commands (RFC 854, "TELNET COMMAND STRUCTURE"; EOR from RFC 885; EOF,
// SUSP and ABORT from RFC 1184 section 2.5).
const (
	EOF   byte = 236
	SUSP  byte = 237
	ABORT byte = 238
	EOR   byte = 239
	SE    byte = 240
	NOP   byte = 241
	DM    byte = 242
	BRK   byte = 243
	IP    byte = 244
	AO    byte = 245
	AYT   byte = 246
	EC    byte = 247
	EL    byte = 248
	GA    byte = 249
	SB    byte = 250
	WILL  byte = 251
	WONT  byte = 252
	DO    byte = 253
	DONT  byte = 254
	IAC   byte = 255
)

// Option codes (IANA "Telnet Options" registry). Options implemented in
// opts/ use these; a new option may define its own constant instead.
const (
	OptBinary     byte = 0  // RFC 856
	OptEcho       byte = 1  // RFC 857
	OptSGA        byte = 3  // RFC 858
	OptStatus     byte = 5  // RFC 859
	OptTimingMark byte = 6  // RFC 860
	OptLogout     byte = 18 // RFC 727
	OptSendLoc    byte = 23 // RFC 779
	OptTType      byte = 24 // RFC 1091
	OptEOR        byte = 25 // RFC 885
	OptTN3270E    byte = 40 // RFC 2355
	OptCharset    byte = 42 // RFC 2066
	OptNAWS       byte = 31 // RFC 1073
	OptTSpeed     byte = 32 // RFC 1079
	OptLFlow      byte = 33 // RFC 1372
	OptLinemode   byte = 34 // RFC 1184
	OptXDispLoc   byte = 35 // RFC 1096
	OptEnviron    byte = 36 // RFC 1408
	OptAuth       byte = 37 // RFC 2941
	OptEncrypt    byte = 38 // RFC 2946
	OptNewEnviron byte = 39 // RFC 1572
)

// Common subnegotiation verbs (RFC 1091, 1079, 1096, 859, 1408, 1572).
const (
	SubIS   byte = 0
	SubSEND byte = 1
	SubINFO byte = 2
)

var cmdNames = map[byte]string{
	EOF: "EOF", SUSP: "SUSP", ABORT: "ABORT", EOR: "EOR", SE: "SE", NOP: "NOP",
	DM: "DM", BRK: "BRK", IP: "IP", AO: "AO", AYT: "AYT", EC: "EC", EL: "EL",
	GA: "GA", SB: "SB", WILL: "WILL", WONT: "WONT", DO: "DO", DONT: "DONT", IAC: "IAC",
}

// CommandName spells a command byte for logs.
func CommandName(b byte) string {
	if n, ok := cmdNames[b]; ok {
		return n
	}
	return fmt.Sprintf("cmd(%d)", b)
}
