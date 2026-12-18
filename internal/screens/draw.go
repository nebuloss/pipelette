package screens

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"

	cset "github.com/nebuloss/pipelette/internal/charset"
	"github.com/nebuloss/pipelette/internal/term/screen"
)

// Result tells what did not render.
type Result struct {
	// Unsupported lists the operations the terminal could not do.
	Unsupported []string
}

// Draw renders s on w for a UTF-8 host. Unsupported operations are
// skipped and reported; any other error (the session went away) stops
// drawing.
func Draw(w screen.Writer, s *Screen) (Result, error) { return DrawIn(w, s, nil) }

// DrawIn renders s on w for a host whose character set is cs (nil:
// UTF-8): the screens about character sets show that set.
func DrawIn(w screen.Writer, s *Screen, cs *cset.Set) (Result, error) {
	if cs == nil {
		cs = cset.UTF8Set()
	}
	var res Result
	cols, rows := w.Size()
	row, col := 0, 0
	note := func(what string, err error) error {
		if errors.Is(err, screen.ErrUnsupported) {
			for _, u := range res.Unsupported {
				if u == what {
					return nil
				}
			}
			res.Unsupported = append(res.Unsupported, what)
			return nil
		}
		return err
	}
	for _, op := range s.Ops {
		if op.Row != nil || op.Col != nil {
			if op.Row != nil {
				row = resolve(*op.Row, rows)
			}
			if op.Col != nil {
				col = resolve(*op.Col, cols)
			}
			if op.Op != "generate" {
				if err := note("cursor movement", w.Move(row, col)); err != nil {
					return res, err
				}
			}
		}
		var err error
		switch op.Op {
		case "move":
		case "clear":
			err = note("clear", w.Clear())
			row, col = 0, 0
		case "clear_eol":
			err = note("clear to end of line", w.ClearToEOL())
		case "clear_eos":
			err = note("clear to end of screen", w.ClearToEOS())
		case "header":
			err = drawHeader(w, s, note)
			row = len(s.Description) + 2
		case "text":
			err = w.Text(op.Text)
		case "text_file":
			err = drawFile(w, s, op.Src, row, col, rows, note)
		case "attr":
			a, _ := op.Attr.toAttr()
			err = note("attributes", w.SetAttr(a))
		case "reset":
			err = note("attribute reset", w.ResetAttr())
		case "charset":
			cs, _ := charset(op.Set)
			err = note(op.Set+" character set", w.SetCharset(cs))
		case "line_size":
			ls, _ := lineSize(op.Size)
			err = note("DEC line size", w.SetLineSize(ls))
		case "scroll_region":
			err = note("scrolling region", w.ScrollRegion(op.Top, op.Bot))
		case "reset_scroll_region":
			err = note("scrolling region", w.ResetScrollRegion())
		case "scroll_up":
			err = note("index (scroll up)", w.ScrollUp())
		case "scroll_down":
			err = note("reverse index (scroll down)", w.ScrollDown())
		case "insert_line":
			err = note("insert line", w.InsertLine())
		case "delete_line":
			err = note("delete line", w.DeleteLine())
		case "insert_char":
			err = note("insert character", w.InsertChar())
		case "delete_char":
			err = note("delete character", w.DeleteChar())
		case "save_cursor":
			err = note("save cursor", w.SaveCursor())
		case "restore_cursor":
			err = note("restore cursor", w.RestoreCursor())
		case "show_cursor":
			err = note("cursor visibility", w.ShowCursor(true))
		case "hide_cursor":
			err = note("cursor visibility", w.ShowCursor(false))
		case "fill":
			err = note("screen alignment (DECALN)", w.Fill())
		case "bell":
			err = note("bell", w.Bell())
		case "generate":
			err = generators[op.Name].run(&genCtx{w: w, row: row, col: col, args: op.Args, s: s, note: note, cs: cs})
		}
		if err != nil {
			return res, err
		}
	}
	return res, w.Flush()
}

func resolve(v, n int) int {
	if v < 0 {
		v += n
	}
	return max(0, min(v, n-1))
}

func drawHeader(w screen.Writer, s *Screen, note func(string, error) error) error {
	if err := note("clear", w.Clear()); err != nil {
		return err
	}
	if err := note("bold", w.SetAttr(screen.Attr{Bold: true})); err != nil {
		return err
	}
	if err := w.Text(s.Title); err != nil {
		return err
	}
	if err := note("attribute reset", w.ResetAttr()); err != nil {
		return err
	}
	for i, line := range s.Description {
		if err := note("cursor movement", w.Move(i+1, 0)); err != nil {
			return err
		}
		if err := w.Text(line); err != nil {
			return err
		}
	}
	return nil
}

func drawFile(w screen.Writer, s *Screen, src string, row, col, rows int, note func(string, error) error) error {
	f, err := s.texts.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for r := row; sc.Scan() && r < rows; r++ {
		if err := note("cursor movement", w.Move(r, col)); err != nil {
			return err
		}
		if err := w.Text(sc.Text()); err != nil {
			return err
		}
	}
	return sc.Err()
}

// ReadText returns one of the screens' text resources.
func ReadText(name string) (string, error) {
	b, err := fs.ReadFile(resources, "res/text/"+name)
	if err != nil {
		return "", fmt.Errorf("screens: %w", err)
	}
	return string(b), nil
}
