package canvas

import (
	"bytes"
	"strings"
	"testing"

	"github.com/nebuloss/pipelette/internal/term"
	"github.com/nebuloss/pipelette/internal/term/screen"
)

var rev = screen.Attr{Reverse: true}

func xterm(t *testing.T, b *bytes.Buffer) screen.Writer {
	t.Helper()
	p, _ := term.Lookup("xterm")
	if p == nil {
		t.Fatal("no xterm profile")
	}
	return p.NewWriter(b, 20, 5)
}

// flush returns what one Flush sent.
func flush(t *testing.T, c *Canvas, w screen.Writer, b *bytes.Buffer) string {
	t.Helper()
	b.Reset()
	if err := c.Flush(w, nil, 4, 0); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// menu draws a three-item menu with one item selected, the whole screen
// each time, as an application does.
func menu(c *Canvas, sel int) {
	c.Clear()
	c.Put(0, 0, " Header", rev)
	for i, it := range []string{"one", "two", "three"} {
		a := screen.Attr{}
		if i == sel {
			a = rev
		}
		c.Put(1+i, 2, it+"     ", a)
	}
}

func TestFirstFlushClears(t *testing.T) {
	var b bytes.Buffer
	w := xterm(t, &b)
	c := New(20, 5)
	menu(c, 0)
	out := flush(t, c, w, &b)
	if !strings.Contains(out, "\x1b[H\x1b[2J") || !strings.Contains(out, "three") {
		t.Errorf("first flush: %q", out)
	}
}

// Moving the selection sends the two items that changed, not the screen.
func TestOnlyChangesAreSent(t *testing.T) {
	var b bytes.Buffer
	w := xterm(t, &b)
	c := New(20, 5)
	menu(c, 0)
	flush(t, c, w, &b)
	menu(c, 1)
	out := flush(t, c, w, &b)
	if strings.Contains(out, "\x1b[2J") || strings.Contains(out, "Header") || strings.Contains(out, "three") {
		t.Errorf("unchanged cells sent: %q", out)
	}
	if !strings.Contains(out, "one") || !strings.Contains(out, "two") {
		t.Errorf("changed items not sent: %q", out)
	}
	// Nothing changed: only the cursor goes.
	menu(c, 1)
	if out := flush(t, c, w, &b); out != "\x1b[5;1H" {
		t.Errorf("no change sent %q", out)
	}
}

func TestNewScreenClears(t *testing.T) {
	var b bytes.Buffer
	w := xterm(t, &b)
	c := New(20, 5)
	menu(c, 0)
	flush(t, c, w, &b)
	c.Clear()
	for r := 0; r < 4; r++ {
		c.Put(r, 0, strings.Repeat("#", 20), screen.Attr{})
	}
	if out := flush(t, c, w, &b); !strings.Contains(out, "\x1b[2J") {
		t.Errorf("a new screen does not clear: %q", out)
	}
	c.Invalidate()
	if out := flush(t, c, w, &b); !strings.Contains(out, "\x1b[2J") || !strings.Contains(out, "####") {
		t.Errorf("invalidated: %q", out)
	}
}

func TestLineDrawing(t *testing.T) {
	var b bytes.Buffer
	w := xterm(t, &b)
	c := New(20, 5)
	c.PutLine(1, 0, "lqqk", screen.Attr{})
	c.PutLine(2, 0, "x  x", screen.Attr{})
	out := flush(t, c, w, &b)
	if !strings.Contains(out, "\x1b(0lqqk\x1b(B") || !strings.Contains(out, "\x1b(0x  x\x1b(B") {
		t.Errorf("line drawing: %q", out)
	}
	if c.At(2, 1).Line {
		t.Error("a space is marked line drawing")
	}
}

// The last cell of the screen is never written.
func TestLastCell(t *testing.T) {
	c := New(20, 5)
	c.Put(4, 15, "abcdefgh", screen.Attr{})
	if got := c.Row(4); got != strings.Repeat(" ", 15)+"abcd " {
		t.Errorf("last row %q", got)
	}
}

func TestClipAndClearRow(t *testing.T) {
	c := New(10, 3)
	c.Put(0, -2, "xyhello", screen.Attr{})
	c.Put(5, 0, "out", screen.Attr{})
	if got := c.Row(0); got != "hello     " {
		t.Errorf("row 0 %q", got)
	}
	c.ClearRow(0, 2)
	if got := c.Row(0); got != "he        " {
		t.Errorf("cleared %q", got)
	}
}
