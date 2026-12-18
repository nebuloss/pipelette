package progress

import (
	"strings"
	"unicode"
)

// alert shows a character-mode alert box (MESSAGE ... VIEW-AS ALERT-BOX
// alert-type BUTTONS button-set): a framed message, its title in the
// top border, its buttons in a row; it returns the button chosen.
// behind redraws the screen under it (after a resize, and when it
// closes). END-ERROR chooses the last button (No, Cancel, OK).
func (u *ui) alert(kind, title, text string, buttons []string, def int, behind func() error) (int, error) {
	if title == "" {
		title = msgKey("alert.title." + kind)
	}
	labels := make([]string, len(buttons))
	for i, b := range buttons {
		labels[i] = msg(b)
	}
	sel := def
	savedStatus := u.status
	savedInsert := u.showInsert
	u.showInsert = false
	defer func() {
		u.status = savedStatus
		u.showInsert = savedInsert
	}()
	var top, left, wid int
	draw := func() error {
		lines := strings.Split(text, "\n")
		bw := 0
		for _, l := range labels {
			bw += width(l) + 4 + 2
		}
		wid = max(bw+2, width(title)+6)
		for _, l := range lines {
			wid = max(wid, width(l)+4)
		}
		wid = min(wid, u.cols)
		height := len(lines) + 5
		top = max(1, (u.frameBottom()+1-height)/2)
		left = max(0, (u.cols-wid)/2)
		if err := u.fill(top, left, height, wid); err != nil {
			return err
		}
		if err := u.box(top, left, height, wid, title); err != nil {
			return err
		}
		for i, l := range lines {
			if err := u.put(top+2+i, left+2, center(l, wid-4), colorNormal); err != nil {
				return err
			}
		}
		row := top + height - 2
		col := left + (wid-bw+2)/2
		for i, l := range labels {
			a := colorNormal
			if i == sel {
				a = colorMessages
			}
			b := "< " + l + " >"
			if err := u.put(row, col, b, a); err != nil {
				return err
			}
			col += width(b) + 2
		}
		if err := u.setStatus(msg("status.alert", "go", u.keys.Label("GO"))); err != nil {
			return err
		}
		return u.park()
	}
	if err := draw(); err != nil {
		return 0, err
	}
	for {
		ev, err := u.next()
		if err != nil {
			return 0, err
		}
		if ev.resize {
			if err := behind(); err != nil {
				return 0, err
			}
			if err := draw(); err != nil {
				return 0, err
			}
			continue
		}
		k := ev.key
		if k == nil {
			continue
		}
		chosen := -1
		switch k.Fn {
		case "CURSOR-LEFT", "BACK-TAB", "CURSOR-UP":
			sel = (sel + len(labels) - 1) % len(labels)
		case "CURSOR-RIGHT", "TAB", "CURSOR-DOWN":
			sel = (sel + 1) % len(labels)
		case "RETURN", "GO":
			chosen = sel
		case "END-ERROR", "UNIX-END":
			chosen = len(labels) - 1
		case "":
			if k.Rune == ' ' {
				chosen = sel
			}
			for i, l := range labels {
				if k.Rune != 0 && unicode.ToLower([]rune(l)[0]) == unicode.ToLower(k.Rune) {
					chosen = i
				}
			}
			if chosen < 0 {
				if err := u.bell(); err != nil {
					return 0, err
				}
			}
		default:
			if err := u.bell(); err != nil {
				return 0, err
			}
		}
		if chosen >= 0 {
			u.status = savedStatus
			u.showInsert = savedInsert
			if err := behind(); err != nil {
				return 0, err
			}
			return chosen, nil
		}
		if err := draw(); err != nil {
			return 0, err
		}
	}
}
