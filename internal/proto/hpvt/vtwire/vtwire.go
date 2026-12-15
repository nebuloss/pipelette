// Package vtwire is the HP NS/VT wire format, both ways: the message
// header, the reader, and the messages of the host (the Application
// Monitor, package hpvt) and of the terminal client (the Terminal
// Monitor: the admin web terminal's client, and the tests' scripted
// one). It knows nothing of sessions or terminals.
//
// No specification is public: the layouts are freevt3k's (from HP's
// manual "as modified by experience"), checked against freevt3k and
// TTerm; ../CONFORMANCE.md has the details.
package vtwire

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// The NS/VT message header (8 bytes, big-endian):
//
//	0-1  length of the whole message, these 2 bytes included
//	2    protocol id, always 2
//	3    class (freevt3k: "message type"): a request is even, its reply odd
//	4    unused: echoed in replies
//	5    type (freevt3k: "primitive")
//	6-7  request id: a reply carries its request's
//
// The body follows; offsets below count from the start of the message.
const (
	HeaderLen  = 8
	ProtocolID = 2
	// MaxMessage is the longest message TTerm processes ("PROTOCOL
	// ERROR: Incoming packet is ... > 8000"). The host sends no longer
	// ones, and refuses longer ones from the client.
	MaxMessage = 8000
)

// Classes: request N (even), reply N+1.
const (
	ClsEnvReq     = 0 // environment control
	ClsEnvResp    = 1
	ClsIOReq      = 2 // terminal I/O
	ClsIOResp     = 3
	ClsTermReq    = 4 // terminal control
	ClsTermResp   = 5
	ClsApplReq    = 6 // application control: the client's break
	ClsApplResp   = 7
	ClsMPEReq     = 8
	ClsMPEResp    = 9
	ClsFDCReq     = 10
	ClsFDCResp    = 11
	TypTMNeg      = 0 // class 0/1
	TypAMNeg      = 1
	TypTerminate  = 2
	TypLogonInfo  = 3
	TypRead       = 0 // class 2/3
	TypWrite      = 1
	TypAbort      = 3 // TTerm's abort; freevt3k's is 4 (kVTIOAbort)
	TypAbortAlt   = 4
	TypSetBreak   = 0 // class 4/5
	TypDriverCtl  = 1
	StatusSuccess = 0x8000
	// StatusBadOp is freevt3k's refusal of a request it cannot do (a
	// driver mode its terminal type has not).
	StatusBadOp = 0x1000
)

// Read and write request flags, completion reasons, driver control.
const (
	ReadTypeAhead       = 0x8000 // type-ahead allowed; any flag avoids TTerm's "terminal status" trap
	ReadNoCRLF          = 0x2000 // the client does not echo LF after the CR ending a read
	WriteCCTL           = 0x8000 // the first data byte is MPE carriage control
	WritePrespace       = 0x4000 // the movement comes before the text
	WriteWantCompletion = 0x1000 // the host wants a write completion

	ReasonSuccess   = 0x8000
	ReasonTimeout   = 0x0800
	ReasonAborted   = 0x0400
	ReasonBreakRead = 0x0008 // freevt3k: ended by the alternate terminator (AEOR)

	DriverEcho     = 0x8000 // mask bits of a terminal driver request
	DriverEditMode = 0x4000
	DriverMode     = 0x2000 // byte 12: vanilla (character) or block
	DriverTermChar = 0x1000
	// DriverModeFailed is the mask of freevt3k's refusal of a driver
	// mode ("driver mode failed").
	DriverModeFailed = 0x1000
	ModeVanilla      = 1 // freevt3k kDTCVanilla
	ModeBlock        = 2 // freevt3k kDTCBlockMode: page block reads (VPLUS)
	EchoOff          = 1 // TTerm: 0-1 off, 2-3 on; freevt3k: 1 off all, 3 on all
	EchoOn           = 3
	EditEdited       = 1 // the client edits the line (delete keys of the AM negotiation)
	EditUnedited     = 2 // TTerm: edit mode off; freevt3k: unedited
	EditBinary       = 3 // freevt3k: binary on (TTerm: no LF echo only)
	EditNoBinary     = 4 // freevt3k: binary off

	// The client's line editing in edited reads, MPE's keys: Backspace
	// erases (echoed BS SP BS), ^X cancels the line (echoed "!!!" and a
	// new line, FCONTROL 34).
	CharDelete     = 0x08
	CharDeleteEcho = 3
	LineDelete     = 0x18
	LineDeleteEcho = "!!!\r\n"

	// BreakSystem is the system break index: TTerm's Break and ^Y;
	// freevt3k's ^Y (its Break key sends index 0).
	BreakSystem = 1
	// BreakChar is the subsystem break character, ^Y.
	BreakChar = 0x19

	// Terminate reasons (0/2 bytes 10-11), in freevt3k's order, which
	// TTerm shows too. Their meaning follows the VT errors of the
	// NS3000/iX Error Messages Reference Manual (B3692390021), chapter 6:
	// see ReasonText and CONFORMANCE.md. Never above 8: TTerm indexes its
	// texts without a bound check.
	TerminateNormal         = 0 // VT 48 terminated normally
	TerminateUserAbort      = 1 // VT 33 remote session aborted
	TerminateControlRequest = 2 // VT 46 remote VT requested stop
	TerminateProgramError   = 3 // VT 31 fatal internal error
	TerminateBadNegotiation = 4 // VT 36 negotiations failed
	TerminateVTSError       = 5 // VT 37 VTS message protocol error (4-7)
	TerminateLogonFailed    = 6 // VT 32 remote session logon failed
	TerminateInitFailed     = 7 // VT 35 VT initialization failed
	TerminateNoDevice       = 8 // VT 50 pseudo terminal unavailable
)

// ReasonText names a terminate reason, with the VT error HP's manual
// gives for the same condition.
func ReasonText(r uint16) string {
	switch r {
	case TerminateNormal:
		return "normal exit (VT 48)"
	case TerminateUserAbort:
		return "session aborted (VT 33)"
	case TerminateControlRequest:
		return "stopped by the host (VT 46)"
	case TerminateProgramError:
		return "program error (VT 31)"
	case TerminateBadNegotiation:
		return "negotiation failed (VT 36)"
	case TerminateVTSError:
		return "protocol error (VT 37)"
	case TerminateLogonFailed:
		return "logon failed (VT 32)"
	case TerminateInitFailed:
		return "initialization failed (VT 35)"
	case TerminateNoDevice:
		return "no terminal available (VT 50)"
	}
	return fmt.Sprintf("reason %d", r)
}

// Msg is one NS/VT message.
type Msg struct {
	Class, Unused, Type byte
	ID                  uint16
	// Body is what follows the header: Body[0] is the message's byte 8.
	Body []byte
}

func (m Msg) String() string {
	return fmt.Sprintf("class %d type %d id %d (%d bytes)", m.Class, m.Type, m.ID, HeaderLen+len(m.Body))
}

// Encode returns the message on the wire.
func (m Msg) Encode() []byte {
	b := make([]byte, HeaderLen+len(m.Body))
	binary.BigEndian.PutUint16(b, uint16(len(b)))
	b[2] = ProtocolID
	b[3], b[4], b[5] = m.Class, m.Unused, m.Type
	binary.BigEndian.PutUint16(b[6:], m.ID)
	copy(b[HeaderLen:], m.Body)
	return b
}

// Reply returns the reply to m: its header with the class plus one.
func (m Msg) Reply(body []byte) Msg {
	return Msg{Class: m.Class + 1, Unused: m.Unused, Type: m.Type, ID: m.ID, Body: body}
}

// U16 reads the body's big-endian word at message offset off; 0 when the
// message is too short.
func (m Msg) U16(off int) uint16 {
	i := off - HeaderLen
	if i < 0 || i+2 > len(m.Body) {
		return 0
	}
	return binary.BigEndian.Uint16(m.Body[i:])
}

// U8 reads the body's byte at message offset off; 0 when the message is
// too short.
func (m Msg) U8(off int) byte {
	i := off - HeaderLen
	if i < 0 || i >= len(m.Body) {
		return 0
	}
	return m.Body[i]
}

// Errors of ReadMessage.
var (
	ErrLength   = errors.New("hpvt: bad message length")
	ErrProtocol = errors.New("hpvt: not an NS/VT message (protocol id is not 2)")
)

// ReadMessage reads one message. A message with another protocol id is
// read whole and reported with ErrProtocol (TTerm drops it); a length
// outside 8..MaxMessage is ErrLength: the stream cannot be resynchronised.
func ReadMessage(r io.Reader) (Msg, error) {
	var lb [2]byte
	if _, err := io.ReadFull(r, lb[:]); err != nil {
		return Msg{}, err
	}
	n := int(binary.BigEndian.Uint16(lb[:]))
	if n < HeaderLen || n > MaxMessage {
		return Msg{}, fmt.Errorf("%w: %d", ErrLength, n)
	}
	b := make([]byte, n-2)
	if _, err := io.ReadFull(r, b); err != nil {
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return Msg{}, err
	}
	m := Msg{Class: b[1], Unused: b[2], Type: b[3], ID: binary.BigEndian.Uint16(b[4:6]), Body: b[6:]}
	if b[0] != ProtocolID {
		return m, ErrProtocol
	}
	return m, nil
}

// Messages the host sends.

// AMNegotiation is the AM negotiation request (class 0 type 1), the
// first message of a session. Layout from freevt3k's
// tVTMAMNegotiationRequest; TTerm reads bytes 16-24 and 38-41.
func AMNegotiation(id uint16, clientEcho, breaks bool) Msg {
	const breakInfoAt = 46
	body := make([]byte, breakInfoAt-HeaderLen)
	put := func(off int, v uint16) { binary.BigEndian.PutUint16(body[off-HeaderLen:], v) }
	put(12, MaxMessage) // buffer size (freevt3k sizes its sends to it)
	if clientEcho {
		body[16-HeaderLen] = 1 // echo: TTerm echoes typed keys
		body[17-HeaderLen] = 2 // echo control: freevt3k echoes unless 1
	} else {
		body[17-HeaderLen] = 1 // freevt3k: "don't allow" echo
	}
	// 18-21: character delete, its echo style, line delete, no-break
	// read. The clients use them only in edited reads (record reads);
	// character mode is unedited (see DriverControl).
	body[18-HeaderLen] = CharDelete
	body[19-HeaderLen] = CharDeleteEcho
	body[20-HeaderLen] = LineDelete
	if breaks {
		// freevt3k takes its break state and its ^Y character from this
		// block; TTerm does not read it (Set Break does that). freevt3k
		// stores the "enabled" words in a one-byte boolean without a
		// byte swap: 0x0101 is non-zero whatever its byte order.
		put(26, breakInfoAt)                                  // break offset
		put(28, 2)                                            // break index count
		body = binary.BigEndian.AppendUint16(body, 0x0101)    // system break enabled
		body = binary.BigEndian.AppendUint16(body, 0x0101)    // subsystem break enabled
		body = binary.BigEndian.AppendUint16(body, 0)         // system break character
		body = binary.BigEndian.AppendUint16(body, BreakChar) // subsystem: ^Y
	}
	// The line-delete echo string, in the variable area (TTerm: 7
	// bytes at most).
	put(38, uint16(HeaderLen+len(body)))
	put(40, uint16(len(LineDeleteEcho)))
	body = append(body, LineDeleteEcho...)
	return Msg{Class: ClsEnvReq, Type: TypAMNeg, ID: id, Body: body}
}

// TMNegotiationReply accepts the client's TM negotiation request in the
// public 14-byte layout: status 0x8000, link accepted, unused, terminal
// class 4. Clients read only the status and the link byte.
func TMNegotiationReply(req Msg) Msg {
	return Msg{Class: ClsEnvResp, Unused: req.Unused, Type: TypTMNeg, ID: req.ID, Body: []byte{0x80, 0x00, 0x00, 0x00, 0x00, 0x04}}
}

// SetBreak enables or disables a break index (class 4 type 0).
func SetBreak(id uint16, index byte, on bool) Msg {
	var state byte
	if on {
		state = 1
	}
	return Msg{Class: ClsTermReq, Type: TypSetBreak, ID: id, Body: []byte{index, state}}
}

// DriverControl sets the client's echo and turns its line editing off
// (class 4 type 1, 20 bytes). Unedited, the client sends the
// character-delete key (and DEL, which freevt3k always takes for one) as
// typed; byte 14, freevt3k's unedited line terminator, stays CR.
func DriverControl(id uint16, clientEcho bool) Msg {
	echo := byte(EchoOff)
	if clientEcho {
		echo = EchoOn
	}
	return DriverRequest(id, DriverEcho|DriverEditMode, echo, EditUnedited, 0, '\r')
}

// DriverRequest is a terminal driver control request with its mask:
// echo (byte 10), edit mode (11), driver mode (12; 0 when the mask
// leaves it out), line terminator (14). In an edited read freevt3k
// takes byte 14 as the alternate terminator (with DriverTermChar), in an
// unedited one as the line terminator (with DriverEditMode).
func DriverRequest(id, mask uint16, echo, edit, mode, term byte) Msg {
	body := make([]byte, 20-HeaderLen)
	binary.BigEndian.PutUint16(body, mask)
	body[10-HeaderLen] = echo
	body[11-HeaderLen] = edit
	body[12-HeaderLen] = mode
	body[14-HeaderLen] = term
	return Msg{Class: ClsTermReq, Type: TypDriverCtl, ID: id, Body: body}
}

// ReadRequest asks for at most count bytes (class 2 type 0, 18 bytes),
// with no timeout: the character-mode read. A timeout with flags 0
// would hit TTerm's "terminal status read" path.
func ReadRequest(id uint16, count uint16) Msg {
	return ReadRequestFull(id, ReadNoCRLF, count, 0)
}

// ReadRequestFull is a read request with its flags and a timeout in
// seconds (0: none).
func ReadRequestFull(id, flags, count, timeout uint16) Msg {
	body := make([]byte, 18-HeaderLen)
	binary.BigEndian.PutUint16(body[0:], flags)
	binary.BigEndian.PutUint16(body[2:], count)
	binary.BigEndian.PutUint16(body[4:], timeout)
	return Msg{Class: ClsIOReq, Type: TypRead, ID: id, Body: body}
}

// WriteRequest displays data as it is (class 2 type 1): write flags 0,
// so no carriage control is added and no completion is asked for.
func WriteRequest(id uint16, data []byte) Msg {
	return WriteRequestFlags(id, 0, data)
}

// WriteRequestFlags is a write request with its flags; with WriteCCTL
// the data starts with the carriage-control byte.
func WriteRequestFlags(id, flags uint16, data []byte) Msg {
	body := make([]byte, 18-HeaderLen, 18-HeaderLen+len(data))
	binary.BigEndian.PutUint16(body[14-HeaderLen:], flags)
	binary.BigEndian.PutUint16(body[16-HeaderLen:], uint16(len(data)))
	return Msg{Class: ClsIOReq, Type: TypWrite, ID: id, Body: append(body, data...)}
}

// MaxWriteData is the most data one write request carries.
const MaxWriteData = MaxMessage - 18

// Terminate ends the session (class 0 type 2): type 0 (agreed), reason.
func Terminate(id uint16, reason uint16) Msg {
	return Msg{Class: ClsEnvReq, Type: TypTerminate, ID: id, Body: []byte{0, 0, byte(reason >> 8), byte(reason)}}
}

// Completion is a read completion (class 3 type 0) as the host sees it.
type Completion struct {
	Status, Reason uint16
	Data           []byte
}

// ParseCompletion decodes a read completion: status, reason, count,
// data. The count is capped by what the message holds, and an aborted
// read carries no data (TTerm leaves its count uninitialised). A timed
// out read carries what was typed (freevt3k sends it; TTerm sends none).
func ParseCompletion(m Msg) (Completion, error) {
	if len(m.Body) < 6 {
		return Completion{}, fmt.Errorf("hpvt: read completion of %d bytes", HeaderLen+len(m.Body))
	}
	c := Completion{Status: m.U16(8), Reason: m.U16(10)}
	if c.Reason&ReasonAborted != 0 {
		return c, nil
	}
	n := int(m.U16(12))
	if n > len(m.Body)-6 {
		n = len(m.Body) - 6
	}
	c.Data = m.Body[6 : 6+n]
	return c, nil
}

// TMNodeName returns the node name of a TM negotiation request (length
// at bytes 18-19, name from byte 20), "" when absent or malformed.
func TMNodeName(m Msg) string {
	n := int(m.U16(18))
	const at = 20 - HeaderLen
	if n == 0 || n > 51 || at+n > len(m.Body) {
		return ""
	}
	name := m.Body[at : at+n]
	for i, c := range name {
		if c == 0 {
			name = name[:i]
			break
		}
	}
	return string(name)
}
