package vtwire

import "encoding/binary"

// The terminal client's side: what it reads of the host's requests, and
// the messages it sends. Layouts are freevt3k's (vtconn.c), the bytes of
// the replies those of the worked exchange (CONFORMANCE.md).

// AMInfo is what a client takes from the AM negotiation request.
type AMInfo struct {
	// Echo: the client echoes typed keys (freevt3k: byte 17 is not 1).
	Echo bool
	// CharDelete and LineDelete are the edited reads' delete keys;
	// LineDeleteEcho is what the line delete shows.
	CharDelete, LineDelete byte
	LineDeleteEcho         string
	// Breaks: the system break is enabled from the start (the break
	// info block); Set Break may change it.
	Breaks bool
}

// ParseAMNegotiation reads an AM negotiation request.
func ParseAMNegotiation(m Msg) AMInfo {
	a := AMInfo{Echo: m.U8(17) != 1, CharDelete: m.U8(18), LineDelete: m.U8(20)}
	if off, n := int(m.U16(38)), int(m.U16(40)); off >= HeaderLen && n > 0 && n <= 16 && off-HeaderLen+n <= len(m.Body) {
		a.LineDeleteEcho = string(m.Body[off-HeaderLen : off-HeaderLen+n])
	}
	if off, n := int(m.U16(26)), int(m.U16(28)); off >= HeaderLen && n > 0 {
		// The "enabled" words first, one per index: the system break's
		// is the first.
		a.Breaks = m.U16(off) != 0
	}
	return a
}

// AMNegotiationReply accepts the AM negotiation: status 0x8000, which is
// all the host reads of it.
func AMNegotiationReply(req Msg) Msg {
	return req.Reply([]byte{0x80, 0x00})
}

// TMNegotiationRequest is the client's TM negotiation request (class 0
// type 0, 71 bytes, the worked exchange's), with its node name (at most
// 51 bytes).
func TMNegotiationRequest(id uint16, unused byte, node string) Msg {
	body := make([]byte, 71-HeaderLen)
	copy(body, []byte{0x01, 0x00, 0x00, 0x04, 0x20, 0x20, 0x20, 0x20, 0x20, 0x20})
	if len(node) > 51 {
		node = node[:51]
	}
	binary.BigEndian.PutUint16(body[18-HeaderLen:], uint16(len(node)))
	copy(body[20-HeaderLen:], node)
	return Msg{Class: ClsEnvReq, Unused: unused, Type: TypTMNeg, ID: id, Body: body}
}

// ReadReq is a read request as the client sees it.
type ReadReq struct {
	Flags, Count, Timeout uint16 // Timeout in seconds, 0: none
}

// ParseRead reads a read request (class 2 type 0).
func ParseRead(m Msg) ReadReq {
	return ReadReq{Flags: m.U16(8), Count: m.U16(10), Timeout: m.U16(12)}
}

// ParseWrite reads a write request (class 2 type 1): its flags (bytes
// 14-15) and data (from 18, the count at 16), the count capped by what
// the message holds.
func ParseWrite(m Msg) (flags uint16, data []byte) {
	flags = m.U16(14)
	const at = 18 - HeaderLen
	if len(m.Body) < at {
		return flags, nil
	}
	n := min(int(m.U16(16)), len(m.Body)-at)
	return flags, m.Body[at : at+n]
}

// DriverReq is a terminal driver control request (class 4 type 1).
type DriverReq struct {
	Mask                   uint16
	Echo, Edit, Mode, Term byte
}

// ParseDriver reads a terminal driver control request.
func ParseDriver(m Msg) DriverReq {
	return DriverReq{Mask: m.U16(8), Echo: m.U8(10), Edit: m.U8(11), Mode: m.U8(12), Term: m.U8(14)}
}

// ParseSetBreak reads a set break request (class 4 type 0): the index
// and whether it is enabled.
func ParseSetBreak(m Msg) (index byte, on bool) {
	return m.U8(8), m.U8(9) != 0
}

// ReadCompletion completes read request req: status 0x8000, the reason
// (ReasonSuccess, ReasonTimeout, ReasonBreakRead...), the data.
func ReadCompletion(req Msg, reason uint16, data []byte) Msg {
	body := make([]byte, 6, 6+len(data))
	binary.BigEndian.PutUint16(body, StatusSuccess)
	binary.BigEndian.PutUint16(body[2:], reason)
	binary.BigEndian.PutUint16(body[4:], uint16(len(data)))
	return req.Reply(append(body, data...))
}

// ControlReply answers a terminal control request: the status, and for
// a driver control request the mask (StatusSuccess and DriverEcho when
// it is done; StatusBadOp and DriverModeFailed when the driver mode is
// refused, as freevt3k does).
func ControlReply(req Msg, status, mask uint16) Msg {
	body := binary.BigEndian.AppendUint16(nil, status)
	if req.Type == TypDriverCtl {
		body = binary.BigEndian.AppendUint16(body, mask)
	}
	return req.Reply(body)
}

// StatusReply answers req with a status alone: a write completion, the
// terminate reply.
func StatusReply(req Msg, status uint16) Msg {
	return req.Reply(binary.BigEndian.AppendUint16(nil, status))
}

// Break is the client's break (class 6 type 0) on index, with the
// client's own request id.
func Break(id uint16, index uint16) Msg {
	return Msg{Class: ClsApplReq, Type: 0, ID: id, Body: binary.BigEndian.AppendUint16(nil, index)}
}
