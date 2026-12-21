package termclient_test

import (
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

// display5250 is the admin terminal as a 5250 display against a real
// telnet server running the forms application, its browser side a
// small terminal (vtscreen) of cols x rows.
type display5250 struct {
	t    *testing.T
	in   chan []byte
	done chan error
	mu   sync.Mutex
	vt   *vtscreen.Screen
}

func open5250(t *testing.T, termType string, cols, rows int, user string) *display5250 {
	t.Helper()
	addrs := plugintest.Start(t, model.Listener{Name: "tn", Proto: "telnet", Backend: "forms"})
	conn, err := net.Dial("tcp", addrs["tn"])
	if err != nil {
		t.Fatal(err)
	}
	d := &display5250{t: t, in: make(chan []byte, 64), done: make(chan error, 1), vt: vtscreen.New(vtscreen.Options{Cols: cols, Rows: rows})}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() {
		d.done <- termclient.Run(ctx, "telnet", conn, termclient.Term{
			Input: d.in, Resize: make(chan termclient.Size), Size: termclient.Size{Cols: cols, Rows: rows},
			TermType: termType, User: user,
			Output: func(p []byte) error {
				d.mu.Lock()
				defer d.mu.Unlock()
				d.vt.Write(p)
				return nil
			},
		})
	}()
	return d
}

func (d *display5250) screen() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.vt.String()
}

// expect waits until every text shows on the screen at once.
func (d *display5250) expect(texts ...string) {
	d.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		scr := d.screen()
		ok := true
		for _, s := range texts {
			ok = ok && strings.Contains(scr, s)
		}
		if ok {
			return
		}
		select {
		case err := <-d.done:
			d.t.Fatalf("ended (%v) before %q:\n%s", err, texts, scr)
		default:
		}
		if time.Now().After(deadline) {
			d.t.Fatalf("expected %q:\n%s", texts, scr)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// unlocked waits until the information line no longer says the
// keyboard is locked (the host's read came).
func (d *display5250) unlocked() {
	d.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for strings.Contains(d.screen(), "X SYSTEM") {
		if time.Now().After(deadline) {
			d.t.Fatalf("keyboard still locked:\n%s", d.screen())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (d *display5250) send(s string) { d.in <- []byte(s) }

// ended waits for a clean end of the session.
func (d *display5250) ended() {
	d.t.Helper()
	select {
	case err := <-d.done:
		if err != nil {
			d.t.Errorf("session ended with %v", err)
		}
	case <-time.After(10 * time.Second):
		d.t.Fatalf("the session did not end:\n%s", d.screen())
	}
}

// A 3179-2 (24x80): the sign-on display, a user and password typed,
// the menu; the fields display sends what was typed and the field the
// host tagged; F3 goes back to the menu, the terminal display shows the
// query reply and the environment sent; Attention reaches the keys
// display; 90 signs off.
func TestTN5250SignOn(t *testing.T) {
	d := open5250(t, "IBM-3179-2", 80, 25, "")
	d.expect("Sign On", "Terminal type IBM-3179-2, screen 24 x 80", "F3=Exit", "IBM-3179-2")
	d.unlocked()
	d.send(plugintest.User + "\t" + plugintest.Password + "\r")
	d.expect("PIPELETTE 5250 TEST MENU", strings.ToUpper(plugintest.User), "90 Sign off")
	if strings.Contains(d.screen(), plugintest.Password) {
		t.Error("the password showed")
	}
	d.unlocked()
	d.send("1\r")
	d.expect("FIELDS", "Received")
	d.unlocked()
	d.send("abc\r")
	d.expect(`F1 = "abc"`, "Key     Enter")
	d.unlocked()
	d.send("\x1bOR") // F3
	d.expect("PIPELETTE 5250 TEST MENU")
	d.unlocked()
	d.send("4\r")
	d.expect("TERMINAL", "Query reply     3179-2", "Code page       37", "KBDTYPE=USB", "CHARSET=697")
	d.unlocked()
	d.send("\x1b[24~") // F12
	d.expect("PIPELETTE 5250 TEST MENU")
	d.unlocked()
	// Attention (Ctrl-P A): a No-op record with the ATN flag.
	d.send("3\r")
	d.expect("KEYS")
	d.unlocked()
	d.send("\x10a")
	d.expect("Key       Attention")
	d.unlocked()
	d.send("\x1bOR")
	d.expect("Key       F3")
	d.unlocked()
	d.send("\x1bOR")
	d.expect("PIPELETTE 5250 TEST MENU")
	d.unlocked()
	d.send("90\r")
	d.ended()
}

// F3 on the sign-on display leaves: the host closes, the session ends.
func TestTN5250Exit(t *testing.T) {
	d := open5250(t, "IBM-5555-C01", 80, 25, "")
	d.expect("Sign On")
	d.unlocked()
	d.send("\x1bOR")
	d.ended()
}

// A 3477-FC is 27x132 (Clear Unit Alternate); USER from NEW-ENVIRON
// fills the sign-on display's user field.
func TestTN5250Wide(t *testing.T) {
	d := open5250(t, "IBM-3477-FC", 132, 28, plugintest.User)
	d.expect("Sign On", "screen 27 x 132", strings.ToUpper(plugintest.User))
	d.unlocked()
	// The information line under the 27 rows.
	d.mu.Lock()
	info := d.vt.Row(27)
	d.mu.Unlock()
	if !strings.Contains(info, "IBM-3477-FC") {
		t.Errorf("information line %q", info)
	}
	// The user field holds TEST: the password, then Enter.
	d.send("\t" + plugintest.Password + "\r")
	d.expect("PIPELETTE 5250 TEST MENU")
	d.unlocked()
	d.send("4\r")
	d.expect("Query reply     3477-FC", "27 x 132")
}
