package charmode

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/form"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/term"
)

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

const panelText = `attr % text high
attr + text
attr _ input underline
attr $ input numeric underline
attr # input hidden
cursor NAME
---
%  TITLE &PF3
+  Name ===>_NAME    +
+  Num  ===>$NUM +
+  Pass ===>#PW      +
`

// start shows the test panel on a vt100 session.
func start(t *testing.T) (*Terminal, *session.Session, *syncBuf) {
	t.Helper()
	out := &syncBuf{}
	s := session.New(session.Params{Protocol: "test", Output: out, Term: "vt100"})
	s.SetSize(session.Size{Cols: 80, Rows: 24})
	t.Cleanup(func() { s.Close("test end") })
	p, _ := term.Lookup("vt100")
	ct := New(s, p, Options{EscTimeout: 20 * time.Millisecond})
	panel, err := form.Parse("test", panelText, nil)
	if err != nil {
		t.Fatal(err)
	}
	sc, err := form.Lay(panel, ct.Caps(), map[string]string{"NAME": "ab"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := ct.Show(sc); err != nil {
		t.Fatal(err)
	}
	return ct, s, out
}

func read(t *testing.T, ct *Terminal, s *session.Session, input string) form.Reply {
	t.Helper()
	s.Input([]byte(input))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r, err := ct.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestDrawn(t *testing.T) {
	ct, _, out := start(t)
	got := out.String()
	// vt100: bold title, the label of PF3 is the profile's F3, fields
	// underlined, the cursor in NAME after its value.
	// Keypad transmit mode first (vt100 smkx), as curses' keypad().
	if !strings.HasPrefix(got, "\x1b[?1h\x1b=") {
		t.Errorf("no smkx first: %q", got)
	}
	for _, want := range []string{"\x1b[1m", "TITLE F3", "\x1b[4m", "Name ===>", "ab"} {
		if !strings.Contains(got, want) {
			t.Errorf("screen lacks %q: %q", want, got)
		}
	}
	c := ct.Caps()
	if c.Family != Family || c.Rows != 24 || c.Cols != 80 || c.Color || !c.Highlight {
		t.Errorf("caps %+v", c)
	}
	// vt100 has kf1..kf10: PF11, PF12 and up are the fallbacks.
	if c.Label(form.PF(3)) != "F3" || c.Label(form.PF(11)) != "Esc -" || c.Label(form.PF(13)) != "Ctrl-F 13" {
		t.Errorf("labels %v", c.Labels)
	}
}

// Typing goes in the fields; Return sends the changed ones; CR LF is
// one Return.
func TestFieldsAndEnter(t *testing.T) {
	ct, s, _ := start(t)
	// The cursor is at NAME's start: overtype, then Tab to NUM, where a
	// letter is refused, then the hidden field.
	r := read(t, ct, s, "xy\t1a2\tsecret\r\n")
	if r.Key != form.Enter || r.Raw != "Return" {
		t.Errorf("key %s %q", r.Key, r.Raw)
	}
	want := map[string]string{"NAME": "xy", "NUM": "12", "PW": "secret"}
	for k, v := range want {
		if r.Fields[k] != v {
			t.Errorf("%s = %q, want %q (%v)", k, r.Fields[k], v, r.Fields)
		}
	}
	if r.Cursor.Row != 3 {
		t.Errorf("cursor %+v", r.Cursor)
	}
	// The LF was dropped: the next key is the next one typed.
	if r := read(t, ct, s, "\x1bOR"); r.Key != form.PF(3) || r.Raw != "F3" {
		t.Errorf("F3: %s %q", r.Key, r.Raw)
	}
}

func TestFallbackKeys(t *testing.T) {
	ct, s, _ := start(t)
	for _, c := range []struct {
		in   string
		want form.Key
	}{
		{"\x1b3", form.PF(3)},
		{"\x1b=", form.PF(12)},
		{"\x1b-", form.PF(11)}, // ESC - waits for the ESC timeout
		{"\x06" + "13", form.PF(13)},
		{"\x06" + "24", form.PF(24)},
		{"\x10" + "2", form.PA2},
		{"\x10" + "s", form.SysReq},
		{"\x0c", form.Clear},
	} {
		if r := read(t, ct, s, c.in); r.Key != c.want {
			t.Errorf("%q: %s, want %s", c.in, r.Key, c.want)
		}
	}
	// CLEAR and PA keys send no field, as a 3270's short read.
	s.Input([]byte("zz"))
	if r := read(t, ct, s, "\x0c"); len(r.Fields) != 0 || r.Extra["AIDHEX"] != "^L" {
		t.Errorf("CLEAR: %+v", r)
	}
	// A sequence that is not one: its characters are typed.
	if r := read(t, ct, s, "\x06x\r"); r.Key != form.Enter || r.Fields["NAME"] != "zzx" {
		t.Errorf("not a sequence: %+v", r)
	}
}

// Editing keys from the profile: Backspace (^H on a vt100), arrows.
func TestEditKeys(t *testing.T) {
	ct, s, _ := start(t)
	// End of "ab", two backspaces, a letter, the right arrow (a blank) and a letter.
	r := read(t, ct, s, "\x05\x08\x08Q\x1bOCZ\r")
	if got := r.Fields["NAME"]; got != "Q Z" {
		t.Errorf("NAME %q", got)
	}
}

func TestFacts(t *testing.T) {
	ct, _, _ := start(t)
	vars := map[string]string{}
	for _, f := range ct.Facts() {
		vars[f.Var] = f.Value
		if f.Label == "" {
			t.Errorf("fact %s has no label", f.Var)
		}
	}
	if vars["TTYPE"] != "vt100" || vars["SIZE"] != "24 x 80" || vars["PROTO"] != "test" {
		t.Errorf("facts %v", vars)
	}
}

func TestKeymapErrors(t *testing.T) {
	for _, s := range []string{
		`{"caps": {"kf1": "PF99"}}`,
		`{"sequences": {"^1": "ENTER"}}`,
		`{"sequences": {"\\Q": "ENTER"}}`,
		`{"labels": {"F1": "x"}}`,
		`{"bogus": {}}`,
	} {
		if _, err := ParseKeymap([]byte(s)); err == nil {
			t.Errorf("%s accepted", s)
		}
	}
}

// Every message of res/text is used, and every one used exists.
func TestCatalog(t *testing.T) {
	var srcs []string
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		srcs = append(srcs, string(b))
	}
	missing, unused := cat.Check(srcs)
	if len(missing)+len(unused) > 0 {
		t.Errorf("missing %v, unused %v", missing, unused)
	}
}
