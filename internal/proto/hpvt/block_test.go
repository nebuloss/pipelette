package hpvt_test

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/nebuloss/pipelette/internal/plugintest"
	"github.com/nebuloss/pipelette/internal/proto/hpvt"
)

// waitMode waits until the client's driver is in mode m with a read
// pending.
func (c *client) waitMode(m byte) {
	c.t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.wait("a read in driver mode", func() bool { return c.mode == m && c.readID != nil })
}

// controls returns the terminal control requests so far.
func (c *client) controls() [][]byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([][]byte(nil), c.control...)
}

// The forms backend on NS/VT, as a VPLUS application drives the client:
// the sign-on panel is the logon (plugin.Greeter); each Read is a block
// read: driver mode 2 (block) once, edited with RS as the alternate
// terminator, echo off; the client's terminal answers the trigger, the
// DC2 is answered locally, and the completion (0x0008, the terminator)
// carries the GS-separated fields.
func TestFormsBlockMode(t *testing.T) {
	c := dial(t, start(t, hpvt.Options{}, "forms"))
	// The terminal ID: an unedited read ended by CR, timed.
	c.Expect("\x1b*s^\x11")
	r := parseRead(c.waitRead(0))
	if r.timeout != 2 || r.flags != 0xa000 {
		t.Errorf("ID read %+v", r)
	}
	c.Type("2392A\r")
	c.Expect("HP 2392A SIGN-ON")
	c.waitMode(2)
	ctl := c.controls()
	// After the negotiation's two: the ID read's driver (unedited, CR),
	// block mode alone, then echo off, edited, RS.
	if len(ctl) < 4 {
		t.Fatalf("terminal control: % x", ctl)
	}
	mode, drv := ctl[len(ctl)-2], ctl[len(ctl)-1]
	if binary.BigEndian.Uint16(mode[8:]) != 0x2000 || mode[12] != 2 || len(mode) != 20 {
		t.Errorf("driver mode request % x", mode)
	}
	if binary.BigEndian.Uint16(drv[8:]) != 0xd000 || drv[10] != 1 || drv[11] != 1 || drv[12] != 0 || drv[14] != 0x1e {
		t.Errorf("block driver request % x", drv)
	}
	if last, _ := c.lastRead(); parseRead(last).flags != 0xa000 || parseRead(last).count != 4000 {
		t.Errorf("block read %+v", parseRead(last))
	}
	// The client's terminal: the read trigger it got, DC2, the block.
	c.Expect("\x11")
	c.Type("\x12test\x1d" + plugintest.Password + "\x1e")
	c.Expect("\x1bh\x1bc\x11")
	c.Expect("HP 2392A FORMS MENU")
	c.waitMode(2)
	if len(c.controls()) != len(ctl) {
		t.Errorf("driver requests again: % x", c.controls()[len(ctl):])
	}
	c.Type("\x12" + "4\x1e")
	c.Expect("NS/VT client's block driver mode")
	c.waitMode(2)
	c.Type("\x12\x1br\x1e") // f3: back
	c.Expect("FORMS MENU")
	c.waitMode(2)
	c.Type("\x12\x1br\x1e") // f3: sign off
	if r := c.ExpectTerminated(); r != 0 {
		t.Errorf("terminate reason %d", r)
	}
	c.checkClean()
}

// A client that refuses block driver mode (freevt3k with a terminal
// type other than 10): status 0x1000, and the forms go on in character
// mode, key by key.
func TestFormsBlockRefused(t *testing.T) {
	c := dial(t, start(t, hpvt.Options{}, "forms"))
	c.mu.Lock()
	c.noBlock = true
	c.mu.Unlock()
	c.Expect("\x1b*s^\x11")
	c.Type("\r") // no ID
	c.Expect("HP2392 SIGN-ON")
	// Refused: format and block mode off, the sign-on panel in
	// character mode.
	c.Expect("\x1bX\x1b&k0B")
	c.Expect("HP2392 SIGN-ON")
	mode := c.controls()
	found := false
	for _, m := range mode {
		if len(m) == 20 && binary.BigEndian.Uint16(m[8:]) == 0x2000 && m[12] == 2 {
			found = true
		}
		if len(m) == 20 && m[12] == 2 && !bytes.Equal(m[8:10], []byte{0x20, 0}) {
			t.Errorf("block mode asked with more: % x", m)
		}
	}
	if !found {
		t.Errorf("no driver mode request: % x", mode)
	}
	c.Type("test\t" + plugintest.Password + "\r")
	c.Expect("FORMS MENU")
	c.Type("x\r")
	if r := c.ExpectTerminated(); r != 0 {
		t.Errorf("terminate reason %d", r)
	}
}
