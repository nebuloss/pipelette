// Package hp builds the escape sequences of HP's character-mode and
// block-mode terminals (HP mode of the 2392A, 2394A and 700/9x) and
// parses what they send back: display enhancements, cursor addressing
// and sensing, soft keys and their labels, terminal ID and status,
// format mode and its fields, block mode and the configuration straps,
// the block-transfer handshake.
//
// The reference is the HP 2392A Display Terminal Reference Manual (HP
// 02390-90001, 1984); fields with edit checks and transmit-only fields
// come from the HP 2392A/2394A Reference Manual (HP 02394-90001, 1985),
// as only the 2394A has them. Page numbers in comments are the manuals'.
//
// The package knows nothing about who uses it: strings in, strings out.
// Texts given to it (labels, key strings, field contents) are bytes as
// the terminal takes them, ASCII or ROMAN 8, and lengths count bytes.
package hp

// Control characters with a role in HP terminal dialogues.
const (
	ENQ = 0x05 // the host asks for an ACK (ENQ/ACK pacing, 6-14)
	ACK = 0x06
	SO  = 0x0E // shift out: line-drawing set until SI or the end of the line (B-1)
	SI  = 0x0F // shift in: ROMAN 8
	DC1 = 0x11 // the host lets the terminal send a block (6-15)
	DC2 = 0x12 // the terminal is ready to send a block (6-15)
	ESC = 0x1B
	GS  = 0x1D // the field separator the HP 700/92 and VPLUS use (xhpterm; VPLUS error 152)
	RS  = 0x1E // default block terminator (2-9)
	US  = 0x1F // default field separator (2-9)
)

// Terminal control sequences of appendix A (A-1 to A-3).
const (
	HomeUp           = "\x1bH" // cursor to the first line of memory, text rolled down
	CursorHomeUp     = "\x1bh" // cursor home up, the code of the home key (A-3)
	HomeDown         = "\x1bF"
	ClearDisplay     = "\x1bJ" // from the cursor to the end of memory
	ClearLine        = "\x1bK" // from the cursor to the end of the line
	InsertLine       = "\x1bL"
	DeleteLine       = "\x1bM"
	DeleteChar       = "\x1bP"
	InsertCharOn     = "\x1bQ"
	InsertCharOff    = "\x1bR"
	RollUp           = "\x1bS"
	RollDown         = "\x1bT"
	NextPage         = "\x1bU"
	PreviousPage     = "\x1bV"
	BackTab          = "\x1bi"
	SetTab           = "\x1b1"
	ClearTab         = "\x1b2"
	ClearAllTabs     = "\x1b3"
	SetLeftMargin    = "\x1b4"
	SetRightMargin   = "\x1b5"
	ClearMargins     = "\x1b9"
	KeyboardUnlock   = "\x1bb"
	KeyboardLock     = "\x1bc"
	SendDisplay      = "\x1bd" // block transfer of display memory, as Enter (3-16)
	SoftReset        = "\x1bg"
	HardReset        = "\x1bE"
	MemoryLockOn     = "\x1bl"
	MemoryLockOff    = "\x1bm"
	DisplayFuncOn    = "\x1bY"
	DisplayFuncOff   = "\x1bZ"
	DisplayOff       = "\x1b&w13F" // screen blanking, labels stay (4-20)
	DisplayOn        = "\x1b&w12F"
	UserKeysMenu     = "\x1bj"
	UserKeysMenuOff  = "\x1bk"
	LineDrawing      = "\x0e"
	BaseSet          = "\x0f"
	TerminalSelfTest = "\x1bz"
)
