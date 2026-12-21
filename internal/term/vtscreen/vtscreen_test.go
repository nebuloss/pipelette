package vtscreen

import (
	"strings"
	"testing"
)

func TestDraw(t *testing.T) {
	s := New(Options{Cols: 20, Rows: 4})
	s.Write([]byte("\x1b[H\x1b[2Jhello\x1b[2;3H\x1b[7mworld\x1b[m!\x1b[4;1Hlast"))
	if got := s.Row(0); got != "hello"+strings.Repeat(" ", 15) {
		t.Errorf("row 0 %q", got)
	}
	if got := strings.TrimRight(s.Row(1), " "); got != "  world!" {
		t.Errorf("row 1 %q", got)
	}
	if !s.At(1, 2).Reverse || s.At(1, 7).Reverse {
		t.Error("reverse not where it was set")
	}
	s.Write([]byte("\x1b[2;5H\x1b[K"))
	if got := strings.TrimRight(s.Row(1), " "); got != "  wo" {
		t.Errorf("erase to end of line: %q", got)
	}
	if r, c := s.Cursor(); r != 1 || c != 4 {
		t.Errorf("cursor %d,%d", r, c)
	}
}

// Faint (SGR 2) is kept per cell until SGR 22 or 0.
func TestFaint(t *testing.T) {
	s := New(Options{Cols: 20, Rows: 2})
	s.Write([]byte("\x1b[2mnote\x1b[22mhost\x1b[2mx\x1b[0my"))
	for col, want := range []bool{true, true, true, true, false, false, false, false, true, false} {
		if got := s.At(0, col).Faint; got != want {
			t.Errorf("column %d faint %v, want %v", col, got, want)
		}
	}
}

// Line drawing comes out as box characters, in either designation.
func TestLineDrawing(t *testing.T) {
	s := New(Options{Cols: 10, Rows: 2})
	s.Write([]byte("\x1b(0lqk\x1b(B q\x1b[2;1H\x0ex\x0fx"))
	if got := strings.TrimRight(s.Row(0), " "); got != "┌─┐ q" {
		t.Errorf("row 0 %q", got)
	}
	if got := strings.TrimRight(s.Row(1), " "); got != "│x" {
		t.Errorf("row 1 %q", got)
	}
}

// Telnet commands are stripped; a single-byte set is decoded; a UTF-8
// character split across writes waits for its end.
func TestTelnetAndCharsets(t *testing.T) {
	s := New(Options{Cols: 10, Rows: 1, Telnet: true, Charset: "iso-8859-15"})
	s.Write([]byte("\xff\xfb\x01a\xff\xf9\xa4\xff\xfa\x18\x00x\xff\xf0b"))
	if got := strings.TrimRight(s.Row(0), " "); got != "a€b" {
		t.Errorf("telnet, 8859-15: %q", got)
	}
	u := New(Options{Cols: 10, Rows: 1})
	u.Write([]byte("é\xe2\x82"))
	u.Write([]byte("\xac"))
	if got := strings.TrimRight(u.Row(0), " "); got != "é€" {
		t.Errorf("split UTF-8: %q", got)
	}
}

// Find takes texts in the order they were written.
func TestFindOrder(t *testing.T) {
	s := New(Options{Cols: 20, Rows: 3})
	s.Write([]byte("\x1b[1;1Hfirst\x1b[3;1Hsecond"))
	start := s.Gen()
	s.Write([]byte("\x1b[2;1Hthird"))
	if _, _, _, ok := s.Find("second", start); ok {
		t.Error("an older text found as new")
	}
	r, _, last, ok := s.Find("third", start)
	if !ok || r != 1 {
		t.Fatalf("third: row %d ok %v", r, ok)
	}
	if _, _, _, ok := s.Find("third", last); ok {
		t.Error("the same text found twice")
	}
}
