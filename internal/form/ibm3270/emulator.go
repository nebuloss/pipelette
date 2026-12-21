package ibm3270

import "time"

// What a test emulator needs of the host side (the server's CUT tests
// drive a scripted terminal through telnet).

// SetCutTimeout shortens the CUT wait for the terminal; the returned
// function puts it back. Call it before the server starts, and the
// returned function after it stopped.
func SetCutTimeout(d time.Duration) func() {
	old := cutTimeout
	cutTimeout = d
	return func() { cutTimeout = old }
}

// CutTables are the CUT translation's alphabet and, per quadrant, the
// selector and the bytes the alphabet stands for: for an emulator.
func CutTables() (alphabet string, sel [4]byte, val [4][77]byte) {
	for q, t := range cutQuadrants {
		sel[q], val[q] = t.sel, t.val
	}
	return cutAlphabet, sel, val
}
