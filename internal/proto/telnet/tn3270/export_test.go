package tn3270

import (
	"sort"
	"time"
)

// PanelNames lists the panels, for tests.
func PanelNames() []string {
	var n []string
	for k := range set.Panels {
		n = append(n, k)
	}
	sort.Strings(n)
	return n
}

// RenderPanel renders a panel by name, for tests.
func RenderPanel(name string, sc Screen, vars map[string]string) ([]byte, error) {
	b, _, err := render(set.Panels[name], sc, vars)
	return b, err
}

// Transfer is an IND$FILE command, for tests.
type Transfer struct {
	Get, ASCII, CRLF bool
	Name             string
}

// ParseIndFile parses an IND$FILE command, for tests.
func ParseIndFile(cmd string) (Transfer, bool, error) {
	t, ok, err := parseIndFile(cmd)
	return Transfer{Get: t.get, ASCII: t.ascii, CRLF: t.crlf, Name: t.name}, ok, err
}

// SetCutTimeout shortens the CUT wait for the terminal; the returned
// function puts it back.
func SetCutTimeout(d time.Duration) func() {
	old := cutTimeout
	cutTimeout = d
	return func() { cutTimeout = old }
}

// CutTables are the CUT translation's alphabet and, per quadrant, the
// selector and the bytes the alphabet stands for: for a test emulator.
func CutTables() (alphabet string, sel [4]byte, val [4][77]byte) {
	for q, t := range cutQuadrants {
		sel[q], val[q] = t.sel, t.val
	}
	return cutAlphabet, sel, val
}
