package ssh

import (
	"encoding/binary"
	"fmt"
	"strings"

	"github.com/nebuloss/pipelette/internal/ldisc"
)

// The encoded terminal modes of a pty-req (RFC 4254 section 8, IUTF8 from
// RFC 8160): opcode bytes, each followed by a uint32 argument, ending
// with TTY_OP_END. Opcodes 160 to 255 are undefined and stop parsing.
const (
	ttyOpEnd    = 0
	ttyOpISpeed = 128
	ttyOpOSpeed = 129
)

var ccOpcodes = map[byte]ldisc.CC{
	1: ldisc.VINTR, 2: ldisc.VQUIT, 3: ldisc.VERASE, 4: ldisc.VKILL, 5: ldisc.VEOF,
	6: ldisc.VEOL, 7: ldisc.VEOL2, 8: ldisc.VSTART, 9: ldisc.VSTOP, 10: ldisc.VSUSP,
	12: ldisc.VREPRINT, 13: ldisc.VWERASE, 14: ldisc.VLNEXT, 18: ldisc.VDISCARD,
}

var flagOpcodes = map[byte]ldisc.Flag{
	33: ldisc.ISTRIP, 34: ldisc.INLCR, 35: ldisc.IGNCR, 36: ldisc.ICRNL, 38: ldisc.IXON,
	39: ldisc.IXANY, 42: ldisc.IUTF8,
	50: ldisc.ISIG, 51: ldisc.ICANON, 53: ldisc.ECHO, 54: ldisc.ECHOE, 55: ldisc.ECHOK,
	56: ldisc.ECHONL, 57: ldisc.NOFLSH, 59: ldisc.IEXTEN, 60: ldisc.ECHOCTL, 61: ldisc.ECHOKE,
	70: ldisc.OPOST, 72: ldisc.ONLCR, 73: ldisc.OCRNL, 74: ldisc.ONOCR, 75: ldisc.ONLRET,
}

// Opcodes the line discipline has no use for (no hardware, no job
// control); they are recorded but change nothing.
var ignoredOpcodes = map[byte]string{
	11: "VDSUSP", 15: "VFLUSH", 16: "VSWTCH", 17: "VSTATUS", 30: "IGNPAR", 31: "PARMRK",
	32: "INPCK", 37: "IUCLC", 40: "IXOFF", 41: "IMAXBEL", 52: "XCASE", 58: "TOSTOP",
	62: "PENDIN", 71: "OLCUC", 90: "CS7", 91: "CS8", 92: "PARENB", 93: "PARODD",
}

// ptyModes is the result of decoding a pty-req's modes.
type ptyModes struct {
	modes          ldisc.Modes
	ispeed, ospeed int
	// summary lists what the client sent, for display.
	summary []string
}

// applyModes decodes the encoded modes over base.
func applyModes(base ldisc.Modes, encoded []byte) (ptyModes, error) {
	r := ptyModes{modes: base}
	b := encoded
	for len(b) > 0 {
		op := b[0]
		if op == ttyOpEnd || op >= 160 {
			break
		}
		if len(b) < 5 {
			return r, fmt.Errorf("truncated terminal mode %d", op)
		}
		v := binary.BigEndian.Uint32(b[1:5])
		b = b[5:]
		cc, isCC := ccOpcodes[op]
		f, isFlag := flagOpcodes[op]
		switch {
		case op == ttyOpISpeed:
			r.ispeed = int(v)
			r.summary = append(r.summary, fmt.Sprintf("ispeed=%d", v))
		case op == ttyOpOSpeed:
			r.ospeed = int(v)
			r.summary = append(r.summary, fmt.Sprintf("ospeed=%d", v))
		case isCC:
			c := byte(v)
			// 255 means "disabled" in SSH; the line discipline uses 0.
			if v == 255 || v > 255 {
				c = ldisc.Disabled
			}
			r.modes.CC[cc] = c
			r.summary = append(r.summary, cc.Name()+"="+ldisc.CaretNotation(c))
		case isFlag:
			r.modes.Set(f, v != 0)
			if v == 0 {
				r.summary = append(r.summary, "-"+f.Name())
			} else {
				r.summary = append(r.summary, f.Name())
			}
		default:
			name, ok := ignoredOpcodes[op]
			if !ok {
				name = fmt.Sprintf("opcode%d", op)
			}
			r.summary = append(r.summary, fmt.Sprintf("%s=%d(ignored)", strings.ToLower(name), v))
		}
	}
	return r, nil
}
