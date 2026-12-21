package plugin

import (
	"encoding/json"
	"fmt"
)

// Display is a block-mode display terminal type: the TERM a client
// announces, and the screen it has.
type Display struct {
	Term  string `json:"term"`
	Title string `json:"title"`
	Rows  int    `json:"rows"`
	Cols  int    `json:"cols"`
}

// MustDisplays reads a block mode's res/displays.json; it panics on a
// malformed file.
func MustDisplays(src []byte) []Display {
	var ds []Display
	if err := json.Unmarshal(src, &ds); err != nil {
		panic(fmt.Sprintf("displays.json: %v", err))
	}
	seen := map[string]bool{}
	for _, d := range ds {
		if d.Term == "" || d.Title == "" || d.Rows < 1 || d.Cols < 1 || seen[d.Term] {
			panic(fmt.Sprintf("displays.json: bad or repeated entry %+v", d))
		}
		seen[d.Term] = true
	}
	return ds
}
