package shell

import (
	"strings"

	"github.com/nebuloss/pipelette/internal/charset"
	"github.com/nebuloss/pipelette/internal/screens"
	"github.com/nebuloss/pipelette/internal/session"
)

// charsetCmd shows the session's character set as the test menu's
// screens do, as lines: the code chart and a sample (no argument), every
// character with its name (list), the four kinds of frames (lines),
// East Asian ambiguous width (width).
func charsetCmd(c *Context) int {
	what := "table"
	if len(c.Args) > 1 {
		what = c.Args[1]
	}
	cs := c.S.Charset()
	var lines []string
	switch what {
	case "table":
		lines = append(screens.CharsetTable(cs), "")
		lines = append(lines, screens.CharsetSample(cs)...)
	case "list":
		lines = append([]string{screens.CharsetTable(cs)[0]}, screens.CharsetList(cs)...)
	case "lines":
		legend, err := screens.ReadText("line-drawing-modes.txt")
		if err != nil {
			return c.Errorf("%v", err)
		}
		lines = append(screens.LineModes(), "")
		lines = append(lines, strings.Split(strings.TrimRight(legend, "\n"), "\n")...)
	case "width":
		text, err := screens.ReadText("ambiguous-width.txt")
		if err != nil {
			return c.Errorf("%v", err)
		}
		lines = strings.Split(strings.TrimRight(text, "\n"), "\n")
	default:
		return c.Errorf("usage: charset [table|list|lines|width]")
	}
	for _, l := range lines {
		c.Printf("%s\n", l)
	}
	return 0
}

// charsetRow is the session's character set for info.
func charsetRow(s *session.Session) string {
	missing, undefined := s.CharsetCounts()
	return charset.Summary(s.Charset(), missing, undefined)
}
