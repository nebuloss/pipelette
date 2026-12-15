package tn3270_test

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/model"
	_ "github.com/nebuloss/pipelette/internal/plugins"
	"github.com/nebuloss/pipelette/internal/plugintest"
	"github.com/nebuloss/pipelette/internal/proto/telnet/tn3270"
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
	optTN3270E = 40
)

// client is a scripted 3270 emulator: it agrees to BINARY, EOR and
// TERMINAL-TYPE (and TN3270E if e), answers the query, and gathers
// records.
type client struct {
	t       *testing.T
	c       net.Conn
	e       bool
	device  string
	lu      string
	fns     []byte // functions asked for
	replies []byte
	recs    chan []byte
	subs    chan []byte // TN3270E subnegotiations received
	state   map[[2]byte]bool
	seq     uint16
	// IND$FILE, as x3270's ft_dft.c: what an upload sends, what a
	// download and the message channel received.
	upload   []byte
	download []byte
	ftMsg    string
	ftMsgCh  bool
	recnum   uint32
}

func dial(t *testing.T, addr string, e bool, device, lu string, fns []byte) *client {
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	cl := &client{t: t, c: c, e: e, device: device, lu: lu, fns: fns, recs: make(chan []byte, 32), subs: make(chan []byte, 32), state: map[[2]byte]bool{}}
	go cl.run()
	return cl
}

func (cl *client) raw(b ...byte) { cl.c.Write(b) }

func (cl *client) sub(opt byte, data ...byte) {
	b := []byte{iac, sb, opt}
	b = append(b, data...)
	cl.raw(append(b, iac, se)...)
}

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
			cl.negotiate(cmd, opt)
		case sb:
			var data []byte
			for {
				b, _ := r.ReadByte()
				if b == iac {
					n, _ := r.ReadByte()
					if n == se {
						break
					}
					data = append(data, n)
					continue
				}
				data = append(data, b)
			}
			cl.subneg(data)
		}
	}
}

func (cl *client) negotiate(cmd, opt byte) {
	wants := map[byte]bool{optBinary: true, optEOR: true, optTType: true, optTN3270E: cl.e}
	switch cmd {
	case do, will:
		key := [2]byte{cmd, opt}
		if cl.state[key] {
			return
		}
		cl.state[key] = true
		yes, no := byte(will), byte(wont)
		if cmd == will {
			yes, no = do, dont
		}
		if wants[opt] && !(cmd == will && opt == optTType) {
			cl.raw(iac, yes, opt)
		} else {
			cl.raw(iac, no, opt)
		}
	}
}

func (cl *client) subneg(d []byte) {
	switch {
	case len(d) >= 2 && d[0] == optTType && d[1] == 1:
		cl.sub(optTType, append([]byte{0}, cl.device...)...)
	case len(d) >= 1 && d[0] == optTN3270E:
		cl.subs <- d[1:]
		switch {
		case len(d) >= 3 && d[1] == 8 && d[2] == 2: // SEND DEVICE-TYPE
			req := append([]byte{optTN3270E, 2, 7}, cl.device...)
			if cl.lu != "" {
				req = append(append(req, 1), cl.lu...)
			}
			cl.sub(req[0], req[1:]...)
		case len(d) >= 3 && d[1] == 2 && d[2] == 4: // DEVICE-TYPE IS
			cl.sub(optTN3270E, append([]byte{3, 7}, cl.fns...)...)
		case len(d) >= 3 && d[1] == 3 && d[2] == 7: // FUNCTIONS REQUEST (counter)
			cl.sub(optTN3270E, append([]byte{3, 4}, d[3:]...)...)
		}
	}
}

// next returns the next 3270 record (header checked and removed in E
// mode), answering a query on the way.
func (cl *client) next() []byte {
	cl.t.Helper()
	for {
		select {
		case rec, ok := <-cl.recs:
			if !ok {
				cl.t.Fatal("connection closed")
			}
			if cl.e {
				if len(rec) < 5 {
					cl.t.Fatalf("short TN3270E record % x", rec)
				}
				rec = rec[5:]
			}
			if len(rec) > 3 && rec[0] == tn3270.CmdWriteStructure && rec[3] == 0xD0 {
				cl.dft(rec[1:])
				continue
			}
			if len(rec) > 0 && rec[0] == tn3270.CmdWriteStructure {
				cl.send(append([]byte{0x88}, cl.replies...))
				continue
			}
			return rec
		case <-time.After(plugintest.Timeout):
			cl.t.Fatal("no record")
		}
	}
}

// nextRaw is the next record as sent, header included.
func (cl *client) nextRaw() []byte {
	cl.t.Helper()
	select {
	case rec := <-cl.recs:
		return rec
	case <-time.After(plugintest.Timeout):
		cl.t.Fatal("no record")
	}
	return nil
}

func (cl *client) send(rec []byte) {
	if cl.e {
		h := []byte{0, 0, 0, 0, 0}
		binary.BigEndian.PutUint16(h[3:], cl.seq)
		cl.seq++
		rec = append(h, rec...)
	}
	var b []byte
	for _, x := range rec {
		if x == iac {
			b = append(b, iac)
		}
		b = append(b, x)
	}
	cl.c.Write(append(b, iac, eor))
}

// screen reads an outbound record into text (by address) and the data
// addresses of its unprotected fields.
func screen(t *testing.T, rec []byte, cols int) (string, []int) {
	t.Helper()
	if len(rec) < 2 || (rec[0] != tn3270.CmdEraseWriteAlt && rec[0] != tn3270.CmdEraseWrite) {
		t.Fatalf("not an erase/write: % x", rec)
	}
	cells := map[int]byte{}
	var inputs []int
	addr, max := 0, 0
	b := rec[2:]
	for i := 0; i < len(b); i++ {
		switch b[i] {
		case tn3270.OrdSBA:
			addr = tn3270.DecodeAddr(b[i+1], b[i+2])
			i += 2
		case tn3270.OrdSF:
			if b[i+1]&0x20 == 0 {
				inputs = append(inputs, addr+1)
			}
			cells[addr] = ' '
			addr++
			i++
		case tn3270.OrdSFE:
			n := int(b[i+1])
			for k := 0; k < n; k++ {
				if b[i+2+2*k] == 0xC0 && b[i+3+2*k]&0x20 == 0 {
					inputs = append(inputs, addr+1)
				}
			}
			cells[addr] = ' '
			addr++
			i += 1 + 2*n
		case tn3270.OrdIC:
		case tn3270.OrdRA:
			to := tn3270.DecodeAddr(b[i+1], b[i+2])
			for ; addr < to; addr++ {
				cells[addr] = b[i+3]
			}
			i += 3
		case tn3270.OrdSA:
			i += 2
		default:
			cells[addr] = b[i]
			addr++
		}
		if addr > max {
			max = addr
		}
	}
	var sb strings.Builder
	for a := 0; a < max; a++ {
		if a%cols == 0 {
			sb.WriteByte('\n')
		}
		if c, ok := cells[a]; ok {
			sb.WriteString(tn3270.Decode([]byte{c}))
		} else {
			sb.WriteByte(' ')
		}
	}
	return sb.String(), inputs
}

// key sends an AID with fields (address: text).
func (cl *client) key(aid byte, fields map[int]string) {
	rec := []byte{aid}
	a := tn3270.EncodeAddr(0)
	rec = append(rec, a[0], a[1])
	for addr, text := range fields {
		a := tn3270.EncodeAddr(addr)
		rec = append(append(rec, tn3270.OrdSBA, a[0], a[1]), tn3270.Encode(text)...)
	}
	cl.send(rec)
}

func expect(t *testing.T, text string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Fatalf("screen lacks %q:%s", w, text)
		}
	}
}

func telnetServer(t *testing.T) string {
	return plugintest.Start(t, model.Listener{Proto: "telnet"})["telnet"]
}

// Classic TN3270 (RFC 1576): terminal type IBM-3278-2, BINARY and EOR;
// sign on, open the terminal panel, sign off.
func TestClassic(t *testing.T) {
	cl := dial(t, telnetServer(t), false, "IBM-3278-2", "", nil)
	text, in := screen(t, cl.next(), 80)
	expect(t, text, "TN3270 SIGN-ON", "IBM-3278-2", "24 x 80")
	if len(in) != 2 {
		t.Fatalf("sign-on fields %v", in)
	}
	cl.key(tn3270.AIDEnter, map[int]string{in[0]: plugintest.User, in[1]: "wrong"})
	text, in = screen(t, cl.next(), 80)
	expect(t, text, "Sign-on refused")
	cl.key(tn3270.AIDEnter, map[int]string{in[0]: plugintest.User, in[1]: plugintest.Password})
	text, in = screen(t, cl.next(), 80)
	expect(t, text, "3270 TEST MENU", plugintest.User)
	cl.key(tn3270.AIDEnter, map[int]string{in[0]: "4"})
	text, _ = screen(t, cl.next(), 80)
	expect(t, text, "TN3270 (RFC 1576)", "IBM-3278-2")
	cl.key(tn3270.AIDPF3, nil)
	text, in = screen(t, cl.next(), 80)
	expect(t, text, "3270 TEST MENU")
	// Fields: what is typed comes back on the panel.
	cl.key(tn3270.AIDEnter, map[int]string{in[0]: "1"})
	_, in = screen(t, cl.next(), 80)
	cl.key(tn3270.AIDEnter, map[int]string{in[0]: "hello"})
	text, _ = screen(t, cl.next(), 80)
	expect(t, text, `F1 = "hello"`, "ENTER")
	cl.key(tn3270.AIDPF3, nil)
	cl.next()
	cl.key(tn3270.AIDPF3, nil)
	select {
	case _, ok := <-cl.recs:
		if ok {
			t.Error("a record after signing off")
		}
	case <-time.After(plugintest.Timeout):
		t.Error("still connected after signing off")
	}
}

// TN3270E (RFC 2355): device type with an LU name, functions narrowed
// by the server, headed records, the query's 27x132 alternate screen.
func TestEnhanced(t *testing.T) {
	cl := dial(t, telnetServer(t), true, "IBM-3278-5-E", "MYLU01", []byte{0, 2})
	// Usable Area 80x24, Color, Implicit Partition 80x24 / 132x27.
	cl.replies = []byte{
		0, 10, 0x81, 0x81, 0x01, 0x00, 0, 80, 0, 24,
		0, 6, 0x81, 0x86, 0x00, 0x08,
		0, 17, 0x81, 0xA6, 0, 0, 0x0B, 0x01, 0x00, 0, 80, 0, 24, 0, 132, 0, 27,
	}
	text, in := screen(t, cl.next(), 132)
	expect(t, text, "MYLU01", "27 x 132", "IBM-3278-5-E")
	cl.key(tn3270.AIDEnter, map[int]string{in[0]: plugintest.User, in[1]: plugintest.Password})
	_, in = screen(t, cl.next(), 132)
	cl.key(tn3270.AIDEnter, map[int]string{in[0]: "4"})
	text, _ = screen(t, cl.next(), 132)
	expect(t, text, "TN3270E (RFC 2355)", "RESPONSES", "Usable Area", "Implicit Partition", "Colour          yes")
	// The server's counter-proposal dropped BIND-IMAGE.
	var saw bool
	for len(cl.subs) > 0 {
		if d := <-cl.subs; bytes.Equal(d, []byte{3, 7, 2}) {
			saw = true
		}
	}
	if !saw {
		t.Error("no FUNCTIONS REQUEST RESPONSES counter-proposal")
	}
}

// A 3287 printer with SCS-CTL-CODES gets an SCS test page and PRINT-EOJ.
func TestPrinter(t *testing.T) {
	cl := dial(t, telnetServer(t), true, "IBM-3287-1", "", []byte{3})
	page := cl.nextRaw()
	if page[0] != 0x01 || !strings.Contains(tn3270.Decode(page[5:]), "PRINTER TEST PAGE") {
		t.Fatalf("test page % x", page)
	}
	if eoj := cl.nextRaw(); len(eoj) != 5 || eoj[0] != 0x08 {
		t.Fatalf("PRINT-EOJ % x", eoj)
	}
}

// An unknown device type is rejected with INV-DEVICE-TYPE.
func TestRejectDevice(t *testing.T) {
	cl := dial(t, telnetServer(t), true, "IBM-9999-1", "", nil)
	deadline := time.After(plugintest.Timeout)
	for {
		select {
		case d := <-cl.subs:
			if bytes.Equal(d, []byte{2, 6, 5, 4}) {
				return
			}
		case <-deadline:
			t.Fatal("no DEVICE-TYPE REJECT REASON INV-DEVICE-TYPE")
		}
	}
}

func TestAddresses(t *testing.T) {
	for addr, want := range map[int][2]byte{0: {0x40, 0x40}, 80: {0xC1, 0x50}, 1919: {0x5D, 0x7F}, 5000: {0x13, 0x88}} {
		if got := tn3270.EncodeAddr(addr); got != want {
			t.Errorf("EncodeAddr(%d) = % x, want % x", addr, got, want)
		}
		if got := tn3270.DecodeAddr(want[0], want[1]); got != addr {
			t.Errorf("DecodeAddr(% x) = %d", want, got)
		}
	}
}

func TestEBCDIC(t *testing.T) {
	if got := tn3270.Encode("Az 0$é"); !bytes.Equal(got, []byte{0xC1, 0xA9, 0x40, 0xF0, 0x5B, 0x51}) {
		t.Errorf("Encode: % x", got)
	}
	if got := tn3270.Decode([]byte{0xC8, 0x85, 0x93, 0x93, 0x96, 0x00}); got != "Hello" {
		t.Errorf("Decode: %q", got)
	}
}

func TestPanelsRender(t *testing.T) {
	for _, sc := range []tn3270.Screen{{Rows: 24, Cols: 80}, {Rows: 27, Cols: 132, Ext: true, Alt: true}} {
		for _, name := range tn3270.PanelNames() {
			if _, err := tn3270.RenderPanel(name, sc, map[string]string{"USER": "a_b+c%"}); err != nil {
				t.Errorf("%s at %dx%d: %v", name, sc.Rows, sc.Cols, err)
			}
		}
	}
}

// dft answers one DFT structured field as x3270 does.
func (cl *client) dft(f []byte) {
	code := binary.BigEndian.Uint16(f[3:])
	reply := func(b ...byte) {
		r := append([]byte{0x88, 0, 0}, b...)
		binary.BigEndian.PutUint16(r[1:], uint16(len(r)-1))
		cl.send(r)
	}
	rec := func() []byte {
		b := make([]byte, 4)
		binary.BigEndian.PutUint32(b, cl.recnum)
		cl.recnum++
		return b
	}
	switch code {
	case 0x0012: // open: the name at 28, 7 bytes
		cl.ftMsgCh = string(f[28:35]) == "FT:MSG "
		cl.recnum = 1
		reply(0xD0, 0x00, 0x09)
	case 0x4704: // data insert
		n := int(binary.BigEndian.Uint16(f[8:])) - 5
		data := f[10 : 10+n]
		if cl.ftMsgCh {
			cl.ftMsg += string(data)
		} else {
			cl.download = append(cl.download, data...)
		}
		reply(append([]byte{0xD0, 0x47, 0x05, 0x63, 0x06}, rec()...)...)
	case 0x4611: // get
		if len(cl.upload) == 0 {
			reply(0xD0, 0x46, 0x08, 0x69, 0x04, 0x22, 0x00)
			return
		}
		n := min(len(cl.upload), 1000)
		r := append([]byte{0xD0, 0x46, 0x05, 0x63, 0x06}, rec()...)
		r = append(r, 0xC0, 0x80, 0x61, byte((n+5)>>8), byte(n+5))
		reply(append(r, cl.upload[:n]...)...)
		cl.upload = cl.upload[n:]
	case 0x4112: // close
		reply(0xD0, 0x41, 0x09)
	}
}

// IND$FILE: an ASCII upload with CRLF lands with LF; a binary upload of
// every byte value, larger than one insert, comes back unchanged; a
// missing file is reported on the message channel.
func TestIndFile(t *testing.T) {
	cl := dial(t, telnetServer(t), true, "IBM-3278-2-E", "", []byte{2})
	_, in := screen(t, cl.next(), 80)
	cl.key(tn3270.AIDEnter, map[int]string{in[0]: plugintest.User, in[1]: plugintest.Password})
	_, in = screen(t, cl.next(), 80)
	run := func(cmd string) string {
		t.Helper()
		cl.ftMsg = ""
		cl.key(tn3270.AIDEnter, map[int]string{in[0]: cmd})
		text, _ := screen(t, cl.next(), 80)
		return text
	}
	cl.upload = []byte("hello\r\nworld\r\n\x1a")
	expect(t, run("IND$FILE PUT notes.txt ASCII CRLF"), "/notes.txt, 12 bytes")
	if !strings.HasPrefix(cl.ftMsg, "TRANS03") {
		t.Errorf("message %q", cl.ftMsg)
	}
	cl.download = nil
	expect(t, run("IND$FILE GET NOTES.TXT ASCII CRLF"), "/notes.txt")
	if string(cl.download) != "hello\r\nworld\r\n" {
		t.Errorf("download %q", cl.download)
	}
	var all []byte
	for i := 0; i < 20; i++ {
		for b := 0; b < 256; b++ {
			all = append(all, byte(b))
		}
	}
	cl.upload = append([]byte(nil), all...)
	run("IND$FILE PUT 'bin.dat'")
	cl.download = nil
	run("IND$FILE GET bin.dat")
	if !bytes.Equal(cl.download, all) {
		t.Errorf("binary round trip: %d bytes back, want %d", len(cl.download), len(all))
	}
	expect(t, run("IND$FILE GET nosuch.file"), "IND$FILE failed")
	if !strings.Contains(cl.ftMsg, "not found") {
		t.Errorf("message %q", cl.ftMsg)
	}
}

func TestParseIndFile(t *testing.T) {
	for cmd, want := range map[string]string{
		"IND$FILE GET notes.txt ASCII CRLF":        "get notes.txt true true",
		"ind$file put 'USER.DATA' ascii crlf":      "put USER.DATA true true",
		"IND$FILE PUT fn ft a (ASCII CRLF RECFM V": "put fn.ft.a true true",
		"TSO IND$FILE GET x":                       "get x false false",
	} {
		tr, ok, err := tn3270.ParseIndFile(cmd)
		dir := "put"
		if tr.Get {
			dir = "get"
		}
		if got := fmt.Sprint(dir, " ", tr.Name, " ", tr.ASCII, " ", tr.CRLF); !ok || err != nil || got != want {
			t.Errorf("%q: %s %v %v, want %s", cmd, got, ok, err, want)
		}
	}
	if _, ok, _ := tn3270.ParseIndFile("1"); ok {
		t.Error("an option taken for IND$FILE")
	}
}
