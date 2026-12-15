package opts

import (
	"strings"

	"github.com/nebuloss/pipelette/internal/ldisc"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/proto/telnet"
)

// LINEMODE (RFC 1184), off unless the listener sets "linemode": true
// (it is then offered with DO, together with TOGGLE-FLOW-CONTROL as
// section 2.2 asks). The server keeps its line discipline; LINEMODE
// tells the client what it would do, so the client edits locally:
//
//   - MODE: EDIT follows ICANON and TRAPSIG follows ISIG. The server
//     sends the mode when the option starts and whenever a program
//     changes those flags (checked when the program waits for input);
//     a mode requested by the client is accepted when it matches, else
//     the server sends its own (the client must accept EDIT and
//     TRAPSIG);
//   - ECHO: in EDIT mode the client echoes, so the server negotiates
//     WONT ECHO while the line discipline echoes and WILL ECHO while it
//     does not (passwords), as in the example of section 5.10;
//   - SLC: the special characters map to the line discipline's (IP to
//     VINTR, EC to VERASE...), in both directions, with the replies of
//     section 5.9; functions without an equivalent are acknowledged as
//     the client sets them, and reported as SLC_DEFAULT (section 5.5);
//   - FORWARDMASK is never requested, and a DO FORWARDMASK (which only
//     the server may send) is answered WONT FORWARDMASK.
func init() {
	telnet.Register(plugin.Info{
		Name:     "linemode",
		Summary:  "local line editing by the client: MODE, SLC mapped to the line discipline (off unless enabled)",
		Specs:    []plugin.Spec{{ID: "RFC 1184", Title: "Telnet Linemode Option"}},
		Maturity: plugin.Experimental,
	}, telnet.Option{
		Code:     telnet.OptLinemode,
		OfferHim: true,
		New:      func(c *telnet.Conn) telnet.Handler { return &linemode{c: c} },
	})
}

// RFC 1184 section 1.
const (
	lmMode        byte = 1
	lmForwardMask byte = 2
	lmSLC         byte = 3

	modeEdit    byte = 1
	modeTrapSig byte = 2
	modeAck     byte = 4
	modeSoftTab byte = 8
	modeLitEcho byte = 16

	slcDefault    byte = 3
	slcValue      byte = 2
	slcCantChange byte = 1
	slcNoSupport  byte = 0
	slcLevelBits  byte = 3
	slcAck        byte = 128
	slcFlushIn    byte = 64
	slcFlushOut   byte = 32

	slcMax = 30
)

// slcCC maps SLC functions to line discipline characters (BSD telnetd's
// table; FORW1/FORW2 are the extra line terminators EOL/EOL2).
var slcCC = map[byte]ldisc.CC{
	3:  ldisc.VINTR,    // SLC_IP
	4:  ldisc.VDISCARD, // SLC_AO
	7:  ldisc.VQUIT,    // SLC_ABORT
	8:  ldisc.VEOF,     // SLC_EOF
	9:  ldisc.VSUSP,    // SLC_SUSP
	10: ldisc.VERASE,   // SLC_EC
	11: ldisc.VKILL,    // SLC_EL
	12: ldisc.VWERASE,  // SLC_EW
	13: ldisc.VREPRINT, // SLC_RP
	14: ldisc.VLNEXT,   // SLC_LNEXT
	15: ldisc.VSTART,   // SLC_XON
	16: ldisc.VSTOP,    // SLC_XOFF
	17: ldisc.VEOL,     // SLC_FORW1
	18: ldisc.VEOL2,    // SLC_FORW2
}

// slcFlush are the advisory flush bits sent with a function (section
// 5.8; the values of the example in section 5.10).
var slcFlush = map[byte]byte{
	3: slcFlushIn | slcFlushOut, // IP
	7: slcFlushIn | slcFlushOut, // ABORT
	9: slcFlushIn,               // SUSP
}

type linemode struct {
	c *telnet.Conn
	// mode is the mode both sides agreed on; req the last mode the
	// server asked for (reqSet says whether there is one).
	mode   byte
	req    byte
	reqSet bool
	// echo: the ECHO state last asked for (echoSet says whether).
	echo    bool
	echoSet bool
	// cc is what the client was last told (or told us) for each
	// mapped character.
	cc    [ldisc.NCC]byte
	ccSet bool
	// slc: the client exported or requested special characters, which
	// section 5.5 makes it do first; the login waits for it, so the
	// characters are set before login saves the modes.
	slc bool
}

func (l *linemode) Busy() bool { return l.on() && !l.slc }

func (l *linemode) on() bool { return l.c.Enabled(telnet.Him, telnet.OptLinemode) }

func (l *linemode) Changed(side telnet.Side, on bool) {
	if side != telnet.Him {
		return
	}
	if on {
		l.mode, l.reqSet, l.echoSet, l.ccSet, l.slc = 0, false, false, false, false
		l.Idle()
		return
	}
	// Back to character mode: the server echoes again.
	if l.echoSet && !l.echo {
		l.c.Request(telnet.Us, telnet.OptEcho, true)
	}
	l.echoSet = false
	l.c.SetFact("linemode.mode", "off")
}

// desired is the mode the line discipline calls for.
func (l *linemode) desired() byte {
	m := l.c.Session().LD().Modes()
	var mode byte
	if m.Has(ldisc.ICANON) {
		mode |= modeEdit
	}
	if m.Has(ldisc.ISIG) {
		mode |= modeTrapSig
	}
	return mode
}

// Idle tells the client about mode, echo and special character changes.
func (l *linemode) Idle() {
	if !l.on() {
		return
	}
	want := l.desired()
	if want != l.mode&(modeEdit|modeTrapSig) && (!l.reqSet || want != l.req) {
		l.req, l.reqSet = want, true
		l.c.SendSub(telnet.OptLinemode, lmMode, want)
	}
	echo := true
	if want&modeEdit != 0 {
		echo = !l.c.Session().LD().Modes().Has(ldisc.ECHO)
	}
	if !l.echoSet || echo != l.echo {
		l.echo, l.echoSet = echo, true
		l.c.Request(telnet.Us, telnet.OptEcho, echo)
	}
	if l.ccSet {
		m := l.c.Session().LD().Modes()
		var out []byte
		for _, f := range slcFunctions() {
			cc := slcCC[f]
			if m.CC[cc] != l.cc[cc] {
				out = append(out, l.triple(f, m.CC[cc], 0)...)
				l.cc[cc] = m.CC[cc]
			}
		}
		if len(out) > 0 {
			l.c.SendSub(telnet.OptLinemode, append([]byte{lmSLC}, out...)...)
		}
	}
}

func (l *linemode) Sub(data []byte) {
	if len(data) == 0 || !l.on() {
		return
	}
	switch data[0] {
	case lmMode:
		if len(data) >= 2 {
			l.recvMode(data[1])
		}
	case lmSLC:
		l.recvSLC(data[1:])
	case telnet.DO:
		if len(data) >= 2 && data[1] == lmForwardMask {
			// Only the DO LINEMODE side (the server) may ask for a
			// forward mask (section 5.7); refuse it cleanly.
			l.c.Log().Info("Received a telnet LINEMODE forward mask", "reply", "WONT")
			l.c.SendSub(telnet.OptLinemode, telnet.WONT, lmForwardMask)
		}
	case telnet.WILL, telnet.WONT, telnet.DONT:
		// Answers to a DO FORWARDMASK the server never sends.
		l.c.Log().Debug("Received a telnet LINEMODE forward mask", "verb", telnet.CommandName(data[0]))
	}
}

func (l *linemode) recvMode(m byte) {
	if m&modeAck != 0 {
		// Section 2.2: an acknowledged mode different from the
		// current one is adopted by the server; never answered.
		if m&^modeAck != l.mode {
			l.mode = m &^ modeAck
			l.c.SetFact("linemode.mode", modeString(l.mode))
		}
		return
	}
	if m == l.mode {
		return
	}
	ours := l.desired() | m&(modeSoftTab|modeLitEcho)
	if ours == m {
		l.mode = m
		l.c.SendSub(telnet.OptLinemode, lmMode, m|modeAck)
		l.c.SetFact("linemode.mode", modeString(l.mode))
		return
	}
	// The client may not clear EDIT or TRAPSIG the server wants, nor set
	// ones it does not: a new request (without ACK) the client accepts.
	l.req, l.reqSet = ours, true
	l.c.SendSub(telnet.OptLinemode, lmMode, ours)
}

func modeString(m byte) string {
	var parts []string
	for _, b := range []struct {
		bit  byte
		name string
	}{{modeEdit, "edit"}, {modeTrapSig, "trapsig"}, {modeSoftTab, "soft_tab"}, {modeLitEcho, "lit_echo"}} {
		if m&b.bit != 0 {
			parts = append(parts, b.name)
		}
	}
	if len(parts) == 0 {
		return "0"
	}
	return strings.Join(parts, "|")
}

// slcFunctions are the mapped functions in order.
func slcFunctions() []byte {
	var out []byte
	for f := byte(1); f <= slcMax; f++ {
		if _, ok := slcCC[f]; ok {
			out = append(out, f)
		}
	}
	return out
}

// triple is the SLC triple telling a character's value (NOSUPPORT when
// disabled), with extra bits (ACK).
func (l *linemode) triple(f, v, extra byte) []byte {
	if v == ldisc.Disabled {
		return []byte{f, slcNoSupport | extra, 0}
	}
	return []byte{f, slcValue | slcFlush[f] | extra, v}
}

// dump is every function: mapped ones with their value, others as
// SLC_DEFAULT 0 so the client keeps its own (section 5.5).
func (l *linemode) dump(m ldisc.Modes) []byte {
	var out []byte
	for f := byte(1); f <= slcMax; f++ {
		if cc, ok := slcCC[f]; ok {
			out = append(out, l.triple(f, m.CC[cc], 0)...)
			l.cc[cc] = m.CC[cc]
		} else {
			out = append(out, f, slcDefault, 0)
		}
	}
	l.ccSet = true
	return out
}

func (l *linemode) recvSLC(b []byte) {
	l.slc = true
	ld := l.c.Session().LD()
	m := ld.Modes()
	sane := ldisc.Sane()
	var out []byte
	for i := 0; i+3 <= len(b); i += 3 {
		f, flags, v := b[i], b[i+1], b[i+2]
		level := flags & slcLevelBits
		if f == 0 {
			// Section 2.4: 0 SLC_DEFAULT 0 asks for the server's
			// defaults, 0 SLC_VALUE 0 for its current values.
			if level == slcDefault {
				for _, cc := range slcCC {
					m.CC[cc] = sane.CC[cc]
				}
			}
			out = append(out, l.dump(m)...)
			continue
		}
		if flags&slcAck != 0 {
			// The answer to ours: no response (section 5.9).
			continue
		}
		cc, mapped := slcCC[f]
		if !mapped {
			// No equivalent here (SYNCH, BRK, AYT, EOR, visual
			// editing): the client may use what it likes.
			if f <= slcMax {
				out = append(out, f, flags|slcAck, v)
			} else {
				out = append(out, f, slcNoSupport, 0)
			}
			continue
		}
		cur := m.CC[cc]
		switch level {
		case slcDefault:
			m.CC[cc] = sane.CC[cc]
			out = append(out, l.triple(f, m.CC[cc], 0)...)
		case slcNoSupport:
			if cur == ldisc.Disabled {
				continue
			}
			m.CC[cc] = ldisc.Disabled
			out = append(out, f, slcNoSupport|slcAck, 0)
		default: // VALUE, CANTCHANGE
			if v == cur && cur != ldisc.Disabled {
				continue // the same as the current setting
			}
			if v == '\r' || v == '\n' {
				// CR and NL are not changeable (POSIX): disagree at a
				// lower level, as section 5.5 rule 4 allows.
				if cur == ldisc.Disabled {
					out = append(out, f, slcNoSupport, 0)
				} else {
					out = append(out, f, slcCantChange|slcFlush[f], cur)
				}
				continue
			}
			m.CC[cc] = v
			out = append(out, f, flags|slcAck, v)
		}
	}
	ld.SetModes(m)
	for _, cc := range slcCC {
		l.cc[cc] = m.CC[cc]
	}
	l.ccSet = true
	if len(out) > 0 {
		l.c.SendSub(telnet.OptLinemode, append([]byte{lmSLC}, out...)...)
	}
}
