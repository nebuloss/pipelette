package termclient_test

import (
	"bytes"
	"context"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/admin/termclient"
	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/plugintest"
	"github.com/nebuloss/pipelette/internal/term/vtscreen"
)

// The web terminal as a 3270 display on pipelette's own TN3270 server
// (the forms application): what the browser shows, as a terminal would
// draw it.

// display is the browser side of a 3270 session.
type display struct {
	t      *testing.T
	in     chan []byte
	resize chan termclient.Size
	done   chan error

	mu   sync.Mutex
	scr  *vtscreen.Screen
	raw  []byte
	mark int // the screen's generation when the last key was sent
	rawn int // and the output's length
}

// classic offers no TN3270E: the server speaks classic TN3270.
const classic = `{"negotiation_timeout_ms":1000,"offer":["terminal-type","suppress-go-ahead"]}`

func open3270(t *testing.T, termType string, z termclient.Size, options string) *display {
	t.Helper()
	return open3270Page(t, termType, z, options, "")
}

// open3270Page is open3270 with the terminal in that code page.
func open3270Page(t *testing.T, termType string, z termclient.Size, options, page string) *display {
	t.Helper()
	l := model.Listener{Proto: "telnet", Backend: "forms"}
	if options != "" {
		l.Options = []byte(options)
	}
	addr := plugintest.Start(t, l)["telnet"]
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	d := &display{t: t, in: make(chan []byte, 64), resize: make(chan termclient.Size, 4), done: make(chan error, 1),
		scr: vtscreen.New(vtscreen.Options{Cols: z.Cols, Rows: z.Rows})}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() {
		d.done <- termclient.Run(ctx, "telnet", conn, termclient.Term{
			Input: d.in, Resize: d.resize, Output: d.output, Size: z, TermType: termType, CodePage: page,
		})
	}()
	return d
}

func (d *display) output(p []byte) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.raw = append(d.raw, p...)
	d.scr.Write(p)
	return nil
}

// send types; what see looks for afterwards must be drawn after it.
func (d *display) send(s string) {
	d.mu.Lock()
	d.mark, d.rawn = d.scr.Gen(), len(d.raw)
	d.mu.Unlock()
	d.in <- []byte(s)
}

// see waits for text on the screen, drawn since the last send; it
// returns where.
func (d *display) see(text string) (row, col int) {
	d.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		d.mu.Lock()
		r, c, _, ok := d.scr.Find(text, d.mark)
		screen := d.scr.String()
		d.mu.Unlock()
		if ok {
			return r, c
		}
		select {
		case err := <-d.done:
			d.done <- err
			d.t.Fatalf("ended (%v) before %q; screen:\n%s", err, text, screen)
		default:
		}
		if time.Now().After(deadline) {
			d.t.Fatalf("expected %q; screen:\n%s", text, screen)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// sent is what the browser was sent since the last send.
func (d *display) sent() []byte {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]byte(nil), d.raw[d.rawn:]...)
}

func (d *display) row(r int) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.scr.Row(r)
}

func (d *display) cell(r, c int) vtscreen.Cell {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.scr.At(r, c)
}

func (d *display) ended() {
	d.t.Helper()
	select {
	case err := <-d.done:
		if err != nil {
			d.t.Errorf("session ended with %v", err)
		}
	case <-time.After(10 * time.Second):
		d.t.Fatalf("the session did not end; screen:\n%s", d.scr.String())
	}
}

// signOn answers the sign-on panel: a wrong password first, then the
// right one.
func (d *display) signOn() {
	d.t.Helper()
	d.see("TN3270 SIGN-ON")
	d.see("User ID  ===>")
	d.send(plugintest.User + "\twrong\r")
	d.see("Sign-on refused")
	d.send(plugintest.User + "\t" + plugintest.Password + "\r")
	d.see("3270 TEST MENU")
}

const pf3 = "\x1bOR" // xterm.js's F3

// Classic TN3270, model 2: sign on, fields (a numeric field refusing a
// letter), the terminal panel, PF3 back and sign off.
func TestTN3270Classic(t *testing.T) {
	d := open3270(t, "IBM-3278-2", termclient.Size{Cols: 80, Rows: 25}, classic)
	d.see("IBM-3278-2")
	d.see("24 x 80")
	// The operator information line under the screen.
	if r := d.row(24); !strings.HasPrefix(r, " IBM-3278-2 ") {
		t.Errorf("information line %q", r)
	}
	d.signOn()
	if r, _ := d.see(plugintest.User); r != 0 {
		t.Errorf("the user on row %d", r)
	}
	d.send("1\r")
	d.see("FIELDS")
	d.send("hello\t\t\tx")
	d.see("X ⌐ (protected or numeric)")
	d.send("42\r")
	d.see(`F1 = "hello"`)
	d.see(`F4 = "42"`)
	d.send(pf3)
	d.see("3270 TEST MENU")
	d.send("4\r")
	d.see("TN3270 (RFC 1576)")
	d.see("IBM-3278-2")
	d.send(pf3)
	d.see("3270 TEST MENU")
	// CLEAR: the screen blanked here, the menu drawn again by the host.
	d.send("\x0c")
	d.see("3270 TEST MENU")
	// PA1 on the keys panel: a short read.
	d.send("3\r")
	d.see("KEYS")
	d.send("\x101")
	d.see("PA1")
	d.send(pf3)
	d.see("PF3")
	d.send(pf3)
	d.see("3270 TEST MENU")
	d.send(pf3)
	d.ended()
	d.mu.Lock()
	defer d.mu.Unlock()
	if bytes.Contains(d.raw, []byte(plugintest.Password)) {
		t.Error("the password was shown")
	}
}

// TN3270E (RFC 2355): the device type with -E, an LU name given, the
// query answered, records headed.
func TestTN3270Enhanced(t *testing.T) {
	d := open3270(t, "IBM-3278-2-E", termclient.Size{Cols: 80, Rows: 25}, "")
	d.see("LU name    PIPE")
	if r := d.row(24); !strings.HasPrefix(r, " IBM-3278-2-E PIPE") {
		t.Errorf("information line %q", r)
	}
	d.signOn()
	d.send("4\r")
	d.see("TN3270E (RFC 2355)")
	d.see("Summary, Usable Area")
	d.see("Highlighting    yes")
	d.send(pf3)
	d.see("3270 TEST MENU")
	d.send(pf3)
	d.ended()
}

// Model 5: the alternate screen is 27x132.
func TestTN3270Model5(t *testing.T) {
	for _, tt := range []string{"IBM-3278-5", "IBM-DYNAMIC"} {
		t.Run(tt, func(t *testing.T) {
			t.Parallel()
			d := open3270(t, tt, termclient.Size{Cols: 132, Rows: 28}, "")
			d.see("27 x 132")
			if r := d.row(27); !strings.HasPrefix(r, " "+tt+" ") {
				t.Errorf("information line %q", r)
			}
			d.signOn()
			d.send("5\r")
			// The screen panel fills the whole screen.
			d.see("27 rows x 132 columns")
			if r, _ := d.see("27 PF3 back"); r != 26 {
				t.Errorf("the last row is %d", r)
			}
			d.send(pf3)
			d.see("3270 TEST MENU")
		})
	}
}

// A 3279: the colours panel in the seven colours (xterm's 256-colour
// indexes) and the highlights.
func TestTN3270Colours(t *testing.T) {
	d := open3270(t, "IBM-3279-2", termclient.Size{Cols: 80, Rows: 25}, "")
	d.signOn()
	d.send("2\r")
	d.see("COLOURS")
	r, c := d.see("Reverse    value F2")
	if !d.cell(r, c).Reverse {
		t.Errorf("reverse not shown: %+v", d.cell(r, c))
	}
	r, c = d.see("Underline  value F4")
	if !d.cell(r, c).Underline {
		t.Errorf("underline not shown: %+v", d.cell(r, c))
	}
	out := d.sent()
	for _, idx := range []string{"75", "203", "213", "83", "87", "227", "231"} {
		if !bytes.Contains(out, []byte("38;5;"+idx+"m")) {
			t.Errorf("colour %s not used: %q", idx, out)
		}
	}
	d.send(pf3)
	d.see("3270 TEST MENU")
}

// A host in code page 297 (telnet option code_page) and the terminal in
// the same page, as the admin UI opens it: accents typed come back.
func TestTN3270CodePage(t *testing.T) {
	d := open3270Page(t, "IBM-3278-2", termclient.Size{Cols: 80, Rows: 25},
		`{"negotiation_timeout_ms":1000,"offer":["terminal-type","suppress-go-ahead"],"code_page":"297"}`, "297")
	d.signOn()
	d.send("1\r")
	d.see("FIELDS")
	d.send("àéç§\r")
	d.see(`F1 = "àéç§"`)
	d.send(pf3)
	d.see("3270 TEST MENU")
	d.send(pf3)
	d.ended()
}
