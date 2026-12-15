package tn3270

import (
	"fmt"
	"regexp"
	"strings"
	"sync/atomic"

	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/proto/telnet"
)

// TN3270E (RFC 2355): the server asks DO TN3270E; a client that agrees
// is sent SEND DEVICE-TYPE, asks for a device type (and an LU name, or a
// printer's association), then for functions. Data then goes in records
// with a five-byte header.
func init() {
	telnet.Register(plugin.Info{
		Name:     "tn3270e",
		Summary:  "TN3270E: device type, LU name and functions for 3270 terminals and printers",
		Specs:    []plugin.Spec{{ID: "RFC 2355", Title: "TN3270 Enhancements"}},
		Maturity: plugin.Experimental,
	}, telnet.Option{
		Code:      telnet.OptTN3270E,
		OfferHim:  true,
		AcceptHim: true,
		Default:   true,
		New:       func(c *telnet.Conn) telnet.Handler { return &e3270{c: c} },
	})
}

// RFC 2355 section 8 codes.
const (
	eAssociate  = 0
	eConnect    = 1
	eDeviceType = 2
	eFunctions  = 3
	eIs         = 4
	eReason     = 5
	eReject     = 6
	eRequest    = 7
	eSend       = 8

	reasonInvName       = 3
	reasonInvDeviceType = 4

	fnBindImage     = 0
	fnDataStreamCtl = 1
	fnResponses     = 2
	fnSCSCtlCodes   = 3
	fnSysreq        = 4
)

var fnNames = []string{"BIND-IMAGE", "DATA-STREAM-CTL", "RESPONSES", "SCS-CTL-CODES", "SYSREQ"}

// Data types of the TN3270E header.
const (
	dt3270    = 0x00
	dtSCS     = 0x01
	dtResp    = 0x02
	dtNVT     = 0x05
	dtPrinEOJ = 0x08
)

// deviceTypes are the device types served: 3278/3279 models 2 to 5 (-E:
// extended, Query Replies), the dynamic size, and the 3287 printer.
var deviceTypeRE = regexp.MustCompile(`^IBM-(327[89]-[2-5](-E)?|DYNAMIC|3287-1)$`)

var luRE = regexp.MustCompile(`^[A-Z0-9@#$]{1,8}$`)

var luSeq atomic.Uint32

// e3270 is one connection's TN3270E state.
type e3270 struct {
	c         *telnet.Conn
	device    string // agreed device type
	name      string // the LU (or associated printer) name given
	functions []byte
	asked     bool // SEND DEVICE-TYPE sent
	devDone   bool
	fnDone    bool
	refused   bool
}

func (e *e3270) Changed(side telnet.Side, on bool) {
	if side != telnet.Him {
		return
	}
	if !on {
		e.refused = true
		return
	}
	e.asked = true
	e.c.SendSub(telnet.OptTN3270E, eSend, eDeviceType)
}

// Busy until the device type and the functions are agreed.
func (e *e3270) Busy() bool {
	return e.c.Enabled(telnet.Him, telnet.OptTN3270E) && !e.refused && !(e.devDone && e.fnDone)
}

func (e *e3270) Sub(data []byte) {
	if len(data) < 2 {
		return
	}
	switch {
	case data[0] == eDeviceType && data[1] == eRequest:
		e.deviceRequest(data[2:])
	case data[0] == eFunctions && data[1] == eRequest:
		e.functionsRequest(data[2:])
	case data[0] == eFunctions && data[1] == eIs:
		// The client took our counter-proposal.
		e.functions = append([]byte(nil), data[2:]...)
		e.fnDone = true
		e.fact()
	default:
		e.c.Log().Debug("Ignored a TN3270E subnegotiation", "data", fmt.Sprintf("% x", data))
	}
}

// deviceRequest: <device-type> [CONNECT <name> | ASSOCIATE <name>].
func (e *e3270) deviceRequest(b []byte) {
	typ, rest := b, []byte(nil)
	for i, x := range b {
		if x == eConnect || x == eAssociate {
			typ, rest = b[:i], b[i:]
			break
		}
	}
	device := strings.ToUpper(string(typ))
	if !deviceTypeRE.MatchString(device) {
		e.c.Log().Info("Refused a TN3270E device type", "device_type", device)
		e.c.SendSub(telnet.OptTN3270E, eDeviceType, eReject, eReason, reasonInvDeviceType)
		return
	}
	name := ""
	if len(rest) > 0 {
		name = strings.ToUpper(string(rest[1:]))
		if !luRE.MatchString(name) {
			e.c.Log().Info("Refused a TN3270E LU name", "name", name)
			e.c.SendSub(telnet.OptTN3270E, eDeviceType, eReject, eReason, reasonInvName)
			return
		}
		if rest[0] == eAssociate {
			e.c.SetFact("tn3270e.associate", name)
		}
	}
	if name == "" {
		name = fmt.Sprintf("PIPE%04d", luSeq.Add(1)%10000)
	}
	e.device, e.name, e.devDone = device, name, true
	reply := append([]byte{eDeviceType, eIs}, device...)
	reply = append(append(reply, eConnect), name...)
	e.c.SendSub(telnet.OptTN3270E, reply...)
	e.c.Log().Info("Agreed a TN3270E device type", "device_type", device, "lu", name)
	e.fact()
}

// serves are the functions the server takes: RESPONSES (it answers
// positive responses), SCS-CTL-CODES for printers, SYSREQ (logged).
func (e *e3270) serves(f byte) bool {
	switch f {
	case fnResponses, fnSysreq:
		return true
	case fnSCSCtlCodes:
		return strings.HasPrefix(e.device, "IBM-3287")
	}
	return false
}

func (e *e3270) functionsRequest(asked []byte) {
	var keep []byte
	for _, f := range asked {
		if e.serves(f) {
			keep = append(keep, f)
		}
	}
	if len(keep) == len(asked) {
		e.functions, e.fnDone = keep, true
		e.c.SendSub(telnet.OptTN3270E, append([]byte{eFunctions, eIs}, keep...)...)
		e.fact()
		return
	}
	// RFC 2355 7.2: a counter-proposal; the client answers IS (or asks
	// again).
	e.c.SendSub(telnet.OptTN3270E, append([]byte{eFunctions, eRequest}, keep...)...)
}

func (e *e3270) fact() {
	e.c.SetFact("tn3270e.device-type", e.device)
	e.c.SetFact("tn3270e.lu", e.name)
	e.c.SetFact("tn3270e.functions", e.FunctionNames())
}

// FunctionNames lists the agreed functions.
func (e *e3270) FunctionNames() string {
	var n []string
	for _, f := range e.functions {
		if int(f) < len(fnNames) {
			n = append(n, fnNames[f])
		} else {
			n = append(n, fmt.Sprint(f))
		}
	}
	return strings.Join(n, " ")
}

func (e *e3270) has(f byte) bool {
	for _, x := range e.functions {
		if x == f {
			return true
		}
	}
	return false
}

// agreed: TN3270E mode is on (device type agreed, client WILL).
func (e *e3270) agreed() bool {
	return e.c.Enabled(telnet.Him, telnet.OptTN3270E) && e.devDone
}
