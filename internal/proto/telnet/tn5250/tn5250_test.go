package tn5250_test

import (
	"bufio"
	"bytes"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/model"
	_ "github.com/nebuloss/pipelette/internal/plugins"
	"github.com/nebuloss/pipelette/internal/plugintest"
	"github.com/nebuloss/pipelette/internal/proto/telnet/ebcdic"
	"github.com/nebuloss/pipelette/internal/proto/telnet/tn5250"
)

const (
	iac  = 255
	dont = 254
	do   = 253
	wont = 252
	will = 251
	sb   = 250
	se   = 240
	eor  = 239

	optBinary  = 0
	optTType   = 24
	optEOR     = 25
	optEnviron = 39
)

// client is a scripted 5250 emulator, as TTerm and tn5250 behave: it
// agrees to BINARY, EOR, TERMINAL-TYPE and NEW-ENVIRON (sending the IBM
// USERVARs), and answers the 5250 query.
type client struct {
	t     *testing.T
	c     net.Conn
	term  string
	recs  chan []byte
	state map[[2]byte]bool
}

func dial(t *testing.T, term string) *client {
	addr := plugintest.Start(t, model.Listener{Proto: "telnet"})["telnet"]
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	cl := &client{t: t, c: c, term: term, recs: make(chan []byte, 32), state: map[[2]byte]bool{}}
	go cl.run()
	return cl
}

func (cl *client) raw(b ...byte) { cl.c.Write(b) }

func (cl *client) run() {
	defer close(cl.recs)
	r := bufio.NewReader(cl.c)
	var rec []byte
	for {
		x, err := r.ReadByte()
		if err != nil {
			return
		}
		if x != iac {
			rec = append(rec, x)
			continue
		}
		cmd, _ := r.ReadByte()
		switch cmd {
		case iac:
			rec = append(rec, iac)
		case eor:
			cl.recs <- rec
			rec = nil
		case do, dont, will, wont:
			opt, _ := r.ReadByte()
			key := [2]byte{cmd, opt}
			if cl.state[key] || cmd == dont || cmd == wont {
				continue
			}
			cl.state[key] = true
			wants := map[byte]bool{optBinary: true, optEOR: true, optTType: cmd == do, optEnviron: cmd == do}
			yes, no := byte(will), byte(wont)
			if cmd == will {
				yes, no = do, dont
			}
			if wants[opt] {
				cl.raw(iac, yes, opt)
			} else {
				cl.raw(iac, no, opt)
			}
		case sb:
			var d []byte
			for {
				b, _ := r.ReadByte()
				if b == iac {
					if n, _ := r.ReadByte(); n == se {
						break
					} else {
						d = append(d, n)
					}
					continue
				}
				d = append(d, b)
			}
			switch {
			case len(d) >= 2 && d[0] == optTType && d[1] == 1:
				cl.raw(append(append([]byte{iac, sb, optTType, 0}, cl.term...), iac, se)...)
			case len(d) >= 2 && d[0] == optEnviron && d[1] == 1:
				// IS VAR USER VALUE test USERVAR DEVNAME VALUE ... (RFC 4777).
				b := []byte{iac, sb, optEnviron, 0, 0}
				b = append(append(append(b, "USER"...), 1), "test"...)
				for _, kv := range [][2]string{{"DEVNAME", "QPADEV0001"}, {"KBDTYPE", "USB"}, {"CODEPAGE", "37"}, {"CHARSET", "697"}} {
					b = append(append(append(append(b, 3), kv[0]...), 1), kv[1]...)
				}
				cl.raw(append(b, iac, se)...)
			}
		}
	}
}

func (cl *client) send(op, flags byte, data []byte) {
	var b []byte
	for _, x := range tn5250.Record(op, flags, data) {
		if x == iac {
			b = append(b, iac)
		}
		b = append(b, x)
	}
	cl.c.Write(append(b, iac, eor))
}

// display is what the client shows after a record: text by address,
// and the input fields' first cells (row, col from 0).
type display struct {
	rows, cols int
	text       string
	inputs     [][2]int
	cleared    byte // 0x40 Clear Unit, 0x20 Clear Unit Alternate
}

// next reads records until a display write, answering a query.
func (cl *client) next() display {
	cl.t.Helper()
	for {
		var rec []byte
		select {
		case r, ok := <-cl.recs:
			if !ok {
				cl.t.Fatal("connection closed")
			}
			rec = r
		case <-time.After(plugintest.Timeout):
			cl.t.Fatal("no record")
		}
		_, d, err := tn5250.Unwrap(rec)
		if err != nil {
			cl.t.Fatal(err)
		}
		if bytes.Equal(d, tn5250.Query()) {
			reply := []byte{0, 0, 0x88, 0x00, 0x3A, 0xD9, 0x70, 0x80, 0x06, 0x00, 0x01, 0x01, 0x00}
			reply = append(reply, make([]byte, 16)...)
			reply = append(append(append(reply, 0x01), ebcdic.Encode("3477")...), ebcdic.Encode("FC ")...)
			reply = append(reply, make([]byte, 21)...)
			cl.send(tn5250.OpPutGet, 0, reply)
			continue
		}
		return cl.parse(d)
	}
}

func (cl *client) parse(d []byte) display {
	cl.t.Helper()
	ds := display{rows: 24, cols: 80}
	cells := map[int]byte{}
	row, col := 0, 0
	put := func(b byte) {
		cells[row*ds.cols+col] = b
		col++
	}
	for i := 0; i < len(d); i++ {
		switch d[i] {
		case 0x04:
			switch d[i+1] {
			case tn5250.CmdClearUnit:
				ds.cleared = d[i+1]
				i++
			case tn5250.CmdClearUnitAlt:
				ds.cleared, ds.rows, ds.cols = d[i+1], 27, 132
				i += 2
			case tn5250.CmdWriteToDisplay, tn5250.CmdReadMDTFields:
				i += 3
			default:
				cl.t.Fatalf("command %02X", d[i+1])
			}
		case tn5250.OrdSOH:
			i += 1 + int(d[i+1])
		case tn5250.OrdSBA, tn5250.OrdIC:
			if d[i] == tn5250.OrdSBA {
				row, col = int(d[i+1])-1, int(d[i+2])-1
			}
			i += 2
		case tn5250.OrdSF:
			put(' ')
			ds.inputs = append(ds.inputs, [2]int{row, col})
			i += 5
		case tn5250.OrdRA:
			to := (int(d[i+1])-1)*ds.cols + int(d[i+2]) - 1
			for row*ds.cols+col <= to {
				put(d[i+3])
			}
			i += 3
		default:
			if d[i] < 0x40 {
				put(' ') // a display attribute
			} else {
				put(d[i])
			}
		}
	}
	var sb strings.Builder
	for a := 0; a < ds.rows*ds.cols; a++ {
		if a%ds.cols == 0 {
			sb.WriteByte('\n')
		}
		if c, ok := cells[a]; ok && c >= 0x40 {
			sb.WriteString(ebcdic.Decode([]byte{c}))
		} else {
			sb.WriteByte(' ')
		}
	}
	ds.text = sb.String()
	return ds
}

// key sends an AID and fields.
func (cl *client) key(aid byte, fields map[[2]int]string) {
	d := []byte{1, 1, aid}
	for at, text := range fields {
		d = append(append(d, tn5250.OrdSBA, byte(at[0]+1), byte(at[1]+1)), ebcdic.Encode(text)...)
	}
	cl.send(tn5250.OpPutGet, 0, d)
}

func expect(t *testing.T, ds display, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(ds.text, w) {
			t.Fatalf("display lacks %q:%s", w, ds.text)
		}
	}
}

// A 27x132 3477-FC: Clear Unit Alternate, sign on (USER from
// NEW-ENVIRON filled in), the terminal display, Attention on the keys
// display, sign off.
func TestWide(t *testing.T) {
	cl := dial(t, "IBM-3477-FC")
	ds := cl.next()
	if ds.cleared != tn5250.CmdClearUnitAlt {
		t.Errorf("cleared with %02X, want Clear Unit Alternate", ds.cleared)
	}
	expect(t, ds, "Sign On", "QPADEV0001", "IBM-3477-FC", "27 x 132", "TEST")
	if len(ds.inputs) != 2 {
		t.Fatalf("inputs %v", ds.inputs)
	}
	cl.key(tn5250.AIDEnter, map[[2]int]string{ds.inputs[1]: "wrong"})
	ds = cl.next()
	expect(t, ds, "CPF1120")
	cl.key(tn5250.AIDEnter, map[[2]int]string{ds.inputs[1]: plugintest.Password})
	ds = cl.next()
	expect(t, ds, "5250 TEST MENU", plugintest.User)
	cl.key(tn5250.AIDEnter, map[[2]int]string{ds.inputs[0]: "4"})
	ds = cl.next()
	expect(t, ds, "3477-FC", "KBDTYPE=USB", "Code page       37", "Device name     QPADEV0001")
	cl.key(tn5250.AIDF3, nil)
	ds = cl.next()
	cl.key(tn5250.AIDEnter, map[[2]int]string{ds.inputs[0]: "3"})
	cl.next()
	cl.send(tn5250.OpNoOp, tn5250.FlagATN, nil)
	expect(t, cl.next(), "Key       Attention")
	cl.key(0x37, nil) // F7
	expect(t, cl.next(), "Key       F7", "Attention F7")
	cl.key(tn5250.AIDF3, nil)
	cl.next()
	cl.key(tn5250.AIDF3, nil)
	ds = cl.next()
	expect(t, ds, "5250 TEST MENU")
	cl.key(tn5250.AIDEnter, map[[2]int]string{ds.inputs[0]: "90"})
	select {
	case _, ok := <-cl.recs:
		if ok {
			t.Error("a record after signing off")
		}
	case <-time.After(plugintest.Timeout):
		t.Error("still connected after signing off")
	}
}

// A 5555-C01 is 24x80: Clear Unit.
func TestNarrow(t *testing.T) {
	cl := dial(t, "IBM-5555-C01")
	ds := cl.next()
	if ds.cleared != tn5250.CmdClearUnit {
		t.Errorf("cleared with %02X, want Clear Unit", ds.cleared)
	}
	expect(t, ds, "Sign On", "24 x 80")
}

func TestRecord(t *testing.T) {
	rec := tn5250.Record(tn5250.OpPutGet, tn5250.FlagATN, []byte{1, 2, 3})
	if want := []byte{0, 13, 0x12, 0xA0, 0, 0, 4, 0x40, 0, 3, 1, 2, 3}; !bytes.Equal(rec, want) {
		t.Errorf("Record % x, want % x", rec, want)
	}
	h, d, err := tn5250.Unwrap(rec)
	if err != nil || h.Op != tn5250.OpPutGet || h.Flags != tn5250.FlagATN || !bytes.Equal(d, []byte{1, 2, 3}) {
		t.Errorf("Unwrap %+v % x %v", h, d, err)
	}
	for _, bad := range [][]byte{{0, 5}, append([]byte{0, 99}, rec[2:]...), append([]byte{0, 13, 0x12, 0xA1}, rec[4:]...)} {
		if _, _, err := tn5250.Unwrap(bad); err == nil {
			t.Errorf("% x accepted", bad)
		}
	}
}
