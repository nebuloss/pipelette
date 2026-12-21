package termclient

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"sort"
	"strings"
	"unicode"

	"github.com/nebuloss/pipelette/internal/form"
	"github.com/nebuloss/pipelette/internal/ibm/ebcdic"
)

// The 5250 display (RFC 1205, RFC 2877, RFC 4777 as a client; IBM
// SA21-9247, "5250 Functions Reference"). The host's records carry
// commands after ESC (Clear Unit, Write To Display with its orders,
// Read MDT Fields...); the screen keeps the display attribute bytes and
// the format table (the input fields, with their field format words),
// and turns them into block.go's fields after every record: an input
// field is a field of its own length, the other cells take the display
// attribute last written before them, as on the device.

// Record opcodes (RFC 1205 3).
const (
	op5250NoOp      byte = 0x00
	op5250Invite    byte = 0x01
	op5250Output    byte = 0x02
	op5250PutGet    byte = 0x03
	op5250Save      byte = 0x04
	op5250Restore   byte = 0x05
	op5250ReadImmed byte = 0x06
	op5250ReadScr   byte = 0x08
	op5250Cancel    byte = 0x0A
	op5250MsgOn     byte = 0x0B
	op5250MsgOff    byte = 0x0C
)

// Header flags (the variable header's first flag byte).
const (
	flag5250ATN byte = 0x40 // Attention
	flag5250SRQ byte = 0x04 // System Request
)

const gds5250 = 0x12A0

// Commands, after ESC.
const (
	esc5250             byte = 0x04
	cmdClearUnit        byte = 0x40
	cmdClearUnitAlt     byte = 0x20
	cmdClearFmtTable    byte = 0x50
	cmdWriteToDisplay   byte = 0x11
	cmdWriteErrorCode   byte = 0x21
	cmdWriteErrorWindow byte = 0x22
	cmdRoll             byte = 0x23
	cmdReadInputFields  byte = 0x42
	cmdReadMDTFields    byte = 0x52
	cmdReadMDTAlt       byte = 0x82
	cmdReadImmediate    byte = 0x72
	cmdReadScreen       byte = 0x62
	cmdSaveScreen       byte = 0x02
	cmdRestoreScreen    byte = 0x12
	cmdWriteStructured  byte = 0xF3
)

// Orders inside Write To Display.
const (
	ord5SOH  byte = 0x01
	ord5RA   byte = 0x02
	ord5EA   byte = 0x03
	ord5TD   byte = 0x10
	ord5SBA  byte = 0x11
	ord5WEA  byte = 0x12
	ord5IC   byte = 0x13
	ord5MC   byte = 0x14
	ord5WDSF byte = 0x15
	ord5SF   byte = 0x1D
)

// Field format word (two bytes, the first 01xxxxxx).
const (
	ffwBypass     uint16 = 0x2000
	ffwDup        uint16 = 0x1000
	ffwMDT        uint16 = 0x0800
	ffwShift      uint16 = 0x0700
	ffwAutoEnter  uint16 = 0x0080
	ffwFieldExit  uint16 = 0x0040
	ffwMonocase   uint16 = 0x0020
	ffwMandEnter  uint16 = 0x0008
	ffwAdjust     uint16 = 0x0007
	shiftNumOnly  uint16 = 0x0300
	shiftDigits   uint16 = 0x0500
	shiftSigned   uint16 = 0x0700
	adjustZero    uint16 = 0x0005 // right adjust, zero fill
	adjustBlank   uint16 = 0x0006 // right adjust, blank fill
	aidQueryReply byte   = 0x88
)

// aid5250 are the AID codes of the keys (SA21-9247, "AID codes").
var aid5250 = func() map[form.Key]byte {
	m := map[form.Key]byte{form.Enter: 0xF1, form.Clear: 0xBD, form.Help: 0xF3, form.RollDown: 0xF4,
		form.RollUp: 0xF5, form.Print: 0xF6, form.RecordBackspace: 0xF8}
	for i := 0; i < 12; i++ {
		m[form.PF(i+1)] = 0x31 + byte(i)
		m[form.PF(i+13)] = 0xB1 + byte(i)
	}
	return m
}()

// noData are the keys that send the cursor and the AID only.
var noData = map[form.Key]bool{form.Clear: true, form.Help: true, form.Print: true, form.RecordBackspace: true}

// fmt5250 is an input field of the format table.
type fmt5250 struct {
	attr, start, n int
	ffw            uint16
	fcw            []uint16
	mdt            bool
}

// host5250 is the 5250 data stream on a blockScreen.
type host5250 struct {
	s      *blockScreen
	page   *ebcdic.Page
	tt     string // the terminal type, upper case
	wide   bool
	user   string
	send   func(rec []byte) error
	bell   func()
	attrs  []byte    // the display attribute in each cell, 0 none
	table  []fmt5250 // the format table, in address order
	read   byte      // the read command waiting for an AID, 0 none
	fkMask uint32    // SOH: function keys F1 (bit 0) to F24 whose AID sends no data
	addr   int       // the write address
	ic     int       // Insert Cursor's address, -1 none
	mw     bool      // message waiting
}

func newHost5250(s *blockScreen, page *ebcdic.Page, tt string, send func([]byte) error) *host5250 {
	h := &host5250{s: s, page: page, tt: tt, wide: wide5250(tt), send: send, ic: -1}
	h.attrs = make([]byte, s.size())
	return h
}

// wide5250: the terminal type has the 27x132 alternate screen (its
// entry in term.Profiles).
func wide5250(tt string) bool {
	b := Display(tt)
	return b != nil && b.AltRows == 27 && b.AltCols == 132
}

// run5250 is the 5250 display.
func run5250(ctx context.Context, conn net.Conn, t Term, termType string, page *ebcdic.Page) error {
	s := newBlockScreen(24, 80, termType)
	tr := newTelnetRecords(conn, termType)
	h := newHost5250(s, page, termType, tr.sendRecord)
	h.user = t.User
	h.bell = func() { t.Output([]byte{7}) }
	tr.will = func(opt byte) bool { return opt == optNewEnviron }
	tr.sub = func(opt byte, data []byte) error {
		if opt == optNewEnviron && len(data) > 0 && data[0] == envSEND {
			return tr.sendSub(optNewEnviron, h.environ())
		}
		return nil
	}
	return runBlock(ctx, tr, newBlockTerm(t, s, page), h)
}

// NEW-ENVIRON (RFC 1572).
const (
	optNewEnviron = 39
	envIS         = 0
	envSEND       = 1
	envVAR        = 0
	envVALUE      = 1
	envESC        = 2
	envUSERVAR    = 3
)

// The RFC 2877 keyboard types and character sets of the code pages
// (CODEPAGE is the page's number; the euro pages 11xx are character
// set 695, the others 697).
var kbd5250 = map[string]string{
	"037": "USB", "1140": "USB", "1047": "USB", "273": "AGB", "1141": "AGB", "277": "DMB", "1142": "DMB",
	"278": "SSB", "1143": "SSB", "280": "ITB", "1144": "ITB", "284": "SPB", "1145": "SPB",
	"285": "UKB", "1146": "UKB", "297": "FAB", "1147": "FAB", "500": "MNB", "1148": "MNB",
	"871": "ICB", "1149": "ICB",
}

// environ is the IS answer to a SEND: USER when the terminal is signed
// in already, the keyboard type, code page and character set. Neither
// IBMRSEED nor IBMSUBSPW: no automatic sign-on, the host shows its
// sign-on display.
func (h *host5250) environ() []byte {
	b := []byte{envIS}
	add := func(kind byte, name, value string) {
		b = append(append(b, kind), name...)
		b = append(b, envVALUE)
		for _, x := range []byte(value) {
			if x <= envUSERVAR {
				b = append(b, envESC)
			}
			b = append(b, x)
		}
	}
	if h.user != "" {
		add(envVAR, "USER", strings.ToUpper(h.user))
	}
	if k, ok := kbd5250[h.page.Name]; ok {
		add(envUSERVAR, "KBDTYPE", k)
	}
	add(envUSERVAR, "CODEPAGE", strings.TrimLeft(h.page.Name, "0"))
	cs := "697"
	if strings.HasPrefix(h.page.Name, "11") {
		cs = "695"
	}
	add(envUSERVAR, "CHARSET", cs)
	return b
}

// rec5250 wraps data in a GDS header (RFC 1205 3).
func rec5250(op, flags byte, data []byte) []byte {
	b := make([]byte, 10, 10+len(data))
	binary.BigEndian.PutUint16(b, uint16(10+len(data)))
	binary.BigEndian.PutUint16(b[2:], gds5250)
	b[6] = 4
	b[7] = flags
	b[9] = op
	return append(b, data...)
}

// record implements blockHost.
func (h *host5250) record(rec []byte) error {
	s := h.s
	// What the operator typed sets the field's MDT, as the device does.
	if s.form != nil {
		for _, x := range s.form.Fields() {
			if f := h.field(x.Row*s.cols + x.Col); f != nil && x.Modified {
				f.mdt = true
			}
		}
	}
	s.cursor = s.cursorAddr()
	defer func() {
		if h.ic >= 0 {
			s.cursor, h.ic = h.ic, -1
		}
		h.rebuild()
		s.edit()
	}()
	if len(rec) >= 20 && rec[4] == 0x90 && rec[5] == 0x00 {
		// RFC 4777 10: a Startup Response Record; a code not starting
		// with I is a failure.
		if code := ebcdic.Decode(rec[16:20]); !strings.HasPrefix(code, "I") {
			s.msg = strings.ReplaceAll(oia.Startup, "{code}", code)
		}
		return nil
	}
	if len(rec) < 10 {
		return fmt.Errorf("5250 record of %d bytes", len(rec))
	}
	if n := int(binary.BigEndian.Uint16(rec)); n != len(rec) {
		return fmt.Errorf("5250 record length %d, %d received", n, len(rec))
	}
	if t := binary.BigEndian.Uint16(rec[2:]); t != gds5250 {
		return fmt.Errorf("5250 record type %04X", t)
	}
	vl := int(rec[6])
	if vl < 4 || 6+vl > len(rec) {
		return fmt.Errorf("5250 variable header length %d", vl)
	}
	op, data := rec[9], rec[6+vl:]
	switch op {
	case op5250Save:
		return h.send(rec5250(op5250Save, 0, h.saveData()))
	case op5250ReadImmed:
		return h.send(rec5250(op5250PutGet, 0, h.readData(0, cmdReadInputFields)))
	case op5250ReadScr:
		return h.send(rec5250(op5250PutGet, 0, h.screenImage()))
	case op5250Cancel:
		h.read = 0
		s.locked = true
		return h.send(rec5250(op5250Cancel, 0, nil))
	case op5250MsgOn, op5250MsgOff:
		h.setMW(op == op5250MsgOn)
		return nil
	}
	return h.commands(data)
}

func (h *host5250) setMW(on bool) {
	h.mw = on
	h.s.name = h.tt
	if on {
		h.s.name += "   MW"
	}
}

// field is the format table's field starting at a, or nil.
func (h *host5250) field(a int) *fmt5250 {
	for i := range h.table {
		if h.table[i].start == a {
			return &h.table[i]
		}
	}
	return nil
}

// clearUnit is Clear Unit (Alternate): the screen at a size, blank, no
// fields, the keyboard locked.
func (h *host5250) clearUnit(rows, cols int) {
	h.s.resize(rows, cols)
	h.attrs = make([]byte, rows*cols)
	h.table, h.read, h.addr, h.ic, h.fkMask = nil, 0, 0, -1, 0
	h.s.locked = true
	h.s.msg = ""
}

// commands runs a record's commands.
func (h *host5250) commands(d []byte) error {
	s := h.s
	for i := 0; i < len(d); {
		if d[i] != esc5250 || i+1 >= len(d) {
			return fmt.Errorf("5250: byte %02X where a command was expected", d[i])
		}
		cmd := d[i+1]
		i += 2
		need := func(n int) error {
			if i+n > len(d) {
				return fmt.Errorf("5250: command %02X cut short", cmd)
			}
			return nil
		}
		switch cmd {
		case cmdClearUnit:
			h.clearUnit(24, 80)
		case cmdClearUnitAlt:
			if err := need(1); err != nil {
				return err
			}
			i++
			if !h.wide {
				h.clearUnit(24, 80)
				return fmt.Errorf("5250: Clear Unit Alternate on a 24x80 terminal")
			}
			h.clearUnit(27, 132)
		case cmdClearFmtTable:
			h.table, h.read = nil, 0
			s.locked = true
		case cmdWriteToDisplay:
			if err := need(2); err != nil {
				return err
			}
			cc1, cc2 := d[i], d[i+1]
			i += 2
			h.cc1(cc1)
			n, err := h.orders(d[i:])
			i += n
			if err != nil {
				return err
			}
			h.cc2(cc2)
		case cmdWriteErrorWindow:
			if err := need(2); err != nil {
				return err
			}
			i += 2
			fallthrough
		case cmdWriteErrorCode:
			i += h.errorCode(d[i:])
		case cmdReadInputFields, cmdReadMDTFields, cmdReadMDTAlt:
			if err := need(2); err != nil {
				return err
			}
			h.cc1(d[i])
			h.cc2(d[i+1])
			i += 2
			h.read = cmd
			s.locked = false
		case cmdReadImmediate:
			if err := h.send(rec5250(op5250PutGet, 0, h.readData(0, cmdReadInputFields))); err != nil {
				return err
			}
		case cmdReadScreen:
			if err := h.send(rec5250(op5250PutGet, 0, h.screenImage())); err != nil {
				return err
			}
		case cmdSaveScreen:
			if err := h.send(rec5250(op5250PutGet, 0, h.saveData())); err != nil {
				return err
			}
		case cmdRestoreScreen:
			// What follows is the saved screen's commands.
		case cmdRoll:
			if err := need(3); err != nil {
				return err
			}
			i += 3 // not done: the rows stay
		case cmdWriteStructured:
			for i+2 <= len(d) && d[i] != esc5250 {
				n := int(binary.BigEndian.Uint16(d[i:]))
				if n < 2 || i+n > len(d) {
					return fmt.Errorf("5250: structured field length %d", n)
				}
				if err := h.structured(d[i : i+n]); err != nil {
					return err
				}
				i += n
			}
		default:
			return fmt.Errorf("5250: command %02X not known", cmd)
		}
	}
	return nil
}

// structured handles a Write Structured Field: 5250 Query (class D9,
// type 70) gets the query reply; the others are ignored.
func (h *host5250) structured(sf []byte) error {
	if len(sf) >= 4 && sf[2] == 0xD9 && sf[3] == 0x70 {
		return h.send(rec5250(op5250PutGet, 0, h.queryReply()))
	}
	return nil
}

// queryReply is the 5250 Query reply (SA21-9247, "Query reply"):
// cursor 0,0, AID 88, then the reply's 58 bytes: length, D9 70 80,
// controller hardware class, code level, 16 reserved bytes, 01 (a
// display), the device type and model in EBCDIC, keyboard 02, the
// serial number, 256 input fields; no further capability claimed.
func (h *host5250) queryReply() []byte {
	dev, model := "5555", "C01"
	if b := Display(h.tt); b != nil {
		if d, m, ok := strings.Cut(b.Model, "-"); ok {
			dev, model = d, m
		}
	}
	r := []byte{0x00, 0x00, aidQueryReply, 0x00, 0x3A, 0xD9, 0x70, 0x80, 0x06, 0x00, 0x01, 0x01, 0x00}
	r = append(r, make([]byte, 16)...)
	r = append(r, 0x01)
	r = append(r, ebcdic.Encode(pad(dev, 4))...)
	r = append(r, ebcdic.Encode(pad(model, 3))...)
	r = append(r, 0x02, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01, 0x00)
	return append(r, make([]byte, 3+0x3A-len(r))...)
}

// cc1 is a write's or read's first control character: anything but
// 000 in its top bits locks the keyboard, and resets MDTs or nulls
// fields.
func (h *host5250) cc1(b byte) {
	mode := b & 0xE0
	if mode == 0 {
		return
	}
	h.s.locked = true
	nonBypass := func(f *fmt5250) bool { return f.ffw&ffwBypass == 0 }
	all := func(*fmt5250) bool { return true }
	resetMDT := func(which func(*fmt5250) bool) {
		for i := range h.table {
			if which(&h.table[i]) {
				h.table[i].mdt = false
			}
		}
	}
	null := func(onlyMDT bool) {
		for i := range h.table {
			f := &h.table[i]
			if !nonBypass(f) || (onlyMDT && !f.mdt) {
				continue
			}
			for j := 0; j < f.n; j++ {
				h.s.cells[(f.start+j)%h.s.size()] = bcell{}
			}
		}
	}
	switch mode {
	case 0x40:
		resetMDT(nonBypass)
	case 0x60:
		resetMDT(all)
	case 0x80:
		null(true)
	case 0xA0:
		resetMDT(nonBypass)
		null(false)
	case 0xC0:
		null(true)
		resetMDT(nonBypass)
	case 0xE0:
		resetMDT(all)
		null(false)
	}
}

// cc2 is the second control character: unlock, alarm, message light.
func (h *host5250) cc2(b byte) {
	if b&0x08 != 0 {
		h.s.locked = false
	}
	if b&0x04 != 0 && h.bell != nil {
		h.bell()
	}
	if b&0x02 != 0 {
		h.setMW(false)
	}
	if b&0x01 != 0 {
		h.setMW(true)
	}
}

// at is the address of a row and column from 1.
func (h *host5250) at(row, col byte) (int, error) {
	r, c := int(row)-1, int(col)-1
	if r < 0 || c < 0 || r >= h.s.rows || c >= h.s.cols {
		return 0, fmt.Errorf("5250: address %d,%d outside %dx%d", row, col, h.s.rows, h.s.cols)
	}
	return r*h.s.cols + c, nil
}

// put writes a byte of data at the write address: an attribute (20 to
// 3F) or a character.
func (h *host5250) put(b byte) {
	a := h.addr
	if b >= 0x20 && b <= 0x3F {
		h.attrs[a] = b
		h.s.cells[a] = bcell{fa: true}
	} else {
		h.attrs[a] = 0
		h.s.cells[a] = bcell{r: h.char(b)}
	}
	h.addr = (a + 1) % h.s.size()
}

// char is the character of a data byte: 0 for a null, * for DUP.
func (h *host5250) char(b byte) rune {
	switch {
	case b == 0:
		return 0
	case b == 0x1C:
		return '*'
	case b < 0x40:
		return ' '
	}
	return h.page.Rune(b)
}

// orders runs Write To Display's orders and data up to the next
// command; it returns the bytes used.
func (h *host5250) orders(d []byte) (int, error) {
	s := h.s
	i := 0
	need := func(n int) error {
		if i+n > len(d) {
			return fmt.Errorf("5250: order %02X cut short", d[i])
		}
		return nil
	}
	for i < len(d) {
		b := d[i]
		switch b {
		case esc5250:
			return i, nil
		case ord5SOH:
			if err := need(2); err != nil {
				return i, err
			}
			n := int(d[i+1])
			if err := need(2 + n); err != nil {
				return i, err
			}
			hd := d[i+2 : i+2+n]
			// Flags, reserved, resequence, error row, F24..F1 mask.
			if len(hd) >= 7 {
				h.fkMask = uint32(hd[4])<<16 | uint32(hd[5])<<8 | uint32(hd[6])
			}
			h.table, h.read = nil, 0
			i += 2 + n
		case ord5RA:
			if err := need(4); err != nil {
				return i, err
			}
			to, err := h.at(d[i+1], d[i+2])
			if err != nil {
				return i, err
			}
			for {
				a := h.addr
				h.put(d[i+3])
				if a == to || h.addr == 0 {
					break
				}
			}
			i += 4
		case ord5EA:
			if err := need(4); err != nil {
				return i, err
			}
			to, err := h.at(d[i+1], d[i+2])
			if err != nil {
				return i, err
			}
			n := int(d[i+3]) // the length byte counts itself and the attribute types
			if n < 2 || n > 5 {
				return i, fmt.Errorf("5250: Erase to Address length %d", n)
			}
			if err := need(3 + n); err != nil {
				return i, err
			}
			for {
				a := h.addr
				h.put(0)
				if a == to || h.addr == 0 {
					break
				}
			}
			i += 3 + n
		case ord5TD:
			if err := need(3); err != nil {
				return i, err
			}
			n := int(binary.BigEndian.Uint16(d[i+1:]))
			if err := need(3 + n); err != nil {
				return i, err
			}
			for _, x := range d[i+3 : i+3+n] {
				h.attrs[h.addr] = 0
				s.cells[h.addr] = bcell{r: h.char(x)}
				h.addr = (h.addr + 1) % s.size()
			}
			i += 3 + n
		case ord5SBA, ord5IC, ord5MC:
			if err := need(3); err != nil {
				return i, err
			}
			a, err := h.at(d[i+1], d[i+2])
			if err != nil {
				return i, err
			}
			switch b {
			case ord5SBA:
				h.addr = a
			case ord5IC:
				h.ic = a
			case ord5MC:
				s.cursor = a
			}
			i += 3
		case ord5WEA:
			if err := need(3); err != nil {
				return i, err
			}
			i += 3 // extended attributes: not shown
		case ord5WDSF:
			if err := need(3); err != nil {
				return i, err
			}
			n := int(binary.BigEndian.Uint16(d[i+1:]))
			if n < 2 {
				return i, fmt.Errorf("5250: structured field length %d", n)
			}
			if err := need(1 + n); err != nil {
				return i, err
			}
			i += 1 + n // windows, selection fields, scroll bars: not drawn
		case ord5SF:
			n, err := h.startField(d[i+1:])
			if err != nil {
				return i, err
			}
			i += 1 + n
		default:
			h.put(b)
			i++
		}
	}
	return i, nil
}

// startField is Start of Field: an optional field format word (01 in
// its top bits: an input field), field control words (10 in their top
// bits), the attribute, the length. The attribute takes the cell at the
// write address, the field the cells after it.
func (h *host5250) startField(d []byte) (int, error) {
	j := 0
	var ffw uint16
	input := false
	if len(d) >= 2 && d[0]&0xC0 == 0x40 {
		ffw, input = binary.BigEndian.Uint16(d), true
		j = 2
	}
	var fcw []uint16
	for input && j+1 < len(d) && d[j]&0xC0 == 0x80 {
		fcw = append(fcw, binary.BigEndian.Uint16(d[j:]))
		j += 2
	}
	if j+3 > len(d) {
		return j, fmt.Errorf("5250: Start of Field cut short")
	}
	attr, n := d[j], int(binary.BigEndian.Uint16(d[j+1:]))
	j += 3
	if attr < 0x20 || attr > 0x3F {
		return j, fmt.Errorf("5250: field attribute %02X", attr)
	}
	at := h.addr
	h.put(attr)
	if !input || n <= 0 {
		return j, nil
	}
	f := fmt5250{attr: at, start: h.addr, n: min(n, h.s.size()), ffw: ffw, fcw: fcw, mdt: ffw&ffwMDT != 0}
	if old := h.field(f.start); old != nil {
		*old = f
	} else {
		h.table = append(h.table, f)
		sort.Slice(h.table, func(a, b int) bool { return h.table[a].start < h.table[b].start })
	}
	return j, nil
}

// errorCode is Write Error Code's data: its text goes on the
// information line.
func (h *host5250) errorCode(d []byte) int {
	var sb strings.Builder
	i := 0
	for i < len(d) && d[i] != esc5250 {
		switch b := d[i]; {
		case b == ord5IC || b == ord5SBA || b == ord5MC:
			if i+2 < len(d) && b == ord5IC {
				if a, err := h.at(d[i+1], d[i+2]); err == nil {
					h.ic = a
				}
			}
			i += 3
			continue
		case b >= 0x40:
			sb.WriteRune(h.page.Rune(b))
		case b >= 0x20:
			sb.WriteByte(' ')
		}
		i++
	}
	h.s.msg = strings.Join(strings.Fields(sb.String()), " ")
	return min(i, len(d))
}

// The 5250 display attributes (SA21-9247, colour displays): by
// (attribute-0x20)/2, the reverse image bit apart; 27, 2F, 37 and 3F
// are non-display.
var attr5250 = [16]struct {
	color uint8
	hl    uint8
}{
	{colGreen, 0}, {colWhite, 0}, {colGreen, hlUnderline}, {colWhite, hlUnderline},
	{colRed, 0}, {colRed, hlBlink}, {colRed, hlUnderline}, {colRed, hlUnderline | hlBlink},
	{colTurquoise, 0}, {colYellow, 0}, {colTurquoise, hlUnderline}, {colYellow, hlUnderline},
	{colPink, 0}, {colBlue, 0}, {colPink, hlUnderline}, {colBlue, hlUnderline},
}

// attrField is a field drawn with display attribute a.
func attrField(a byte) bfield {
	if a < 0x20 || a > 0x3F {
		a = 0x20
	}
	x := attr5250[(a-0x20)>>1]
	f := bfield{attr: -1, prot: true, color: x.color, hl: x.hl, bright: x.color == colWhite}
	if a&0x07 == 0x07 {
		f.hidden, f.hl = true, 0
	} else if a&0x01 != 0 {
		f.hl |= hlReverse
	}
	return f
}

// numericShift reports whether a field's shift takes digits only.
func numericShift(ffw uint16) bool {
	switch ffw & ffwShift {
	case shiftNumOnly, shiftDigits, shiftSigned:
		return true
	}
	return false
}

// rebuild makes the screen's fields from the attributes and the format
// table: the input fields, then runs of the other cells under one
// attribute (the attribute cells apart, drawn blank).
func (h *host5250) rebuild() {
	s := h.s
	size := s.size()
	if len(h.attrs) != size {
		h.attrs = make([]byte, size)
	}
	eff := make([]byte, size)
	cur := byte(0x20)
	for a := range size {
		if h.attrs[a] != 0 {
			cur = h.attrs[a]
		}
		eff[a] = cur
	}
	in := make([]bool, size)
	var fs []bfield
	for _, f := range h.table {
		a := eff[f.start%size]
		if f.attr >= 0 && f.attr < size && h.attrs[f.attr] != 0 {
			a = h.attrs[f.attr]
		}
		x := attrField(a)
		x.attr, x.start, x.len = f.attr, f.start%size, f.n
		x.prot = f.ffw&ffwBypass != 0
		x.numeric = numericShift(f.ffw)
		x.mdt = f.mdt
		fs = append(fs, x)
		for j := 0; j < f.n; j++ {
			in[(f.start+j)%size] = true
		}
	}
	for a := 0; a < size; {
		if in[a] || h.attrs[a] != 0 {
			a++
			continue
		}
		e, b := eff[a], a
		for b < size && !in[b] && h.attrs[b] == 0 && eff[b] == e {
			b++
		}
		if e != 0x20 {
			x := attrField(e)
			x.start, x.len = a, b-a
			if a > 0 && h.attrs[a-1] != 0 {
				x.attr = a - 1
			}
			fs = append(fs, x)
		}
		a = b
	}
	sort.SliceStable(fs, func(i, j int) bool { return fs[i].start < fs[j].start })
	s.fields = fs
}

// aid implements blockHost: the inbound record of a key.
func (h *host5250) aid(k form.Key) []byte {
	switch k {
	case form.Attn:
		return rec5250(op5250NoOp, flag5250ATN, nil)
	case form.SysReq:
		return rec5250(op5250NoOp, flag5250SRQ, nil)
	}
	code, ok := aid5250[k]
	if !ok {
		return nil
	}
	fields := !noData[k]
	if n := pfNumber(k); n > 0 && h.fkMask&(1<<(n-1)) != 0 {
		fields = false
	}
	read := h.read
	if read == 0 {
		read = cmdReadMDTFields
	}
	if !fields {
		read = 0
	}
	h.read = 0
	return rec5250(op5250PutGet, 0, h.readData(code, read))
}

// pfNumber is n for PFn, 0 for another key.
func pfNumber(k form.Key) int {
	var n int
	if _, err := fmt.Sscanf(string(k), "PF%d", &n); err != nil || n < 1 || n > 24 {
		return 0
	}
	return n
}

// readData is an inbound record's data: the cursor, the AID, then for
// Read MDT Fields an SBA and the text of each modified field, for Read
// Input Fields (when one is modified) every input field's text, its
// full length, in format table order.
func (h *host5250) readData(code, read byte) []byte {
	s := h.s
	a := s.cursorAddr()
	d := []byte{byte(a/s.cols + 1), byte(a%s.cols + 1), code}
	if read == 0 || s.form == nil {
		return d
	}
	mods := s.modified()
	switch read {
	case cmdReadInputFields:
		if len(mods) == 0 {
			return d
		}
		for _, x := range s.form.Fields() {
			v := h.fieldText(x.Row*s.cols+x.Col, x.Value())
			b := h.page.Encode(v)
			d = append(d, b...)
			d = append(d, make([]byte, max(x.Len-len(b), 0))...)
		}
	default:
		for _, m := range mods {
			d = append(d, ord5SBA, byte(m.start/s.cols+1), byte(m.start%s.cols+1))
			d = append(d, h.page.Encode(h.fieldText(m.start, m.text))...)
		}
	}
	return d
}

// fieldText is a field's text as sent: upper case for a monocase field,
// right adjusted for a right-adjust field.
func (h *host5250) fieldText(start int, v string) string {
	f := h.field(start)
	if f == nil {
		return v
	}
	if f.ffw&ffwMonocase != 0 {
		v = strings.Map(unicode.ToUpper, v)
	}
	switch f.ffw & ffwAdjust {
	case adjustZero, adjustBlank:
		fill := " "
		if f.ffw&ffwAdjust == adjustZero {
			fill = "0"
		}
		v = strings.TrimRight(v, " ")
		if n := f.n - len([]rune(v)); n > 0 {
			v = strings.Repeat(fill, n) + v
		}
	}
	return v
}

// cellByte is a cell as the 5250 holds it.
func (h *host5250) cellByte(a int) byte {
	if h.attrs[a] != 0 {
		return h.attrs[a]
	}
	c := h.s.cells[a]
	if c.r == 0 {
		return 0
	}
	if b, ok := h.page.Byte(c.r); ok {
		return b
	}
	return h.page.Encode("?")[0]
}

// screenImage is Read Screen's answer: every cell's byte.
func (h *host5250) screenImage() []byte {
	out := make([]byte, h.s.size())
	for a := range out {
		out[a] = h.cellByte(a)
	}
	return out
}

// saveData is the answer to Save Screen: the commands that restore the
// screen, which the host sends back in a Restore Screen record.
func (h *host5250) saveData() []byte {
	s := h.s
	d := []byte{esc5250, cmdRestoreScreen}
	if s.rows == 27 {
		d = append(d, esc5250, cmdClearUnitAlt, 0x00)
	} else {
		d = append(d, esc5250, cmdClearUnit)
	}
	cc2 := byte(0)
	if !s.locked && h.read == 0 {
		cc2 = 0x08
	}
	d = append(d, esc5250, cmdWriteToDisplay, 0x00, cc2, ord5SBA, 1, 1)
	for a := 0; a < s.size(); a++ {
		if f := h.field(a + 1); f != nil && f.attr == a && h.attrs[a] != 0 {
			ffw := f.ffw &^ ffwMDT
			if f.mdt {
				ffw |= ffwMDT
			}
			d = append(d, ord5SF, byte(ffw>>8), byte(ffw))
			for _, w := range f.fcw {
				d = append(d, byte(w>>8), byte(w))
			}
			d = append(d, h.attrs[a], byte(f.n>>8), byte(f.n))
			continue
		}
		b := h.cellByte(a)
		if b == esc5250 || (b > 0 && b < 0x20) {
			b = 0x40
		}
		d = append(d, b)
	}
	c := s.cursorAddr()
	d = append(d, ord5IC, byte(c/s.cols+1), byte(c%s.cols+1))
	if h.read != 0 {
		d = append(d, esc5250, h.read, 0x00, 0x00)
	}
	return d
}
