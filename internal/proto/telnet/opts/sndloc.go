package opts

import (
	"encoding/binary"
	"net"
	"strconv"

	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/proto/telnet"
)

// SEND-LOCATION (RFC 779): the client that will send its location sends
// IAC SB SEND-LOCATION <text> IAC SE, unasked. The server asks DO and
// records the text as the fact telnet.send-location.value. TTerm can send
// a string, or its IP address in hexadecimal or decimal: those are also
// read as an address (telnet.send-location.ip).
func init() {
	telnet.Register(plugin.Info{
		Name:     "send-location",
		Summary:  "the client's location, recorded (an IP address in hex or decimal is decoded)",
		Specs:    []plugin.Spec{{ID: "RFC 779", Title: "Telnet Send-Location Option"}},
		Maturity: plugin.Experimental,
	}, telnet.Option{
		Code:      telnet.OptSendLoc,
		Aliases:   []string{"sndloc"},
		OfferHim:  true,
		AcceptHim: true,
		Default:   true,
		New:       func(c *telnet.Conn) telnet.Handler { return &sndloc{c: c} },
	})
}

type sndloc struct{ c *telnet.Conn }

func (s *sndloc) Changed(telnet.Side, bool) {}

func (s *sndloc) Sub(data []byte) {
	if !s.c.Enabled(telnet.Him, telnet.OptSendLoc) {
		return
	}
	v, ok := nvtName(data, 256)
	if !ok || v == "" {
		s.c.Log().Warn("Received a malformed telnet location", "value", string(data))
		return
	}
	s.c.Log().Info("Received the telnet client's location", "location", v)
	s.c.SetFact("send-location.value", v)
	if ip := locationIP(v); ip != nil {
		s.c.SetFact("send-location.ip", ip.String())
	}
}

// locationIP reads an IPv4 address written as 8 hexadecimal digits
// (0A000001) or as a decimal number (167772161); nil otherwise.
func locationIP(v string) net.IP {
	var n uint64
	var err error
	switch {
	case len(v) == 8 && isHex(v):
		n, err = strconv.ParseUint(v, 16, 32)
	case len(v) >= 7 && len(v) <= 10 && isDigits(v):
		n, err = strconv.ParseUint(v, 10, 32)
	default:
		return nil
	}
	if err != nil {
		return nil
	}
	ip := make(net.IP, 4)
	binary.BigEndian.PutUint32(ip, uint32(n))
	return ip
}

func isHex(s string) bool {
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

func isDigits(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
