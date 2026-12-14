package admin

import "strconv"

// termMsg is what the browser sends on a terminal session's WebSocket
// (terminals.go), as text
// frames: typed data ("d") or a new size ("r"). The server sends the
// terminal's output as binary frames, and one text frame {"t":"x",
// "reason":...} when the session ends.
type termMsg struct {
	T    string `json:"t"`
	D    string `json:"d,omitempty"`
	Cols int    `json:"cols,omitempty"`
	Rows int    `json:"rows,omitempty"`
}

func clamp(s string, def int) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return clampInt(n, def)
}

// clampInt keeps a terminal dimension sane.
func clampInt(n, def int) int {
	switch {
	case n <= 0:
		return def
	case n > 1000:
		return 1000
	}
	return n
}
