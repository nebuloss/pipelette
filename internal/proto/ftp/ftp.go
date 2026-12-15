// Package ftp is an FTP server (RFC 959, with RFC 1123 4.1, RFC 2389
// FEAT/OPTS, RFC 2428 EPSV and RFC 3659 SIZE, MDTM, REST STREAM and
// MLST/MLSD) on the session's in-memory files: every session has its own
// copy of the test tree, and nothing reaches the host's disk.
//
// Data connections are passive only: PASV and EPSV listen for exactly one
// incoming connection, from the control connection's address. PORT and
// EPRT are refused, since pipelette opens no outgoing connection. No
// FTPS.
package ftp

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/nebuloss/pipelette/internal/plugin"
)

// Options are the listener's "options".
type Options struct {
	// Anonymous lets USER anonymous (or ftp) sign in with any password,
	// as "anonymous", without an account.
	Anonymous bool `json:"anonymous,omitempty"`
	// PassivePorts is "first-last" (or one port); empty: any free port.
	PassivePorts string `json:"passive_ports,omitempty"`
	// PassiveAddress is the IPv4 address the PASV reply announces (NAT);
	// empty: the control connection's local address.
	PassiveAddress string `json:"passive_address,omitempty"`
	// IdleSeconds closes a signed-in control connection that sent no
	// command for this long, outside transfers (RFC 1123 4.1.3.2); 0:
	// never. Default DefaultIdle.
	IdleSeconds int `json:"idle_seconds"`
}

// DefaultIdle is the idle timeout, in seconds: RFC 1123 4.1.3.2 asks for
// at least 5 minutes.
const DefaultIdle = 900

//go:embed res/options.json
var optionsJSON []byte

//go:embed res/account.json
var accountJSON []byte

// Texts the client sees: the 220 banner and the 214 help.
var (
	//go:embed res/text/welcome.txt
	welcomeText string
	//go:embed res/text/help.txt
	helpText string
)

func init() {
	plugin.Protocols.Register(plugin.Info{
		Name:    "ftp",
		Summary: "FTP server on the in-memory files, passive data connections only",
		Specs: []plugin.Spec{
			{ID: "RFC 959", Title: "File Transfer Protocol (FTP)"},
			{ID: "RFC 1123", Title: "Requirements for Internet Hosts -- Application and Support (4.1, FTP)"},
			{ID: "RFC 2389", Title: "Feature negotiation mechanism for the File Transfer Protocol"},
			{ID: "RFC 2428", Title: "FTP Extensions for IPv6 and NATs"},
			{ID: "RFC 3659", Title: "Extensions to FTP"},
			{ID: "RFC 2640", Title: "Internationalization of the File Transfer Protocol (UTF-8 path names)"},
		},
		Maturity: plugin.Experimental,
		Options:  plugin.MustFields(optionsJSON),
		Auth:     []plugin.AuthMethod{plugin.AuthPassword},
		Account:  plugin.MustAccountForm(accountJSON, nil),
		Server:   &plugin.ServerMeta{Title: "FTP", Group: plugin.ServeFile, Port: 2121},
	}, New)
}

type handler struct {
	o Options
	// ports is the passive range; zero: any.
	lo, hi int
	pasvIP net.IP
	env    plugin.Env
}

// New builds an FTP handler.
func New(raw json.RawMessage, env plugin.Env) (plugin.Handler, error) {
	o := Options{IdleSeconds: DefaultIdle}
	if err := plugin.DecodeOptions(raw, &o); err != nil {
		return nil, err
	}
	if o.IdleSeconds < 0 {
		return nil, fmt.Errorf("idle_seconds %d: 0 (never) or more", o.IdleSeconds)
	}
	h := &handler{o: o, env: env}
	var err error
	if h.lo, h.hi, err = parsePorts(o.PassivePorts); err != nil {
		return nil, err
	}
	if o.PassiveAddress != "" {
		ip := net.ParseIP(o.PassiveAddress)
		if ip == nil || ip.To4() == nil {
			return nil, fmt.Errorf("passive_address %q: an IPv4 address", o.PassiveAddress)
		}
		h.pasvIP = ip.To4()
	}
	return h, nil
}

// parsePorts reads "first-last" or one port.
func parsePorts(s string) (int, int, error) {
	if s == "" {
		return 0, 0, nil
	}
	a, b, ok := strings.Cut(s, "-")
	if !ok {
		b = a
	}
	lo, err1 := strconv.Atoi(strings.TrimSpace(a))
	hi, err2 := strconv.Atoi(strings.TrimSpace(b))
	if err := errors.Join(err1, err2); err != nil || lo < 1 || hi > 65535 || lo > hi {
		return 0, 0, fmt.Errorf("passive_ports %q: first-last, between 1 and 65535", s)
	}
	return lo, hi, nil
}
