package hp

import "fmt"

// Mode is a terminal mode set with ESC & k <0|1> <letter> (A-4, A-5).
type Mode byte

const (
	ModeAutoLineFeed     Mode = 'A'
	ModeBlock            Mode = 'B'
	ModeCapsLock         Mode = 'C'
	ModeBell             Mode = 'D'
	ModeEightBit         Mode = 'I' // none/8 bits instead of 7 bits + parity
	ModeAutoKeyboardLock Mode = 'K' // transmit keys and Enter lock the keyboard (3-10)
	ModeLocalEcho        Mode = 'L'
	ModeModifyAll        Mode = 'M'
	ModeSpaceOverwrite   Mode = 'N' // SPOW latch
	ModeCaps             Mode = 'P'
	ModeRemote           Mode = 'R'
	ModeSmoothScroll     Mode = '['
)

// SetMode turns a mode on or off.
func SetMode(m Mode, on bool) string { return fmt.Sprintf("\x1b&k%d%c", b2i(on), m) }

// Strap is a terminal configuration strap set with ESC & s <0|1>
// <letter> (A-5; table 2-1).
type Strap byte

const (
	// StrapTransmitFunctions (A, XmitFnctn): editing and cursor keys
	// send their escape codes to the host (2-6). terminfo's smkx.
	StrapTransmitFunctions Strap = 'A'
	StrapSpaceOverwrite    Strap = 'B'
	StrapInhibitEOLWrap    Strap = 'C'
	// StrapPage (D, Line/Page): in block mode, Enter sends the whole
	// page (1) or the cursor line (0).
	StrapPage Strap = 'D'
	// StrapInhibitHandshake (G, InhHndShk) and StrapInhibitDC2 (H)
	// choose the handshake of block transfers: see HandshakeFor.
	StrapInhibitHandshake Strap = 'G'
	StrapInhibitDC2       Strap = 'H'
	StrapEscToPrinter     Strap = 'N'
	StrapDataSpeed        Strap = 'X'
	StrapCheckParity      Strap = 'Z'
)

// SetStrap sets a strap.
func SetStrap(s Strap, on bool) string { return fmt.Sprintf("\x1b&s%d%c", b2i(on), s) }

// BlockLine and BlockPage put the terminal in block mode, sending a line
// or a page at each Enter; Character leaves block mode.
var (
	BlockLine = SetStrap(StrapPage, false) + SetMode(ModeBlock, true)
	BlockPage = SetStrap(StrapPage, true) + SetMode(ModeBlock, true)
	Character = SetMode(ModeBlock, false)
)

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Transfer is a kind of data transfer from the terminal (6-15).
type Transfer int

const (
	// ShortBlock: status and cursor-sense replies, the terminal ID,
	// transmit keys and [Select] in character or block line mode, ESC d.
	ShortBlock Transfer = iota
	// LongBlock: [Enter] in block mode, transmit keys in block page
	// mode.
	LongBlock
	// LongCharacter: [Enter] in character mode, [Return] or [Enter] in
	// modify mode.
	LongCharacter
)

// Handshake is how a transfer from the terminal starts (6-15).
type Handshake int

const (
	// NoHandshake: the terminal sends at once.
	NoHandshake Handshake = iota
	// DC1Trigger: the terminal waits for DC1 from the host, then sends.
	DC1Trigger
	// DC1DC2DC1: the host sends DC1, the terminal answers DC2 when
	// ready, the host sends DC1 again, the terminal sends.
	DC1DC2DC1
)

// HandshakeFor is table 6-3 (6-16): the handshake a transfer uses under
// the InhHndShk (G) and InhDC2 (H) straps.
func HandshakeFor(t Transfer, inhibitHandshake, inhibitDC2 bool) Handshake {
	switch {
	case !inhibitHandshake && !inhibitDC2:
		return [...]Handshake{DC1Trigger, DC1DC2DC1, NoHandshake}[t]
	case !inhibitHandshake && inhibitDC2:
		return [...]Handshake{DC1Trigger, NoHandshake, NoHandshake}[t]
	case inhibitHandshake && !inhibitDC2:
		return DC1DC2DC1
	}
	return NoHandshake
}
