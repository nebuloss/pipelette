package hp

import "strings"

// BlockGo is what the host answers to the terminal's DC2 in a block
// read, as MPE's terminal driver does (and an NS/VT terminal monitor in
// block driver mode, freevt3k.c): the cursor home, so that a page with
// InhDC2 off is sent from its start (table 3-1, 3-20: the cursor is not
// repositioned, the transfer starts at it); the keyboard locked until
// the host shows the next screen (VPLUS, VREADFIELDS); the DC1 that
// lets the terminal send (6-15, type 3 handshake).
const BlockGo = CursorHomeUp + KeyboardLock + "\x11"

// BlockSetup readies a terminal for page block reads of a form: page
// strap, the DC1/DC2/DC1 handshake for every long block transfer (straps
// G and H off, table 6-3), block mode.
var BlockSetup = SetStrap(StrapInhibitHandshake, false) + SetStrap(StrapInhibitDC2, false) + BlockPage

// SeparatorOf is the field separator of a block from a format-mode
// page: GS when the block has one (the HP 700/92's, xhpterm's, the one
// VPLUS expects), else US, the 2392A's default (2-9).
func SeparatorOf(data string) byte {
	if strings.IndexByte(data, GS) >= 0 {
		return GS
	}
	return US
}

// KeyOfString is the user key (1 to 8) whose default string is s, ESC p
// to ESC w (3-22, A-3); 0 when s is none of them.
func KeyOfString(s string) int {
	if len(s) == 2 && s[0] == ESC && s[1] >= 'p' && s[1] <= 'w' {
		return int(s[1]-'p') + 1
	}
	return 0
}
