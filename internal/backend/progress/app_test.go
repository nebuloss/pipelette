package progress

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/term/vtscreen"
)

type screenBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *screenBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *screenBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

type harness struct {
	t    *testing.T
	s    *session.Session
	out  *screenBuf
	seen int
	done chan error

	scr  *vtscreen.Screen // what the bytes draw, for see
	fed  int
	mark int
}

func start(t *testing.T, termName string, o Options) *harness {
	out := &screenBuf{}
	s := session.New(session.Params{Protocol: "test", Output: out, Term: termName, Size: session.Size{Cols: 80, Rows: 24}})
	h := &harness{t: t, s: s, out: out, done: make(chan error, 1), scr: vtscreen.New(vtscreen.Options{})}
	def := Options{FallbackTerm: "vt220", KeyTable: "auto", LineDrawing: "line-drawing",
		NumericFormat: "european", DateFormat: "dmy", EscTimeoutMs: 20}
	if o.KeyTable != "" {
		def.KeyTable = o.KeyTable
	}
	if o.NumericFormat != "" {
		def.NumericFormat, def.DateFormat = o.NumericFormat, o.DateFormat
	}
	b := &Backend{o: def}
	go func() { h.done <- b.Run(context.Background(), s) }()
	t.Cleanup(func() { s.Close("test end") })
	return h
}

func (h *harness) expect(want string) string {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		all := h.out.String()
		if i := strings.Index(all[h.seen:], want); i >= 0 {
			got := all[h.seen : h.seen+i+len(want)]
			h.seen += i + len(want)
			return got
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("never saw %q; got %q", want, all[h.seen:])
		}
		time.Sleep(time.Millisecond)
	}
}

// see waits until text is on the screen, written since the last key
// (the application sends only the cells that change).
func (h *harness) see(text string) {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		all := h.out.String()
		h.scr.Write([]byte(all[h.fed:]))
		h.fed = len(all)
		if _, _, _, ok := h.scr.Find(text, h.mark); ok {
			return
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("never saw %q on the screen:\n%s", text, h.scr)
		}
		time.Sleep(time.Millisecond)
	}
}

func (h *harness) key(s string) {
	all := h.out.String()
	h.scr.Write([]byte(all[h.fed:]))
	h.fed = len(all)
	h.mark = h.scr.Gen()
	h.s.Input([]byte(s))
}

// A resize redraws at the new size: the status line on the new last
// row, the frame centred again.
func TestResize(t *testing.T) {
	h := start(t, "xterm", Options{})
	h.expect("Menu principal")
	h.expect("\x1b[24;1H")
	h.s.SetSize(session.Size{Cols: 100, Rows: 30})
	h.expect("\x1b[30;1H")
	h.expect("Numéro, ou flèches")
	// The browse shows as many rows as the frame holds.
	h.key("3")
	h.expect("Haricots verts")
	h.s.SetSize(session.Size{Cols: 80, Rows: 12})
	h.expect("\x1b[2J")
	got := h.expect("PAGE-UP/DOWN")
	if strings.Contains(got, "Haricots verts") {
		t.Errorf("a 12-row screen shows the 15th product")
	}
	h.key("\x1b[14~")
	h.expect("Menu principal")
}

// American numbers and month-first dates, the forced vt220 key table
// on an xterm.
func TestConventionsAndForcedTable(t *testing.T) {
	h := start(t, "xterm", Options{KeyTable: "vt220", NumericFormat: "american", DateFormat: "mdy"})
	h.see("RETURN ou PF1 : lancer ; PF4 : quitter.")
	h.key("1")
	h.see("Menu principal > Fiche lot")
	h.key("A\t\t1234\t12.5\t12312026\t")
	h.see("  1,234")
	h.see("12.50")
	h.see("12/31/2026")
	// Insert mode: the indicator, and characters pushed right.
	h.key("\x14")
	h.see("Insert")
}
