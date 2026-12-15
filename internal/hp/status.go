package hp

import (
	"fmt"
	"strings"
)

// Status requests (section VII). Each reply is a short block transfer:
// it waits for DC1 under the default straps (see HandshakeFor) and ends
// with CR (CR LF with auto line feed) in character and block line mode,
// with the block terminator in block page mode (7-1).
const (
	TerminalIDRequest      = "\x1b*s^"
	PrimaryStatusRequest   = "\x1b^"
	SecondaryStatusRequest = "\x1b~"
	DeviceStatusRequest    = "\x1b&p4^" // the external printer (A-6)
)

// DefaultTerminalID is the 2392A's Terminal Id (7-2); the 700/92 and
// 700/94 answer 70092 and 70094, and any terminal answers what its
// configuration menu says.
const DefaultTerminalID = "2392A"

// trimReply removes the terminator of a status reply: CR, LF, RS, or a
// DC2/DC1 handshake character left in front.
func trimReply(s string) string {
	s = strings.TrimLeft(s, "\x11\x12")
	return strings.TrimRight(s, "\r\n\x1e")
}

// ParseTerminalID reads the reply to TerminalIDRequest: five characters
// and a terminator.
func ParseTerminalID(reply string) (string, error) {
	id := trimReply(reply)
	if len(id) != 5 {
		return "", fmt.Errorf("hp: terminal ID %q: not 5 characters", id)
	}
	return id, nil
}

// PrimaryStatus is the reply to PrimaryStatusRequest, ESC \ and status
// bytes 0 to 6 (figure 7-1). Each byte carries four bits in its low
// nibble, 0011xxxx.
type PrimaryStatus struct {
	MemoryKB int // display memory, 1, 2, 4 or 8 K bytes (byte 0)

	// Configuration straps (bytes 1 and 2).
	TransmitFunctions bool // A: keys send their escape codes
	SpaceOverwrite    bool // B
	InhibitEOLWrap    bool // C
	PageMode          bool // D: block page (Enter sends the page), else line
	InhibitHandshake  bool // G
	InhibitDC2        bool // H

	// Latching keys (byte 3).
	CapsLock       bool
	BlockMode      bool
	AutoLineFeed   bool
	SendsSecondary bool // the terminal sends secondary status

	// Transfer pending flags (byte 4).
	CursorSensePending bool
	FunctionKeyPending bool
	EnterPending       bool
	SecondaryPending   bool

	// Errors (byte 5).
	DatacommError bool
	SelfTestOK    bool

	// Device pending flags (byte 6).
	DeviceStatusPending    bool
	DeviceOperationPending bool
}

// ParsePrimaryStatus reads ESC \ and seven status bytes.
func ParsePrimaryStatus(reply string) (PrimaryStatus, error) {
	b, err := statusBytes(reply, "\x1b\\")
	if err != nil {
		return PrimaryStatus{}, err
	}
	bit := func(i int, n uint) bool { return b[i]&(1<<n) != 0 }
	s := PrimaryStatus{
		TransmitFunctions: bit(1, 0), SpaceOverwrite: bit(1, 1), InhibitEOLWrap: bit(1, 2), PageMode: bit(1, 3),
		InhibitHandshake: bit(2, 2), InhibitDC2: bit(2, 3),
		CapsLock: bit(3, 0), BlockMode: bit(3, 1), AutoLineFeed: bit(3, 2), SendsSecondary: bit(3, 3),
		CursorSensePending: bit(4, 0), FunctionKeyPending: bit(4, 1), EnterPending: bit(4, 2), SecondaryPending: bit(4, 3),
		DatacommError: bit(5, 0), SelfTestOK: bit(5, 1),
		DeviceStatusPending: bit(6, 0), DeviceOperationPending: bit(6, 1),
	}
	for i, kb := range []int{1, 2, 4, 8} {
		if bit(0, uint(i)) {
			s.MemoryKB = kb
		}
	}
	return s, nil
}

// SecondaryStatus is the reply to SecondaryStatusRequest, ESC | and
// status bytes 7 to 13 (figure 7-2).
type SecondaryStatus struct {
	BufferKB         int  // memory beyond display memory (byte 7; 0 on the 2392A)
	PrinterInstalled bool // byte 8
	Identifies       bool // byte 8: the terminal answers the terminal ID request
	EscToPrinter     bool // strap N (byte 10)
	DataSpeedHigh    bool // strap X (byte 12)
	CheckParity      bool // strap Z (byte 12)
	MemoryLocked     bool // byte 13
	MemoryFull       bool // byte 13
}

// ParseSecondaryStatus reads ESC | and seven status bytes.
func ParseSecondaryStatus(reply string) (SecondaryStatus, error) {
	b, err := statusBytes(reply, "\x1b|")
	if err != nil {
		return SecondaryStatus{}, err
	}
	bit := func(i int, n uint) bool { return b[i]&(1<<n) != 0 }
	s := SecondaryStatus{
		PrinterInstalled: bit(1, 0), Identifies: bit(1, 2),
		EscToPrinter:  bit(3, 0),
		DataSpeedHigh: bit(5, 1), CheckParity: bit(5, 3),
		MemoryLocked: bit(6, 1), MemoryFull: bit(6, 2),
	}
	for i, kb := range []int{1, 2, 4, 8} {
		if bit(0, uint(i)) {
			s.BufferKB = kb
		}
	}
	return s, nil
}

func statusBytes(reply, prefix string) ([7]byte, error) {
	var b [7]byte
	r := trimReply(reply)
	if !strings.HasPrefix(r, prefix) || len(r) != len(prefix)+7 {
		return b, fmt.Errorf("hp: status reply %q", reply)
	}
	for i := range b {
		c := r[len(prefix)+i]
		if c&0xF0 != 0x30 {
			return b, fmt.Errorf("hp: status byte %d is %q", i, c)
		}
		b[i] = c & 0x0F
	}
	return b, nil
}
