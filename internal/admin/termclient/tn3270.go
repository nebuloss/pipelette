package termclient

import (
	"context"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/nebuloss/pipelette/internal/form"
	"github.com/nebuloss/pipelette/internal/ibm/ebcdic"
)

// The IBM 3270 display (GA23-0059, "3270 Data Stream Programmer's
// Reference"), over TN3270 (RFC 1576: the terminal type, BINARY and
// EOR) or TN3270E (RFC 2355: device type, no functions, the five-byte
// header). The host's records are applied to the block screen
// (block.go): Write, Erase/Write (Alternate), Erase All Unprotected,
// the read commands and Write Structured Field, in their SNA and local
// codes; the orders SF, SFE, SBA, SA, MF, IC, PT, RA, EUA and GE. An AID
// key sends the Read Modified answer: the AID, the cursor and every
// field whose modified data tag is on; CLEAR and the PA keys send the
// AID alone (a short read), CLEAR blanking the screen first. Read
// Partition Query is answered with Query Replies: Summary, Usable Area,
// Color (3279 and DYNAMIC), Highlighting, Reply Modes, Implicit
// Partition.

// Commands, by what they do.
type cmd3270 int

const (
	cWrite cmd3270 = iota + 1
	cEraseWrite
	cEraseWriteAlt
	cEraseAllUnprotected
	cReadBuffer
	cReadModified
	cReadModifiedAll
	cWSF
)

// commands3270 are the command codes: the local (channel) ones TN3270
// uses, and the SNA ones.
var commands3270 = map[byte]cmd3270{
	0xF1: cWrite, 0x01: cWrite,
	0xF5: cEraseWrite, 0x05: cEraseWrite,
	0x7E: cEraseWriteAlt, 0x0D: cEraseWriteAlt,
	0x6F: cEraseAllUnprotected, 0x0F: cEraseAllUnprotected,
	0xF2: cReadBuffer, 0x02: cReadBuffer,
	0xF6: cReadModified, 0x06: cReadModified,
	0x6E: cReadModifiedAll, 0x0E: cReadModifiedAll,
	0xF3: cWSF, 0x11: cWSF,
}

// Orders.
const (
	ordPT  = 0x05
	ordGE  = 0x08
	ordSBA = 0x11
	ordEUA = 0x12
	ordIC  = 0x13
	ordSF  = 0x1D
	ordSA  = 0x28
	ordSFE = 0x29
	ordMF  = 0x2C
	ordRA  = 0x3C
)

// WCC bits.
const (
	wccAlarm    = 0x04
	wccRestore  = 0x02
	wccResetMDT = 0x01
)

// Field attribute bits.
const (
	faProtect   = 0x20
	faNumeric   = 0x10
	faIntensity = 0x0C // 00 normal, 04 normal, 08 intensified, 0C non-display
	faMDT       = 0x01
)

// Extended attribute types.
const (
	xaAll       = 0x00 // SA: every character attribute back to the default
	xaHighlight = 0x41
	xaColor     = 0x42
	xaField     = 0xC0
)

// AIDs.
const (
	aidNone  = 0x60
	aidQuery = 0x88
)

var aids3270 = func() map[form.Key]byte {
	m := map[form.Key]byte{form.Enter: 0x7D, form.Clear: 0x6D, form.PA1: 0x6C, form.PA2: 0x6E, form.PA3: 0x6B, form.SysReq: 0xF0}
	pf := []byte{0xF1, 0xF2, 0xF3, 0xF4, 0xF5, 0xF6, 0xF7, 0xF8, 0xF9, 0x7A, 0x7B, 0x7C,
		0xC1, 0xC2, 0xC3, 0xC4, 0xC5, 0xC6, 0xC7, 0xC8, 0xC9, 0x4A, 0x4B, 0x4C}
	for i, b := range pf {
		m[form.PF(i+1)] = b
	}
	return m
}()

// shortRead: the AIDs a Read Modified answers with the AID alone.
func shortRead(aid byte) bool {
	switch aid {
	case 0x6D, 0x6C, 0x6E, 0x6B, 0xF0:
		return true
	}
	return false
}

// code6 is the graphic that carries six bits in an address, a WCC or a
// field attribute (GA23-0059, "Addressing").
var code6 = [64]byte{
	0x40, 0xC1, 0xC2, 0xC3, 0xC4, 0xC5, 0xC6, 0xC7, 0xC8, 0xC9, 0x4A, 0x4B, 0x4C, 0x4D, 0x4E, 0x4F,
	0x50, 0xD1, 0xD2, 0xD3, 0xD4, 0xD5, 0xD6, 0xD7, 0xD8, 0xD9, 0x5A, 0x5B, 0x5C, 0x5D, 0x5E, 0x5F,
	0x60, 0x61, 0xE2, 0xE3, 0xE4, 0xE5, 0xE6, 0xE7, 0xE8, 0xE9, 0x6A, 0x6B, 0x6C, 0x6D, 0x6E, 0x6F,
	0xF0, 0xF1, 0xF2, 0xF3, 0xF4, 0xF5, 0xF6, 0xF7, 0xF8, 0xF9, 0x7A, 0x7B, 0x7C, 0x7D, 0x7E, 0x7F,
}

// decodeAddr3270 reads a 12-bit address (two graphics) or a 14-bit one
// (the first byte's top bits 00).
func decodeAddr3270(b0, b1 byte) int {
	if b0&0xC0 == 0 {
		return int(b0&0x3F)<<8 | int(b1)
	}
	return int(b0&0x3F)<<6 | int(b1&0x3F)
}

// encodeAddr3270 writes an address: 12-bit while the buffer allows it.
func encodeAddr3270(a, size int) []byte {
	if size <= 4096 {
		return []byte{code6[(a>>6)&0x3F], code6[a&0x3F]}
	}
	return []byte{byte(a>>8) & 0x3F, byte(a)}
}

// The screens of the 3278/3279 models: the alternate size; the default
// is 24x80 for all.
var models3270 = []struct {
	n          byte
	rows, cols int
}{{'2', 24, 80}, {'3', 32, 80}, {'4', 43, 80}, {'5', 27, 132}}

// sizes3270 is a terminal type's default and alternate sizes. A
// DYNAMIC terminal takes the largest model that fits the browser's
// terminal.
func sizes3270(termType string, z Size) (def, alt [2]int) {
	def, alt = [2]int{24, 80}, [2]int{24, 80}
	t := strings.TrimSuffix(termType, "-E")
	if t == "IBM-DYNAMIC" {
		for _, m := range models3270 {
			if m.rows <= z.Rows && m.cols <= z.Cols && m.rows*m.cols > alt[0]*alt[1] {
				alt = [2]int{m.rows, m.cols}
			}
		}
		return def, alt
	}
	for _, m := range models3270 {
		if t[len(t)-1] == m.n {
			alt = [2]int{m.rows, m.cols}
		}
	}
	return def, alt
}

// fattr is a field attribute as the host set it.
type fattr struct {
	fa        byte  // the basic attribute's six bits
	color, hl uint8 // extended (SFE, MF)
}

// TN3270E (RFC 2355 section 8).
const (
	optTN3270E = 40

	eDeviceType = 2
	eFunctions  = 3
	eIs         = 4
	eReject     = 6
	eRequest    = 7
	eSend       = 8
	eConnect    = 1

	dt3270Data = 0x00
)

// host3270 is the display: the block screen and the host's data stream.
type host3270 struct {
	s        *blockScreen
	page     *ebcdic.Page
	termType string
	def, alt [2]int
	color    bool // a 3279 (or DYNAMIC): the Color query reply
	out      func([]byte) error
	// sendRec sends a record (the telnet client's).
	sendRec func([]byte) error

	attrs    []fattr // by address, meaningful where the cell is a field attribute
	lastAID  byte    // the last AID sent
	unfmtMDT bool    // an unformatted screen was typed in

	// TN3270E, set by the telnet reader.
	tr      *telnetRecords
	eMode   atomic.Bool
	refused atomic.Bool
	luMu    sync.Mutex
	lu      string
	seq     uint16
}

func new3270(t Term, termType string, page *ebcdic.Page) *host3270 {
	h := &host3270{page: page, termType: termType, out: t.Output, lastAID: aidNone}
	h.def, h.alt = sizes3270(termType, t.Size)
	h.color = strings.HasPrefix(termType, "IBM-3279") || termType == "IBM-DYNAMIC"
	h.s = newBlockScreen(h.def[0], h.def[1], termType)
	h.attrs = make([]fattr, h.s.size())
	return h
}

// run3270 is the 3270 display.
func run3270(ctx context.Context, conn net.Conn, t Term, termType string, page *ebcdic.Page) error {
	h := new3270(t, termType, page)
	tr := newTelnetRecords(conn, termType)
	tr.will = func(opt byte) bool { return opt == optTN3270E && !h.refused.Load() }
	tr.sub = h.sub
	h.tr = tr
	h.sendRec = tr.sendRecord
	return runBlock(ctx, tr, newBlockTerm(t, h.s, page), h)
}

// sub answers TN3270E's negotiation: the terminal type as the device
// type, no functions. A rejected device type turns TN3270E off: the
// host goes on in classic TN3270.
func (h *host3270) sub(opt byte, d []byte) error {
	if opt != optTN3270E || len(d) < 2 {
		return nil
	}
	switch {
	case d[0] == eSend && d[1] == eDeviceType:
		return h.tr.sendSub(optTN3270E, append([]byte{eDeviceType, eRequest}, h.termType...))
	case d[0] == eDeviceType && d[1] == eIs:
		rest := d[2:]
		if i := strings.IndexByte(string(rest), eConnect); i >= 0 {
			h.luMu.Lock()
			h.lu = string(rest[i+1:])
			h.luMu.Unlock()
		}
		return h.tr.sendSub(optTN3270E, []byte{eFunctions, eRequest})
	case d[0] == eDeviceType && d[1] == eReject:
		h.refused.Store(true)
		h.tr.mu.Lock()
		h.tr.us[optTN3270E] = false
		h.tr.mu.Unlock()
		return h.tr.write([]byte{tIAC, tWONT, optTN3270E})
	case d[0] == eFunctions && d[1] == eRequest:
		// A counter-proposal: none was asked, so none is taken.
		h.eMode.Store(true)
		return h.tr.sendSub(optTN3270E, []byte{eFunctions, eIs})
	case d[0] == eFunctions && d[1] == eIs:
		h.eMode.Store(true)
	}
	return nil
}

// frame adds the TN3270E header (3270-DATA) when it is on.
func (h *host3270) frame(rec []byte) []byte {
	if !h.eMode.Load() {
		return rec
	}
	out := append([]byte{dt3270Data, 0, 0, byte(h.seq >> 8), byte(h.seq)}, rec...)
	h.seq++
	return out
}

func (h *host3270) send(rec []byte) error { return h.sendRec(h.frame(rec)) }

// record applies one host record.
func (h *host3270) record(rec []byte) error {
	if h.eMode.Load() {
		// RFC 2355: 3270-DATA is the screen's; the other data types
		// (responses, NVT, SSCP-LU) carry nothing for it.
		if len(rec) < 5 || rec[0] != dt3270Data {
			return nil
		}
		rec = rec[5:]
		h.luMu.Lock()
		if h.lu != "" {
			h.s.name = h.termType + " " + h.lu
		}
		h.luMu.Unlock()
	}
	if len(rec) == 0 {
		return nil
	}
	h.sync()
	err := h.command(rec[0], rec[1:])
	switch commands3270[rec[0]] {
	case cReadBuffer, cReadModified, cReadModifiedAll:
		// The screen is as it was: editing goes on.
	default:
		h.rebuild()
		h.s.edit()
	}
	return err
}

// sync takes in what the operator did: the cursor, and the modified
// data tag of every field typed in (the 3270 sets it as soon as a
// field changes).
func (h *host3270) sync() {
	s := h.s
	s.cursor = s.cursorAddr()
	if s.form == nil {
		return
	}
	for _, x := range s.form.Fields() {
		if !x.Modified {
			continue
		}
		a := (x.Row*s.cols + x.Col - 1 + s.size()) % s.size()
		if s.cells[a].fa {
			h.attrs[a].fa |= faMDT
		} else {
			h.unfmtMDT = true
		}
	}
}

func (h *host3270) command(code byte, data []byte) error {
	c, ok := commands3270[code]
	if !ok {
		return fmt.Errorf("3270: unknown command %02X", code)
	}
	switch c {
	case cWrite, cEraseWrite, cEraseWriteAlt:
		return h.write(c, data)
	case cEraseAllUnprotected:
		h.eraseUnprotected()
	case cReadBuffer:
		return h.send(h.readBuffer())
	case cReadModified:
		return h.send(h.readModified(h.lastAID, false))
	case cReadModifiedAll:
		return h.send(h.readModified(h.lastAID, true))
	case cWSF:
		return h.wsf(data)
	}
	return nil
}

// erase blanks the buffer at a size (Erase/Write, CLEAR, Erase/Reset).
func (h *host3270) erase(z [2]int) {
	h.s.resize(z[0], z[1])
	h.attrs = make([]fattr, h.s.size())
	h.unfmtMDT = false
}

// write runs a Write, Erase/Write or Erase/Write Alternate: the WCC,
// then orders and characters.
func (h *host3270) write(c cmd3270, data []byte) error {
	s := h.s
	switch c {
	case cEraseWrite:
		h.erase(h.def)
	case cEraseWriteAlt:
		h.erase(h.alt)
	}
	if len(data) == 0 {
		return nil
	}
	wcc := data[0]
	data = data[1:]
	if wcc&wccResetMDT != 0 {
		for i := range h.attrs {
			h.attrs[i].fa &^= faMDT
		}
		h.unfmtMDT = false
	}
	size := s.size()
	ba := s.cursor
	if c != cWrite {
		ba = 0
	}
	var color, hl uint8 // the SA order's, for the characters that follow
	graphic := false    // the last thing written was a character (for PT)
	put := func(b byte) {
		cell := &s.cells[ba]
		*cell = bcell{color: color, hl: hl}
		if b != 0 {
			cell.r = h.page.Rune(b)
		}
		ba = (ba + 1) % size
	}
	short := fmt.Errorf("3270: order cut short")
	var err error
	i := 0
	for i < len(data) && err == nil {
		b := data[i]
		switch b {
		case ordSF:
			if i+1 >= len(data) {
				return short
			}
			h.setField(ba, fattr{fa: data[i+1] & 0x3F})
			ba = (ba + 1) % size
			i += 2
		case ordSFE, ordMF:
			if i+1 >= len(data) {
				return short
			}
			n := int(data[i+1])
			if i+2+2*n > len(data) {
				return short
			}
			pairs := data[i+2 : i+2+2*n]
			i += 2 + 2*n
			if b == ordSFE {
				var f fattr
				applyPairs(&f, pairs)
				h.setField(ba, f)
				ba = (ba + 1) % size
			} else if s.cells[ba].fa {
				applyPairs(&h.attrs[ba], pairs)
				ba = (ba + 1) % size
			}
		case ordSBA:
			if i+2 >= len(data) {
				return short
			}
			a := decodeAddr3270(data[i+1], data[i+2])
			if a >= size {
				err = fmt.Errorf("3270: address %d outside the %dx%d screen", a, s.rows, s.cols)
				break
			}
			ba = a
			i += 3
		case ordSA:
			if i+2 >= len(data) {
				return short
			}
			switch data[i+1] {
			case xaAll:
				color, hl = 0, 0
			case xaColor:
				color = color3270(data[i+2])
			case xaHighlight:
				hl = highlight3270(data[i+2])
			}
			i += 3
		case ordIC:
			s.cursor = ba
			i++
		case ordPT:
			ba = h.programTab(ba, graphic)
			i++
		case ordRA, ordEUA:
			if i+2 >= len(data) {
				return short
			}
			to := decodeAddr3270(data[i+1], data[i+2])
			if to >= size {
				err = fmt.Errorf("3270: address %d outside the %dx%d screen", to, s.rows, s.cols)
				break
			}
			i += 3
			if b == ordEUA {
				h.eraseUnprotectedTo(ba, to)
				ba = to
				break
			}
			if i < len(data) && data[i] == ordGE {
				i++
			}
			if i >= len(data) {
				return short
			}
			ch := data[i]
			i++
			for first := true; first || ba != to; first = false {
				put(ch)
			}
		case ordGE:
			// A character of the alternate set (APL, line drawing):
			// shown as the code page's.
			if i+1 >= len(data) {
				return short
			}
			put(data[i+1])
			i += 2
		default:
			put(b)
			i++
		}
		graphic = b != ordSF && b != ordSFE && b != ordMF && b != ordSBA && b != ordSA && b != ordIC && b != ordPT &&
			b != ordRA && b != ordEUA
	}
	if err != nil {
		return err
	}
	if wcc&wccRestore != 0 {
		s.locked = false
		h.lastAID = aidNone
	}
	if wcc&wccAlarm != 0 && h.out != nil {
		return h.out([]byte("\a"))
	}
	return nil
}

func (h *host3270) setField(a int, f fattr) {
	h.s.cells[a] = bcell{fa: true}
	h.attrs[a] = f
}

// applyPairs sets attribute (type, value) pairs on a field attribute.
func applyPairs(f *fattr, pairs []byte) {
	for j := 0; j+1 < len(pairs); j += 2 {
		v := pairs[j+1]
		switch pairs[j] {
		case xaField:
			f.fa = v & 0x3F
		case xaColor:
			f.color = color3270(v)
		case xaHighlight:
			f.hl = highlight3270(v)
		}
	}
}

// color3270 maps a colour identification to block.go's (F1 blue to F7
// white; F0, neutral, is white on a display).
func color3270(v byte) uint8 {
	switch {
	case v >= 0xF1 && v <= 0xF7:
		return v - 0xF0
	case v == 0xF0:
		return colWhite
	}
	return colDefault
}

func highlight3270(v byte) uint8 {
	switch v {
	case 0xF1:
		return hlBlink
	case 0xF2:
		return hlReverse
	case 0xF4:
		return hlUnderline
	}
	return 0
}

// faOf is the field attribute governing address a; ok false on an
// unformatted screen.
func (h *host3270) faOf(a int) (fattr, bool) {
	s := h.s
	for i := 0; i < s.size(); i++ {
		p := (a - i + s.size()) % s.size()
		if s.cells[p].fa {
			return h.attrs[p], true
		}
	}
	return fattr{}, false
}

// programTab is the PT order: nulls to the end of the field after
// characters, then the first position of the next unprotected field
// (address 0 when there is none before the buffer's end).
func (h *host3270) programTab(ba int, graphic bool) int {
	s := h.s
	if graphic {
		for a := ba; a < s.size() && !s.cells[a].fa; a++ {
			s.cells[a] = bcell{}
		}
	}
	for a := ba; a < s.size(); a++ {
		if s.cells[a].fa && h.attrs[a].fa&faProtect == 0 {
			next := a + 1
			if next >= s.size() {
				return 0
			}
			if !s.cells[next].fa {
				return next
			}
		}
	}
	return 0
}

// eraseUnprotectedTo is the EUA order: nulls in the unprotected
// positions from ba up to to (the whole buffer when they are equal).
func (h *host3270) eraseUnprotectedTo(ba, to int) {
	s := h.s
	for a, first := ba, true; first || a != to; a, first = (a+1)%s.size(), false {
		if s.cells[a].fa {
			continue
		}
		if f, ok := h.faOf(a); !ok || f.fa&faProtect == 0 {
			s.cells[a] = bcell{}
		}
	}
}

// eraseUnprotected is the Erase All Unprotected command: unprotected
// fields nulled, their MDT off, the cursor in the first one, the
// keyboard restored.
func (h *host3270) eraseUnprotected() {
	s := h.s
	h.eraseUnprotectedTo(0, 0)
	h.unfmtMDT = false
	s.cursor = -1
	for a := 0; a < s.size(); a++ {
		if s.cells[a].fa && h.attrs[a].fa&faProtect == 0 {
			h.attrs[a].fa &^= faMDT
			if next := (a + 1) % s.size(); s.cursor < 0 && !s.cells[next].fa {
				s.cursor = next
			}
		}
	}
	if s.cursor < 0 {
		s.cursor = 0
	}
	s.locked = false
	h.lastAID = aidNone
}

// rebuild makes the screen's fields from the field attributes; an
// unformatted screen is one unprotected field without an attribute.
func (h *host3270) rebuild() {
	s := h.s
	size := s.size()
	s.fields = s.fields[:0]
	first := -1
	for a := 0; a < size; a++ {
		if s.cells[a].fa {
			first = a
			break
		}
	}
	if first < 0 {
		s.fields = append(s.fields, bfield{attr: -1, start: 0, len: size, mdt: h.unfmtMDT})
		return
	}
	for a := first; ; {
		next := (a + 1) % size
		for !s.cells[next].fa {
			next = (next + 1) % size
		}
		f := h.attrs[a]
		n := (next - a - 1 + size) % size
		if next == a {
			n = size - 1
		}
		s.fields = append(s.fields, bfield{attr: a, start: (a + 1) % size, len: n,
			prot: f.fa&faProtect != 0, numeric: f.fa&faNumeric != 0,
			hidden: f.fa&faIntensity == 0x0C, bright: f.fa&faIntensity == 0x08,
			mdt: f.fa&faMDT != 0, color: f.color, hl: f.hl})
		if next <= a {
			break
		}
		a = next
	}
}

// enc is a character in the host's code page ('?' when it lacks it).
func (h *host3270) enc(r rune) byte {
	if b, ok := h.page.Byte(r); ok {
		return b
	}
	b, _ := h.page.Byte('?')
	return b
}

// readModified is the answer to Read Modified (or an AID key): the
// AID, the cursor, then SBA and the data of every modified field,
// nulls left out. A short read is the AID alone; all (Read Modified
// All) sends the fields after any AID.
func (h *host3270) readModified(aid byte, all bool) []byte {
	s := h.s
	out := []byte{aid}
	if shortRead(aid) && !all {
		return out
	}
	out = append(out, encodeAddr3270(s.cursorAddr(), s.size())...)
	for _, f := range s.fields {
		if f.attr >= 0 && h.attrs[f.attr].fa&faMDT == 0 {
			continue
		}
		if f.attr >= 0 {
			out = append(append(out, ordSBA), encodeAddr3270(f.start, s.size())...)
		}
		for j := 0; j < f.len; j++ {
			if r := s.cells[(f.start+j)%s.size()].r; r != 0 {
				out = append(out, h.enc(r))
			}
		}
	}
	return out
}

// readBuffer is the answer to Read Buffer: the AID, the cursor, every
// position (field attributes as SF orders, nulls as nulls).
func (h *host3270) readBuffer() []byte {
	s := h.s
	out := append([]byte{h.lastAID}, encodeAddr3270(s.cursorAddr(), s.size())...)
	for a, c := range s.cells {
		switch {
		case c.fa:
			out = append(out, ordSF, code6[h.attrs[a].fa&0x3F])
		case c.r == 0:
			out = append(out, 0)
		default:
			out = append(out, h.enc(c.r))
		}
	}
	return out
}

// aid is the record a key sends.
func (h *host3270) aid(k form.Key) []byte {
	code, ok := aids3270[k]
	if !ok {
		return nil
	}
	h.sync()
	h.lastAID = code
	if k == form.Clear {
		// CLEAR blanks the screen, at its default size.
		h.erase(h.def)
		h.rebuild()
		h.s.edit()
	}
	return h.frame(h.readModified(code, false))
}

// Write Structured Field: the structured fields a display acts on.
func (h *host3270) wsf(d []byte) error {
	for len(d) > 0 {
		if len(d) < 3 {
			return fmt.Errorf("3270: short structured field")
		}
		n := int(d[0])<<8 | int(d[1])
		if n == 0 {
			n = len(d)
		}
		if n < 3 || n > len(d) {
			return fmt.Errorf("3270: structured field length %d", n)
		}
		sf := d[2:n]
		d = d[n:]
		switch sf[0] {
		case 0x01: // Read Partition
			if len(sf) < 3 {
				continue
			}
			pid, typ := sf[1], sf[2]
			if pid == 0xFF {
				switch typ {
				case 0x02: // Query
					if err := h.send(h.queryReplies(nil)); err != nil {
						return err
					}
				case 0x03: // Query List: a list (00) or everything
					var list []byte
					if len(sf) > 3 && sf[3] == 0x00 {
						list = append([]byte{}, sf[4:]...)
					}
					if err := h.send(h.queryReplies(list)); err != nil {
						return err
					}
				}
				continue
			}
			var rec []byte
			switch typ {
			case 0xF2:
				rec = h.readBuffer()
			case 0xF6:
				rec = h.readModified(h.lastAID, false)
			case 0x6E:
				rec = h.readModified(h.lastAID, true)
			}
			if rec != nil {
				if err := h.send(rec); err != nil {
					return err
				}
			}
		case 0x03: // Erase/Reset: the default size, or the alternate
			if len(sf) >= 2 && sf[1]&0x80 != 0 {
				h.erase(h.alt)
			} else {
				h.erase(h.def)
			}
		case 0x40: // Outbound 3270DS: partition, command, its data
			if len(sf) < 3 {
				continue
			}
			if c, ok := commands3270[sf[2]]; ok && c != cWSF {
				if c == cWrite || c == cEraseWrite || c == cEraseWriteAlt {
					if err := h.write(c, sf[3:]); err != nil {
						return err
					}
				} else if err := h.command(sf[2], sf[3:]); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// queryReplies is the inbound Query Reply record: every reply, or those
// of list (and the Summary).
func (h *host3270) queryReplies(list []byte) []byte {
	codes := []byte{0x80, 0x81}
	if h.color {
		codes = append(codes, 0x86)
	}
	codes = append(codes, 0x87, 0x88, 0xA6)
	out := []byte{aidQuery}
	add := func(code byte, data ...byte) {
		if list != nil && code != 0x80 && !slices.Contains(list, code) {
			return
		}
		n := 4 + len(data)
		out = append(out, byte(n>>8), byte(n), 0x81, code)
		out = append(out, data...)
	}
	u16 := func(v int) []byte { return []byte{byte(v >> 8), byte(v)} }
	add(0x80, codes...)
	// Usable Area: 12/14-bit addressing, the largest size, millimetres,
	// a 9x12 cell, the buffer size.
	ua := []byte{0x01, 0x00}
	ua = append(ua, u16(h.alt[1])...)
	ua = append(ua, u16(h.alt[0])...)
	ua = append(ua, 0x01, 0x00, 0x0A, 0x02, 0xE5, 0x00, 0x02, 0x00, 0x6F, 0x09, 0x0C)
	ua = append(ua, u16(h.alt[0]*h.alt[1])...)
	add(0x81, ua...)
	if h.color {
		// Eight pairs: the default is green, F1 to F7 themselves.
		c := []byte{0x00, 8, 0x00, 0xF4}
		for v := byte(0xF1); v <= 0xF7; v++ {
			c = append(c, v, v)
		}
		add(0x86, c...)
	}
	add(0x87, 4, 0x00, 0xF0, 0xF1, 0xF1, 0xF2, 0xF2, 0xF4, 0xF4)
	add(0x88, 0x00, 0x01, 0x02)
	ip := []byte{0x00, 0x00, 0x0B, 0x01, 0x00}
	ip = append(ip, u16(h.def[1])...)
	ip = append(ip, u16(h.def[0])...)
	ip = append(ip, u16(h.alt[1])...)
	ip = append(ip, u16(h.alt[0])...)
	add(0xA6, ip...)
	return out
}
