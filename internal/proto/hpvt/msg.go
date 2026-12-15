package hpvt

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
	headerLen  = 8
	protocolID = 2
	// maxMessage is the longest message TTerm processes ("PROTOCOL
	// ERROR: Incoming packet is ... > 8000"). The host sends no longer
	// ones, and refuses longer ones from the client.
	maxMessage = 8000
)

// Classes: request N (even), reply N+1.
const (
	clsEnvReq     = 0 // environment control
	clsEnvResp    = 1
	clsIOReq      = 2 // terminal I/O
	clsIOResp     = 3
	clsTermReq    = 4 // terminal control
	clsTermResp   = 5
	clsApplReq    = 6 // application control: the client's break
	clsApplResp   = 7
	clsMPEReq     = 8
	clsMPEResp    = 9
	clsFDCReq     = 10
	clsFDCResp    = 11
	typTMNeg      = 0 // class 0/1
	typAMNeg      = 1
	typTerminate  = 2
	typLogonInfo  = 3
	typRead       = 0 // class 2/3
	typWrite      = 1
	typSetBreak   = 0 // class 4/5
	typDriverCtl  = 1
	statusSuccess = 0x8000
)

// Read and write request flags, completion reasons, driver control.
const (
	readTypeAhead = 0x8000 // type-ahead allowed; any flag avoids TTerm's "terminal status" trap
	readNoCRLF    = 0x2000 // the client does not echo LF after the CR ending a read
	writeCCTL     = 0x8000 // the first data byte is MPE carriage control
	writePrespace = 0x4000 // the movement comes before the text

	reasonSuccess   = 0x8000
	reasonTimeout   = 0x0800
	reasonAborted   = 0x0400
	reasonBreakRead = 0x0008 // freevt3k: ended by the alternate terminator (AEOR)

	driverEcho     = 0x8000 // mask bits of a terminal driver request
	driverEditMode = 0x4000
	driverMode     = 0x2000 // byte 12: vanilla (character) or block
	driverTermChar = 0x1000
	modeVanilla    = 1 // freevt3k kDTCVanilla
	modeBlock      = 2 // freevt3k kDTCBlockMode: page block reads (VPLUS)
	echoOff        = 1 // TTerm: 0-1 off, 2-3 on; freevt3k: 1 off all, 3 on all
	echoOn         = 3
	editEdited     = 1 // the client edits the line (delete keys of the AM negotiation)
	editUnedited   = 2 // TTerm: edit mode off; freevt3k: unedited
	editBinary     = 3 // freevt3k: binary on (TTerm: no LF echo only)
	editNoBinary   = 4 // freevt3k: binary off

	// The client's line editing in edited reads, MPE's keys: Backspace
	// erases (echoed BS SP BS), ^X cancels the line (echoed "!!!" and a
	// new line, FCONTROL 34).
	charDelete     = 0x08
	charDeleteEcho = 3
	lineDelete     = 0x18
	lineDeleteEcho = "!!!\r\n"

	breakSystem = 1 // set break index: TTerm's Break and ^Y; freevt3k's Break

	// Terminate reasons (0/2 bytes 10-11), in freevt3k's order, which
	// TTerm shows too. Their meaning follows the VT errors of the
	// NS3000/iX Error Messages Reference Manual (B3692390021), chapter 6:
	// see reasonText and CONFORMANCE.md. Never above 8: TTerm indexes its
	// texts without a bound check.
	terminateNormal         = 0 // VT 48 terminated normally
	terminateUserAbort      = 1 // VT 33 remote session aborted
	terminateControlRequest = 2 // VT 46 remote VT requested stop
	terminateProgramError   = 3 // VT 31 fatal internal error
	terminateBadNegotiation = 4 // VT 36 negotiations failed
	terminateVTSError       = 5 // VT 37 VTS message protocol error (4-7)
	terminateLogonFailed    = 6 // VT 32 remote session logon failed
	terminateInitFailed     = 7 // VT 35 VT initialization failed
	terminateNoDevice       = 8 // VT 50 pseudo terminal unavailable
)

// reasonText names a terminate reason for the logs, with the VT error
// HP's manual gives for the same condition.
func reasonText(r uint16) string {
	switch r {
	case terminateNormal:
		return "normal exit (VT 48)"
	case terminateUserAbort:
		return "session aborted (VT 33)"
	case terminateControlRequest:
		return "stopped by the host (VT 46)"
	case terminateProgramError:
		return "program error (VT 31)"
	case terminateBadNegotiation:
		return "negotiation failed (VT 36)"
	case terminateVTSError:
		return "protocol error (VT 37)"
	case terminateLogonFailed:
		return "logon failed (VT 32)"
	case terminateInitFailed:
		return "initialization failed (VT 35)"
	case terminateNoDevice:
		return "no terminal available (VT 50)"
	}
	return fmt.Sprintf("reason %d", r)
}

// msg is one NS/VT message.
type msg struct {
	cls, unused, typ byte
	id               uint16
	// body is what follows the header: body[0] is the message's byte 8.
	body []byte
}

func (m msg) String() string {
	return fmt.Sprintf("class %d type %d id %d (%d bytes)", m.cls, m.typ, m.id, headerLen+len(m.body))
}

// encode returns the message on the wire.
func (m msg) encode() []byte {
	b := make([]byte, headerLen+len(m.body))
	binary.BigEndian.PutUint16(b, uint16(len(b)))
	b[2] = protocolID
	b[3], b[4], b[5] = m.cls, m.unused, m.typ
	binary.BigEndian.PutUint16(b[6:], m.id)
	copy(b[headerLen:], m.body)
	return b
}

// reply returns the reply to m: its header with the class plus one.
func (m msg) reply(body []byte) msg {
	return msg{cls: m.cls + 1, unused: m.unused, typ: m.typ, id: m.id, body: body}
}

// u16 reads the body's big-endian word at message offset off; 0 when the
// message is too short.
func (m msg) u16(off int) uint16 {
	i := off - headerLen
	if i < 0 || i+2 > len(m.body) {
		return 0
	}
	return binary.BigEndian.Uint16(m.body[i:])
}

// Errors of readMessage.
var (
	errLength   = errors.New("hpvt: bad message length")
	errProtocol = errors.New("hpvt: not an NS/VT message (protocol id is not 2)")
)

// readMessage reads one message. A message with another protocol id is
// read whole and reported with errProtocol (TTerm drops it); a length
// outside 8..maxMessage is errLength: the stream cannot be resynchronised.
func readMessage(r io.Reader) (msg, error) {
	var lb [2]byte
	if _, err := io.ReadFull(r, lb[:]); err != nil {
		return msg{}, err
	}
	n := int(binary.BigEndian.Uint16(lb[:]))
	if n < headerLen || n > maxMessage {
		return msg{}, fmt.Errorf("%w: %d", errLength, n)
	}
	b := make([]byte, n-2)
	if _, err := io.ReadFull(r, b); err != nil {
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return msg{}, err
	}
	m := msg{cls: b[1], unused: b[2], typ: b[3], id: binary.BigEndian.Uint16(b[4:6]), body: b[6:]}
	if b[0] != protocolID {
		return m, errProtocol
	}
	return m, nil
}

// Messages the host sends.

// amNegotiation is the AM negotiation request (class 0 type 1), the
// first message of a session. Layout from freevt3k's
// tVTMAMNegotiationRequest; TTerm reads bytes 16-24 and 38-41.
func amNegotiation(id uint16, clientEcho, breaks bool) msg {
	const breakInfoAt = 46
	body := make([]byte, breakInfoAt-headerLen)
	put := func(off int, v uint16) { binary.BigEndian.PutUint16(body[off-headerLen:], v) }
	put(12, maxMessage) // buffer size (freevt3k sizes its sends to it)
	if clientEcho {
		body[16-headerLen] = 1 // echo: TTerm echoes typed keys
		body[17-headerLen] = 2 // echo control: freevt3k echoes unless 1
	} else {
		body[17-headerLen] = 1 // freevt3k: "don't allow" echo
	}
	// 18-21: character delete, its echo style, line delete, no-break
	// read. The clients use them only in edited reads (record reads);
	// character mode is unedited (see driverControl).
	body[18-headerLen] = charDelete
	body[19-headerLen] = charDeleteEcho
	body[20-headerLen] = lineDelete
	if breaks {
		// freevt3k takes its break state and its ^Y character from this
		// block; TTerm does not read it (Set Break does that). freevt3k
		// stores the "enabled" words in a one-byte boolean without a
		// byte swap: 0x0101 is non-zero whatever its byte order.
		put(26, breakInfoAt)                               // break offset
		put(28, 2)                                         // break index count
		body = binary.BigEndian.AppendUint16(body, 0x0101) // system break enabled
		body = binary.BigEndian.AppendUint16(body, 0x0101) // subsystem break enabled
		body = binary.BigEndian.AppendUint16(body, 0)      // system break character
		body = binary.BigEndian.AppendUint16(body, 0x19)   // subsystem: ^Y
	}
	// The line-delete echo string, in the variable area (TTerm: 7
	// bytes at most).
	put(38, uint16(headerLen+len(body)))
	put(40, uint16(len(lineDeleteEcho)))
	body = append(body, lineDeleteEcho...)
	return msg{cls: clsEnvReq, typ: typAMNeg, id: id, body: body}
}

// tmNegotiationReply accepts the client's TM negotiation request in the
// public 14-byte layout: status 0x8000, link accepted, unused, terminal
// class 4. Clients read only the status and the link byte.
func tmNegotiationReply(req msg) msg {
	return msg{cls: clsEnvResp, unused: req.unused, typ: typTMNeg, id: req.id, body: []byte{0x80, 0x00, 0x00, 0x00, 0x00, 0x04}}
}

// setBreak enables or disables a break index (class 4 type 0).
func setBreak(id uint16, index byte, on bool) msg {
	var state byte
	if on {
		state = 1
	}
	return msg{cls: clsTermReq, typ: typSetBreak, id: id, body: []byte{index, state}}
}

// driverControl sets the client's echo and turns its line editing off
// (class 4 type 1, 20 bytes). Unedited, the client sends the
// character-delete key (and DEL, which freevt3k always takes for one) as
// typed; byte 14, freevt3k's unedited line terminator, stays CR.
func driverControl(id uint16, clientEcho bool) msg {
	echo := byte(echoOff)
	if clientEcho {
		echo = echoOn
	}
	return driverRequest(id, driverEcho|driverEditMode, echo, editUnedited, 0, '\r')
}

// driverRequest is a terminal driver control request with its mask:
// echo (byte 10), edit mode (11), driver mode (12; 0 when the mask
// leaves it out), line terminator (14). In an edited read freevt3k
// takes byte 14 as the alternate terminator (with driverTermChar), in an
// unedited one as the line terminator (with driverEditMode).
func driverRequest(id, mask uint16, echo, edit, mode, term byte) msg {
	body := make([]byte, 20-headerLen)
	binary.BigEndian.PutUint16(body, mask)
	body[10-headerLen] = echo
	body[11-headerLen] = edit
	body[12-headerLen] = mode
	body[14-headerLen] = term
	return msg{cls: clsTermReq, typ: typDriverCtl, id: id, body: body}
}

// readRequest asks for at most count bytes (class 2 type 0, 18 bytes),
// with no timeout: the character-mode read. A timeout with flags 0
// would hit TTerm's "terminal status read" path.
func readRequest(id uint16, count uint16) msg {
	return readRequestFull(id, readNoCRLF, count, 0)
}

// readRequestFull is a read request with its flags and a timeout in
// seconds (0: none).
func readRequestFull(id, flags, count, timeout uint16) msg {
	body := make([]byte, 18-headerLen)
	binary.BigEndian.PutUint16(body[0:], flags)
	binary.BigEndian.PutUint16(body[2:], count)
	binary.BigEndian.PutUint16(body[4:], timeout)
	return msg{cls: clsIOReq, typ: typRead, id: id, body: body}
}

// writeRequest displays data as it is (class 2 type 1): write flags 0,
// so no carriage control is added and no completion is asked for.
func writeRequest(id uint16, data []byte) msg {
	return writeRequestFlags(id, 0, data)
}

// writeRequestFlags is a write request with its flags; with writeCCTL
// the data starts with the carriage-control byte.
func writeRequestFlags(id, flags uint16, data []byte) msg {
	body := make([]byte, 18-headerLen, 18-headerLen+len(data))
	binary.BigEndian.PutUint16(body[14-headerLen:], flags)
	binary.BigEndian.PutUint16(body[16-headerLen:], uint16(len(data)))
	return msg{cls: clsIOReq, typ: typWrite, id: id, body: append(body, data...)}
}

// maxWriteData is the most data one write request carries.
const maxWriteData = maxMessage - 18

// terminate ends the session (class 0 type 2): type 0 (agreed), reason.
func terminate(id uint16, reason uint16) msg {
	return msg{cls: clsEnvReq, typ: typTerminate, id: id, body: []byte{0, 0, byte(reason >> 8), byte(reason)}}
}

// completion is a read completion (class 3 type 0) as the host sees it.
type completion struct {
	status, reason uint16
	data           []byte
}

// readCompletion decodes a read completion: status, reason, count, data.
// The count is capped by what the message holds, and an aborted read
// carries no data (TTerm leaves its count uninitialised). A timed out
// read carries what was typed (freevt3k sends it; TTerm sends none).
func readCompletion(m msg) (completion, error) {
	if len(m.body) < 6 {
		return completion{}, fmt.Errorf("hpvt: read completion of %d bytes", headerLen+len(m.body))
	}
	c := completion{status: m.u16(8), reason: m.u16(10)}
	if c.reason&reasonAborted != 0 {
		return c, nil
	}
	n := int(m.u16(12))
	if n > len(m.body)-6 {
		n = len(m.body) - 6
	}
	c.data = m.body[6 : 6+n]
	return c, nil
}

// tmNodeName returns the node name of a TM negotiation request (length
// at bytes 18-19, name from byte 20), "" when absent or malformed.
func tmNodeName(m msg) string {
	n := int(m.u16(18))
	const at = 20 - headerLen
	if n == 0 || n > 51 || at+n > len(m.body) {
		return ""
	}
	name := m.body[at : at+n]
	for i, c := range name {
		if c == 0 {
			name = name[:i]
			break
		}
	}
	return string(name)
}
