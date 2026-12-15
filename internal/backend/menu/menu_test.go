package menu

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/session"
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
}

func start(t *testing.T, termName string) *harness {
	out := &screenBuf{}
	s := session.New(session.Params{Protocol: "test", Output: out, Term: termName})
	h := &harness{t: t, s: s, out: out, done: make(chan error, 1)}
	b := &Backend{o: Options{FallbackTerm: "vt100", IdentifyTimeoutMs: 300, EscTimeoutMs: 20}}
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

func (h *harness) key(s string) { h.s.Input([]byte(s)) }

func TestMenuOnVT100(t *testing.T) {
	h := start(t, "vt100")
	got := h.expect(txt.Help)
	for _, want := range []string{txt.Title, "Terminal vt100 (profile vt100, exact match)", "16 colours (needs colors-8)", "Double width"} {
		if !strings.Contains(got, want) {
			t.Errorf("menu lacks %q", want)
		}
	}
	// Open the line-size screen by its letter, come back with any key.
	h.key(letterOf(t, "line-size"))
	h.expect("\x1b#6")
	h.expect(txt.Footer)
	h.key("x")
	h.expect(txt.Help)
	// Arrow down moves the selection, Enter opens it.
	h.key("\x1bOB")
	h.expect("> " + letterOf(t, "scroll-region"))
	h.key("\r")
	h.expect("\x1b[6;12r")
	h.key(" ")
	h.expect(txt.Help)
	// A screen the profile cannot show is drawn anyway, with a note.
	h.key(letterOf(t, "colors-16"))
	h.expect("does not declare colors-8")
	h.key(" ")
	h.expect(txt.Help)
	h.key("q")
	select {
	case err := <-h.done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("q did not quit")
	}
}

func TestUnknownTermFallsBack(t *testing.T) {
	h := start(t, "nosuchterm-9000")
	h.expect("profile vt100, " + txt.Unknown)
}

func TestKeyInspector(t *testing.T) {
	h := start(t, "xterm")
	h.expect(txt.Help)
	h.key("2")
	h.expect(txt.KeysHelp)
	h.key("\x1b[A")
	h.expect(`Up                     \E[A`)
	h.key("\x1b")
	h.expect("Escape")
	h.key("qq")
	h.expect(txt.Help)
}

func TestIdentify(t *testing.T) {
	h := start(t, "vt220")
	h.expect(txt.Help)
	h.key("3")
	h.expect("\x1b[c")
	h.key("\x1b[?62;1;6c")
	h.expect("\x1b[>c")
	h.key("\x1b[>1;10;0c")
	got := h.expect(txt.Footer)
	for _, want := range []string{`Reply: \E[?62;1;6c`, "VT200 family", "132 columns", "Profiles answering this way: vt220", `\E[>1;10;0c`} {
		if !strings.Contains(got, want) {
			t.Errorf("identify lacks %q in %q", want, got)
		}
	}
}

func TestResizeRedraws(t *testing.T) {
	h := start(t, "vt100")
	h.expect(txt.Help)
	h.s.SetSize(session.Size{Cols: 132, Rows: 30})
	h.expect("132x30")
}

func letterOf(t *testing.T, id string) string {
	t.Helper()
	m := &menu{}
	m.buildItems()
	for _, it := range m.items {
		if it.screen != nil && it.screen.ID == id {
			return it.key
		}
	}
	t.Fatalf("no item for %s", id)
	return ""
}

// The arrows move the selection in either cursor key mode, and whatever
// the TERM says: vt52 and ansi too.
func TestMenuArrows(t *testing.T) {
	for _, c := range []struct{ term, down string }{
		{"xterm-256color", "\x1b[B"}, {"xterm-256color", "\x1bOB"},
		{"vt52", "\x1b[B"}, {"ansi", "\x1bOB"}, {"linux", "\x1bOB"}, {"vt100", "\x1bB"},
	} {
		h, down := start(t, c.term), c.down
		h.expect(txt.Help)
		h.key(down)
		h.expect("> " + m0(t, 1))
		h.key("\x1b[A")
		h.expect("> " + m0(t, 0))
	}
}

func m0(t *testing.T, i int) string {
	m := &menu{}
	m.buildItems()
	return m.items[i].key
}
