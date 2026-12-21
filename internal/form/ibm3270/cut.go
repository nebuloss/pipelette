package ibm3270

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// IND$FILE in CUT mode, the older transfer carried through the screen
// buffer, for terminals without DFT. Every frame is an Erase/Write of
// the 24x80 screen, recognised by a protected, skip, non-display field
// attribute at the last address; the terminal answers each frame with a
// key. The frame layout, the 6-bit numbers and the four translation
// quadrants are those x3270's emulator side reads (ft_cut.c,
// ft_cut_ds.h), checked against its traces of a VM/CMS host; IBM
// publishes none of it.
//
// Frames, by the byte at address 0:
//
//	'C' control:      seq, status (2), message text from 4
//	'B' data request: an input field from 2: the terminal fills data
//	                  code, seq, checksum, length (2), data from 7
//	'A' data:         seq, checksum, length (2), data from 5
//	'<' retransmit:   a data request whose answer must come again
//
// The terminal answers ENTER (accepted), PF1 (send that again), PF2
// (abort: 'C', seq and a reason in the response area first); CLEAR and
// PA2 (resynchronise) are taken as PF1.

// The 24x80 frame layout.
const (
	cutSize    = 1920
	cutMarker  = cutSize - 1   // the skip field attribute
	cutResp    = cutMarker - 5 // the response area's field attribute
	cutDataMax = cutResp - 5   // data in an 'A' frame: addresses 5 to 1913
	cutReqAddr = 2             // where a data request's answer starts
	cutMsgLen  = 96            // the message area of a control frame (80 shown)
)

// Frame types and control codes.
const (
	frControl    = 0xC3 // 'C'
	frRequest    = 0xC2 // 'B'
	frData       = 0xC1 // 'A'
	frRetransmit = 0x4C // '<'

	ccStart     = 0x8181 // the host took the IND$FILE command
	ccComplete  = 0x8189
	ccAbortFile = 0x8194 // file error
	ccAbortXmit = 0x8198 // transmission error
)

// The AIDs a terminal answers frames with (besides ENTER, CLEAR, PA2).
const (
	aidPF1 byte = 0xF1
	aidPF2 byte = 0xF2
)

// cutEOF is the data of the last frame, in both directions: '*' 'z',
// which no translation produces ('z' means nothing in the '*' quadrant).
var cutEOF = []byte{0x5C, 0xA9}

// cutTimeout bounds each wait for the terminal; a test shortens it.
var cutTimeout = dftTimeout

// cutTries is how many times one frame is sent before giving up.
const cutTries = 5

// errCanceled: the terminal pressed PF2.
var errCanceled = errors.New("the emulator canceled the transfer")

// Small numbers (sequence, checksum, length halves) are one character:
// the value indexes this alphabet, written in EBCDIC.
var sixChars = Encode("abcdefghijklmnopqrstuvwxyz&-.,:+ABCDEFGHIJKLMNOPQRSTUVWXYZ012345")

var sixValue [256]int8

// cutSix writes v's low 6 bits as a character.
func cutSix(v int) byte { return sixChars[v&0x3F] }

// cutUnsix reads a character back; false if it is not one.
func cutUnsix(c byte) (int, bool) { v := sixValue[c]; return int(v), v >= 0 }

// cutSum is the checksum of a frame's data as it is on the screen: the
// exclusive or of its bytes, 6 bits kept.
func cutSum(b []byte) int {
	var x byte
	for _, c := range b {
		x ^= c
	}
	return int(x & 0x3F)
}

// Data on the screen is printable: each byte is one of 77 characters
// (cutAlphabet, in EBCDIC on the screen) in one of four quadrants, and a
// selector character switches quadrant. The quadrant stays until the
// next selector, across frames.
const cutAlphabet = " ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789%&_()<+,-./:>?"

// cutQuadrant: its selector (EBCDIC semicolon, equals, asterisk,
// apostrophe) and the byte each alphabet character stands for; 0 where
// it stands for nothing, except in the controls quadrant, where 'A' is
// NUL.
type cutQuadrant struct {
	sel byte
	val [77]byte
}

var cutQuadrants = [4]cutQuadrant{
	// Letters, digits and punctuation in EBCDIC: the characters
	// themselves (filled in by init).
	{sel: 0x5E},
	// The same in ASCII; '_' '<' '>' stand for ' * ;.
	{sel: 0x7E, val: [77]byte{
		0x20, 0x41, 0x42, 0x43, 0x44, 0x45, 0x46, 0x47, 0x48, 0x49, 0x4A,
		0x4B, 0x4C, 0x4D, 0x4E, 0x4F, 0x50, 0x51, 0x52, 0x53, 0x54, 0x55,
		0x56, 0x57, 0x58, 0x59, 0x5A, 0x61, 0x62, 0x63, 0x64, 0x65, 0x66,
		0x67, 0x68, 0x69, 0x6A, 0x6B, 0x6C, 0x6D, 0x6E, 0x6F, 0x70, 0x71,
		0x72, 0x73, 0x74, 0x75, 0x76, 0x77, 0x78, 0x79, 0x7A, 0x30, 0x31,
		0x32, 0x33, 0x34, 0x35, 0x36, 0x37, 0x38, 0x39, 0x25, 0x26, 0x27,
		0x28, 0x29, 0x2A, 0x2B, 0x2C, 0x2D, 0x2E, 0x2F, 0x3A, 0x3B, 0x3F,
	}},
	// Controls and the rest of 7-bit ASCII, 0xFA-0xFF.
	{sel: 0x5C, val: [77]byte{
		0x00, 0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09,
		0x0A, 0x0B, 0x0C, 0x0D, 0x0E, 0x0F, 0x10, 0x11, 0x12, 0x13, 0x14,
		0x15, 0x16, 0x17, 0x18, 0x19, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x3C, 0x3D,
		0x3E, 0x00, 0xFA, 0xFB, 0xFC, 0xFD, 0xFE, 0xFF, 0x7B, 0x7C, 0x7D,
		0x7E, 0x7F, 0x1A, 0x1B, 0x1C, 0x1D, 0x1E, 0x1F, 0x00, 0x00, 0x00,
	}},
	// The upper half and the remaining punctuation.
	{sel: 0x7D, val: [77]byte{
		0x00, 0xA0, 0xA1, 0xEA, 0xEB, 0xEC, 0xED, 0xEE, 0xEF, 0xE0, 0xE1,
		0xAA, 0xAB, 0xAC, 0xAD, 0xAE, 0xAF, 0xB0, 0xB1, 0xB2, 0xB3, 0xB4,
		0xB5, 0xB6, 0xB7, 0xB8, 0xB9, 0x80, 0x00, 0xCA, 0xCB, 0xCC, 0xCD,
		0xCE, 0xCF, 0xC0, 0x00, 0x8A, 0x8B, 0x8C, 0x8D, 0x8E, 0x8F, 0x90,
		0x00, 0xDA, 0xDB, 0xDC, 0xDD, 0xDE, 0xDF, 0xD0, 0x00, 0x00, 0x21,
		0x22, 0x23, 0x24, 0x5B, 0x5C, 0x00, 0x5E, 0x5F, 0x00, 0x9C, 0x9D,
		0x9E, 0x9F, 0xBA, 0xBB, 0xBC, 0xBD, 0xBE, 0xBF, 0x9A, 0x9B, 0x00,
	}},
}

// cutNul is the controls quadrant's index of NUL ('A').
const cutNul = 1

var (
	// cutChar[q][b]: the screen character for byte b in quadrant q, 0 if
	// q has none.
	cutChar [4][256]byte
	// cutByte[q][c]: 1 + the byte screen character c stands for in q, 0
	// if none.
	cutByte [4][256]int16
	// cutSel[c]: 1 + the quadrant c selects, 0 if c is no selector.
	cutSel [256]int8
)

func init() {
	for i := range sixValue {
		sixValue[i] = -1
	}
	for v, c := range sixChars {
		sixValue[c] = int8(v)
	}
	alpha := Encode(cutAlphabet)
	copy(cutQuadrants[0].val[:], alpha)
	for q, t := range cutQuadrants {
		cutSel[t.sel] = int8(q + 1)
		for i, b := range t.val {
			if b == 0 && !(q == 2 && i == cutNul) {
				continue
			}
			cutByte[q][alpha[i]] = int16(b) + 1
			if cutChar[q][b] == 0 {
				cutChar[q][b] = alpha[i]
			}
		}
	}
}

// cutEncode splits data into the screen text of 'A' frames of at most
// max characters. Each frame starts with a selector, so it reads the
// same whatever came before: a frame sent again needs no state.
func cutEncode(data []byte, max int) [][]byte {
	var frames [][]byte
	var f []byte
	q := -1
	for _, b := range data {
		var add []byte
		if q >= 0 && cutChar[q][b] != 0 {
			add = []byte{cutChar[q][b]}
		}
		if add == nil || len(f)+len(add) > max {
			if len(f)+2 > max {
				frames, f = append(frames, f), nil
			}
			q = 0
			for cutChar[q][b] == 0 {
				q++
			}
			add = []byte{cutQuadrants[q].sel, cutChar[q][b]}
		}
		f = append(f, add...)
	}
	if len(f) > 0 {
		frames = append(frames, f)
	}
	return frames
}

// cutDecode reads screen text in quadrant q (-1: none yet) and returns
// the bytes and the quadrant at the end.
func cutDecode(text []byte, q int) ([]byte, int, error) {
	out := make([]byte, 0, len(text))
	for _, c := range text {
		if s := cutSel[c]; s > 0 {
			q = int(s) - 1
			continue
		}
		if q < 0 {
			return out, q, fmt.Errorf("data character %02X before any quadrant selector", c)
		}
		b := cutByte[q][c]
		if b == 0 {
			return out, q, fmt.Errorf("data character %02X means nothing in quadrant %d", c, q)
		}
		out = append(out, byte(b-1))
	}
	return out, q, nil
}

// cutFrame is the Erase/Write of one frame: body from address 0, the
// response area if resp, and the field at 1919 that marks a frame. A
// VM/CMS host starts with an SBA to 1919, kept so frames are the same.
func cutFrame(body []byte, resp bool) []byte {
	last, zero, ra := EncodeAddr(cutMarker), EncodeAddr(0), EncodeAddr(cutResp)
	b := []byte{CmdEraseWrite, Six(WCCReset | WCCRestore), OrdSBA, last[0], last[1], OrdSBA, zero[0], zero[1]}
	b = append(b, body...)
	if resp {
		// An unprotected field, modified, with the cursor; four nulls
		// the terminal overwrites to abort.
		b = append(b, OrdSBA, ra[0], ra[1], OrdSF, Six(FAMDT), OrdIC, 0, 0, 0, 0)
	} else {
		b = append(b, OrdSBA, last[0], last[1])
	}
	return append(b, OrdSF, Six(FAProtected|FANumeric|FAHidden))
}

// cutControlFrame: status code and message, null-padded.
func cutControlFrame(seq int, code uint16, text string) []byte {
	body := []byte{frControl, cutSix(seq), byte(code >> 8), byte(code)}
	m := Encode(text)
	if len(m) > 80 {
		m = m[:80]
	}
	body = append(body, make([]byte, cutMsgLen)...)
	copy(body[4:], m)
	return cutFrame(body, true)
}

// cutRequestFrame asks for data (typ frRequest), or for the same data
// again (frRetransmit): an unprotected, modified field from 1 with the
// data code, the sequence and the cursor where the checksum goes.
func cutRequestFrame(typ byte, seq int) []byte {
	a := cutSix(0)
	return cutFrame([]byte{typ, OrdSF, Six(FAMDT), frData, cutSix(seq), OrdIC, a, a, a}, false)
}

// cutDataFrame carries one frame of screen text.
func cutDataFrame(seq int, text []byte) []byte {
	body := []byte{frData, cutSix(seq), cutSix(cutSum(text)), cutSix(len(text) >> 6), cutSix(len(text))}
	return cutFrame(append(body, text...), true)
}

// cutReply is the terminal's answer: its AID and the data of each field
// it sent, by address (nothing for short reads).
type cutReply struct {
	aid    byte
	fields map[int][]byte
}

func parseCutReply(rec []byte) cutReply {
	r := cutReply{aid: rec[0], fields: map[int][]byte{}}
	if len(rec) < 3 {
		return r
	}
	rest := rec[3:]
	for len(rest) >= 3 && rest[0] == OrdSBA {
		addr := DecodeAddr(rest[1], rest[2])
		rest = rest[3:]
		end := 0
		for end < len(rest) && rest[end] != OrdSBA {
			end++
		}
		r.fields[addr] = rest[:end]
		rest = rest[end:]
	}
	return r
}

// upload is the data of a data request's answer, checked: sequence,
// length and checksum.
func (r cutReply) upload(seq int) ([]byte, error) {
	f := r.fields[cutReqAddr]
	if len(f) < 5 {
		return nil, fmt.Errorf("no data in the answer")
	}
	if s, ok := cutUnsix(f[1]); !ok || s != seq&0x3F {
		return nil, fmt.Errorf("frame %02X answered, not %d", f[1], seq&0x3F)
	}
	hi, ok1 := cutUnsix(f[3])
	lo, ok2 := cutUnsix(f[4])
	n := hi<<6 | lo
	if !ok1 || !ok2 || n > len(f)-5 {
		return nil, fmt.Errorf("length %02X%02X for %d bytes", f[3], f[4], len(f)-5)
	}
	data := f[5 : 5+n]
	if s, ok := cutUnsix(f[2]); !ok || s != cutSum(data) {
		return nil, fmt.Errorf("checksum %02X, the data's is %02X", f[2], cutSix(cutSum(data)))
	}
	return data, nil
}

// abortReason is what the terminal wrote in the response area before
// PF2: 'C', the frame, the reason; 0 if nothing readable.
func (r cutReply) abortReason() uint16 {
	for _, f := range r.fields {
		if len(f) >= 4 && f[0] == frControl {
			return uint16(f[2])<<8 | uint16(f[3])
		}
	}
	return 0
}

// cutXfer is one CUT transfer: the frame counter.
type cutXfer struct {
	a   *Terminal
	seq int
}

// exchange sends a frame and returns the terminal's answer.
func (x *cutXfer) exchange(ctx context.Context, frame []byte) (cutReply, error) {
	if err := x.a.send(frame); err != nil {
		return cutReply{}, err
	}
	deadline := time.Now().Add(cutTimeout)
	for {
		rec, ok, err := x.a.readTimeout(ctx, time.Until(deadline))
		if err != nil {
			return cutReply{}, err
		}
		if !ok {
			return cutReply{}, errors.New("the emulator stopped answering")
		}
		if len(rec) == 0 || rec[0] == AIDQuery {
			continue
		}
		return parseCutReply(rec), nil
	}
}

// next is the next frame's number.
func (x *cutXfer) next() int {
	s := x.seq
	x.seq++
	return s
}

// control sends a control frame; the terminal acknowledges with ENTER.
func (x *cutXfer) control(ctx context.Context, code uint16, text string) error {
	r, err := x.exchange(ctx, cutControlFrame(x.next(), code, text))
	if err != nil {
		return err
	}
	if r.aid != AIDEnter {
		return fmt.Errorf("the emulator answered %s to a control frame", AIDName(r.aid))
	}
	return nil
}

// fail ends the transfer with an abort frame carrying text, and returns
// err. The terminal acknowledges it with ENTER, or not: the transfer is
// over either way.
func (x *cutXfer) fail(ctx context.Context, code uint16, text string, err error) error {
	x.control(ctx, code, text)
	return err
}

// canceled answers a PF2: the terminal's reason is echoed in the abort.
func (x *cutXfer) canceled(ctx context.Context, r cutReply) error {
	code := r.abortReason()
	if code != ccAbortXmit {
		code = ccAbortFile
	}
	x.a.log.Info("The emulator canceled a CUT transfer", "reason", fmt.Sprintf("%04X", r.abortReason()))
	return x.fail(ctx, code, msg("ft-canceled"), errCanceled)
}

// get sends data to the terminal: start, data frames, end of file,
// complete. A PF1 (or CLEAR, PA2) has the frame sent again.
func (x *cutXfer) get(ctx context.Context, data []byte) error {
	if err := x.control(ctx, ccStart, " "); err != nil {
		return err
	}
	frames := append(cutEncode(data, cutDataMax), cutEOF)
	for _, text := range frames {
		frame := cutDataFrame(x.next(), text)
		for tries := 1; ; tries++ {
			r, err := x.exchange(ctx, frame)
			if err != nil {
				return err
			}
			if r.aid == AIDEnter {
				break
			}
			switch r.aid {
			case aidPF2:
				return x.canceled(ctx, r)
			case aidPF1, AIDClear, AIDPA2:
				x.a.log.Debug("The emulator asked for a CUT frame again", "key", AIDName(r.aid))
				if tries < cutTries {
					continue
				}
				err = fmt.Errorf("a frame refused %d times", tries)
			default:
				err = fmt.Errorf("the emulator answered %s to a data frame", AIDName(r.aid))
			}
			return x.fail(ctx, ccAbortXmit, msg("ft-xmit"), err)
		}
	}
	return x.control(ctx, ccComplete, msg("ft-complete"))
}

// put receives the terminal's file: start, then data requests until the
// end of file. A bad answer is asked again with a retransmit frame. The
// caller sends the closing control frame (complete).
func (x *cutXfer) put(ctx context.Context) ([]byte, error) {
	if err := x.control(ctx, ccStart, " "); err != nil {
		return nil, err
	}
	var data []byte
	q := -1
	for {
		seq := x.next()
		frame := cutRequestFrame(frRequest, seq)
		for tries := 1; ; tries++ {
			r, err := x.exchange(ctx, frame)
			if err != nil {
				return data, err
			}
			if r.aid == aidPF2 {
				return data, x.canceled(ctx, r)
			}
			if r.aid != AIDEnter {
				err = fmt.Errorf("the emulator answered %s to a data request", AIDName(r.aid))
				return data, x.fail(ctx, ccAbortXmit, msg("ft-xmit"), err)
			}
			text, err := r.upload(seq)
			if err != nil {
				x.a.log.Debug("Asked for a CUT frame again", "err", err)
				if tries < cutTries {
					frame = cutRequestFrame(frRetransmit, seq)
					continue
				}
				return data, x.fail(ctx, ccAbortXmit, msg("ft-xmit"), err)
			}
			if len(text) == len(cutEOF) && text[0] == cutEOF[0] && text[1] == cutEOF[1] {
				return data, nil
			}
			b, nq, err := cutDecode(text, q)
			if err != nil {
				return data, x.fail(ctx, ccAbortXmit, msg("ft-xmit"), err)
			}
			q, data = nq, append(data, b...)
			if len(data) > maxUpload {
				return data, x.fail(ctx, ccAbortFile, msg("ft-toolarge"), errors.New("file too large"))
			}
			break
		}
	}
}

// useCut says whether this transfer goes in CUT mode: as the listener
// says, else when the terminal's query reply has no DDM reply (or there
// was no query at all).
func (a *Terminal) useCut() bool {
	switch a.ftMode {
	case "cut":
		return true
	case "dft":
		return false
	}
	return a.qr.DFTBuffer == 0
}

// cutScreenOK: CUT frames need a 24x80 default screen (Erase/Write).
func (a *Terminal) cutScreenOK() error {
	if a.qr.Rows > 0 && (a.qr.Rows != 24 || a.qr.Cols != 80) {
		return fmt.Errorf("CUT mode needs a 24x80 screen, not %dx%d", a.qr.Rows, a.qr.Cols)
	}
	return nil
}
