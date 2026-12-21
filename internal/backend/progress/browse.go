package progress

import (
	"strings"
	"unicode"
)

// column is a browse column.
type column struct {
	Label string
	Width int
	Right bool // numbers are right aligned
}

// browse is a read-only browse: a scrollable list of rows in a frame,
// column labels over a line of dashes, the focused row highlighted.
type browse struct {
	u      *ui
	title  string
	cols   []column
	rows   [][]string
	sel    int
	top    int
	status string
	// search is the column a typed letter searches (its first letter).
	search int
	// choose is run on RETURN or GO; nil: none.
	choose func(row int) error
}

// geometry: the frame and the number of data rows it shows.
func (b *browse) geometry() (top, left, height, wid, visible int) {
	wid = 2
	for _, c := range b.cols {
		wid += c.Width + 1
	}
	wid = min(wid+1, b.u.cols)
	top = 2
	height = b.u.frameBottom() - top + 1
	left = max(0, (b.u.cols-wid)/2)
	visible = max(1, height-4)
	return
}

func (b *browse) line(cells []string) string {
	var sb strings.Builder
	for i, c := range b.cols {
		if i > 0 {
			sb.WriteByte(' ')
		}
		v := ""
		if i < len(cells) {
			v = cells[i]
		}
		if c.Right {
			v = clip(v, c.Width)
			v = strings.Repeat(" ", c.Width-width(v)) + v
		} else {
			v = pad(v, c.Width)
		}
		sb.WriteString(v)
	}
	return sb.String()
}

func (b *browse) draw() error {
	u := b.u
	top, left, height, wid, visible := b.geometry()
	if b.sel < b.top {
		b.top = b.sel
	}
	if b.sel >= b.top+visible {
		b.top = b.sel - visible + 1
	}
	if err := u.clear(b.title); err != nil {
		return err
	}
	if err := u.box(top, left, height, wid, b.title); err != nil {
		return err
	}
	labels := make([]string, len(b.cols))
	dashes := make([]string, len(b.cols))
	for i, c := range b.cols {
		labels[i] = c.Label
		dashes[i] = strings.Repeat("-", c.Width)
	}
	inner := wid - 3
	if err := u.put(top+1, left+2, clip(b.line(labels), inner), colorNormal); err != nil {
		return err
	}
	if err := u.put(top+2, left+2, clip(b.line(dashes), inner), colorNormal); err != nil {
		return err
	}
	for i := 0; i < visible; i++ {
		if err := b.drawRow(b.top + i); err != nil {
			return err
		}
	}
	return u.setStatus(b.status)
}

func (b *browse) drawRow(r int) error {
	top, left, _, wid, visible := b.geometry()
	if r < b.top || r >= b.top+visible {
		return nil
	}
	row := top + 3 + r - b.top
	text := strings.Repeat(" ", wid-3)
	if r < len(b.rows) {
		text = pad(b.line(b.rows[r]), wid-3)
	}
	a := colorNormal
	if r == b.sel {
		a = colorMessages
	}
	return b.u.put(row, left+2, text, a)
}

// fold is a letter without its accent, for the search by first letter.
func fold(r rune) rune {
	r = unicode.ToUpper(r)
	if f, ok := folds[r]; ok {
		return f
	}
	return r
}

var folds = map[rune]rune{
	'À': 'A', 'Â': 'A', 'Ä': 'A', 'Ç': 'C', 'É': 'E', 'È': 'E', 'Ê': 'E', 'Ë': 'E',
	'Î': 'I', 'Ï': 'I', 'Ô': 'O', 'Ö': 'O', 'Œ': 'O', 'Ù': 'U', 'Û': 'U', 'Ü': 'U', 'Ÿ': 'Y',
}

// run shows the browse until END-ERROR.
func (b *browse) run() error {
	u := b.u
	if err := b.draw(); err != nil {
		return err
	}
	for {
		if err := u.park(); err != nil {
			return err
		}
		ev, err := u.next()
		if err != nil {
			return err
		}
		if ev.resize {
			if err := b.draw(); err != nil {
				return err
			}
			continue
		}
		k := ev.key
		if k == nil {
			continue
		}
		if err := u.clearMessages(); err != nil {
			return err
		}
		_, _, _, _, visible := b.geometry()
		old, oldTop := b.sel, b.top
		last := len(b.rows) - 1
		switch k.Fn {
		case "CURSOR-UP":
			if b.sel == 0 {
				if err := u.bell(); err != nil {
					return err
				}
			}
			b.sel = max(0, b.sel-1)
		case "CURSOR-DOWN":
			if b.sel == last {
				if err := u.bell(); err != nil {
					return err
				}
			}
			b.sel = min(last, b.sel+1)
		case "PAGE-UP":
			b.sel = max(0, b.sel-visible)
			b.top = max(0, b.top-visible)
		case "PAGE-DOWN":
			b.sel = min(last, b.sel+visible)
			b.top = min(max(0, last-visible+1), b.top+visible)
		case "HOME":
			b.sel = 0
		case "END":
			b.sel = last
		case "END-ERROR", "UNIX-END", "BACKSPACE":
			return nil
		case "RETURN", "GO":
			if b.choose == nil {
				// No detail to show: RETURN goes back.
				return nil
			}
			if err := b.choose(b.sel); err != nil {
				return err
			}
			keep := u.msgs
			if err := b.draw(); err != nil {
				return err
			}
			u.msgs = keep
			if err := u.drawMessages(); err != nil {
				return err
			}
			continue
		case "":
			if k.Rune == 0 || !unicode.IsLetter(k.Rune) && !unicode.IsDigit(k.Rune) {
				if err := u.bell(); err != nil {
					return err
				}
				continue
			}
			found := -1
			for i := 1; i <= len(b.rows); i++ {
				r := (b.sel + i) % len(b.rows)
				cell := []rune(b.rows[r][b.search])
				if len(cell) > 0 && fold(cell[0]) == fold(k.Rune) {
					found = r
					break
				}
			}
			if found < 0 {
				if err := u.bell(); err != nil {
					return err
				}
				if err := u.message(msg("browse.not-found", "char", string(k.Rune))); err != nil {
					return err
				}
				continue
			}
			b.sel = found
		default:
			if err := u.bell(); err != nil {
				return err
			}
			continue
		}
		if b.top != oldTop || b.sel < b.top || b.sel >= b.top+visible {
			if b.sel < b.top {
				b.top = b.sel
			}
			if b.sel >= b.top+visible {
				b.top = b.sel - visible + 1
			}
			for i := 0; i < visible; i++ {
				if err := b.drawRow(b.top + i); err != nil {
					return err
				}
			}
			continue
		}
		if err := b.drawRow(old); err != nil {
			return err
		}
		if err := b.drawRow(b.sel); err != nil {
			return err
		}
	}
}
