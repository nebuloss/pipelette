package termclient

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"sort"
	"strings"

	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/term"
)

// The web terminal in layers, as the server is (docs/ARCHITECTURE.md,
// "Terminal types and device binding"):
//
//   - a client protocol speaks one wire (telnet, SSH, raw TCP, NS/VT),
//     registered by the protocol's name: it carries a byte stream and,
//     where the wire has one, a record channel;
//   - a client device is what the browser's terminal is, chosen by the
//     terminal type's class and family in term.Profiles, never by the
//     protocol: a character terminal passes the stream through to
//     xterm.js, a 3270 or 5250 display runs on the record channel and
//     draws its screen.
//
// Run puts the two together. A protocol knows nothing of 3270 or 5250:
// what a device has to say during the negotiation (its terminal type,
// the device type, environment values) it says in an Identity.

// ClientProtocol is the client side of a wire.
type ClientProtocol interface {
	// Stream relays the terminal t over conn until either side ends,
	// negotiating as a character terminal does: t's TERM and size.
	Stream(ctx context.Context, conn net.Conn, t Term) error
}

// RecordProtocol is a client protocol whose wire carries records (telnet
// with BINARY and EOR).
type RecordProtocol interface {
	ClientProtocol
	// Records opens the record channel on conn for a device that says
	// id. Nothing is read until the channel's Run.
	Records(conn net.Conn, id Identity) Records
}

// Records is a record channel: whole records each way.
type Records interface {
	// Run reads the host until the connection ends, handing its records
	// to Recv and its text to Text, and closes both.
	Run() error
	// Recv gives the host's records, framing removed.
	Recv() <-chan []byte
	// Text gives what the host sends while records are off: a host that
	// refused the terminal says why in text.
	Text() <-chan []byte
	// Send sends one record.
	Send(rec []byte) error
	// DeviceName is the name the host gave the device during the
	// negotiation (the TN3270E LU name); "" for none.
	DeviceName() string
}

// Identity is what a device tells its client protocol for the
// negotiation; the protocol uses what its wire has a place for.
type Identity struct {
	// TermType is the terminal type announced (telnet TERMINAL-TYPE).
	TermType string
	// DeviceType, when set, is the device type asked for where the wire
	// negotiates one (TN3270E, RFC 2355); empty: no such negotiation.
	DeviceType string
	// Environ are the environment values the device gives (telnet
	// NEW-ENVIRON, RFC 1572); nil: the option is refused.
	Environ []EnvVar
}

// EnvVar is one environment value.
type EnvVar struct {
	// User: a user variable (USERVAR); false, a well-known one (VAR).
	User  bool
	Name  string
	Value string
}

// Channels are what a client protocol gives a device on one connection.
type Channels struct {
	proto ClientProtocol
	conn  net.Conn
}

// Stream relays t over the connection (see ClientProtocol.Stream).
func (c Channels) Stream(ctx context.Context, t Term) error {
	return c.proto.Stream(ctx, c.conn, t)
}

// Records opens the record channel; an error when the wire has none.
func (c Channels) Records(id Identity) (Records, error) {
	rp, ok := c.proto.(RecordProtocol)
	if !ok {
		return nil, errNoRecords
	}
	return rp.Records(c.conn, id), nil
}

var errNoRecords = errors.New("termclient: the protocol carries no records")

// ClientDevice is what the browser's terminal is for a class of
// terminal types.
type ClientDevice struct {
	// Records: the device runs on a record channel, so a protocol
	// without one cannot carry it.
	Records bool
	// Run runs the device for the terminal t, of type p (nil for a TERM
	// term.Profiles does not know), on the connection's channels.
	Run func(ctx context.Context, ch Channels, t Term, p term.Profile) error
}

type deviceKey struct {
	class  plugin.TerminalClass
	family plugin.BlockFamily
}

// The registries, filled by init functions.
var (
	protocols = map[string]ClientProtocol{}
	devices   = map[deviceKey]ClientDevice{}
)

// RegisterProtocol adds the client of the server protocol name (a
// plugin.Protocols name). It is called from init.
func RegisterProtocol(name string, p ClientProtocol) {
	if _, dup := protocols[name]; dup || p == nil {
		panic("termclient: protocol " + name + " registered twice or nil")
	}
	protocols[name] = p
}

// RegisterDevice adds the device of the terminal types of class and
// block family (empty: any family the class has no device of its own
// for). It is called from init.
func RegisterDevice(class plugin.TerminalClass, family plugin.BlockFamily, d ClientDevice) {
	k := deviceKey{class, family}
	if _, dup := devices[k]; dup || d.Run == nil {
		panic(fmt.Sprintf("termclient: device %s/%s registered twice or without Run", class, family))
	}
	devices[k] = d
}

// Protocols are the protocols whose servers the terminal drives, by
// name: those that carry a terminal session.
func Protocols() []string {
	out := make([]string, 0, len(protocols))
	for n := range protocols {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// recordProtocols are the protocols with a record channel.
func recordProtocols() []string {
	var out []string
	for _, n := range Protocols() {
		if _, ok := protocols[n].(RecordProtocol); ok {
			out = append(out, n)
		}
	}
	return out
}

// Supports reports whether the terminal can open a session on a server
// of protocol proto.
func Supports(proto string) bool { return slices.Contains(Protocols(), proto) }

// device is the device of terminal type termType: by its class and
// family, else its class alone. A TERM term.Profiles does not know (or
// one turned off) is a character terminal, as a client takes it.
func device(termType string) (ClientDevice, term.Profile, error) {
	p, _ := term.Lookup(termType)
	m := plugin.TerminalMeta{Class: plugin.ClassStream}
	if p != nil {
		m = p.Device()
	}
	var family plugin.BlockFamily
	if m.Block != nil {
		family = m.Block.Family
	}
	if d, ok := devices[deviceKey{m.Class, family}]; ok {
		return d, p, nil
	}
	if d, ok := devices[deviceKey{m.Class, ""}]; ok {
		return d, p, nil
	}
	return ClientDevice{}, nil, fmt.Errorf("the web terminal cannot be %s: no device for a %s terminal", termType, m.Class)
}

// Check reports why the terminal could not be termType on a server of
// protocol proto: no client for the protocol, no device for the type,
// or a block device on a wire without records.
func Check(proto, termType string) error {
	_, err := bind(proto, termType)
	return err
}

func bind(proto, termType string) (binding, error) {
	cp, ok := protocols[proto]
	if !ok {
		return binding{}, fmt.Errorf("the web terminal has no %s client", proto)
	}
	d, p, err := device(termType)
	if err != nil {
		return binding{}, err
	}
	if _, records := cp.(RecordProtocol); d.Records && !records {
		return binding{}, fmt.Errorf("%s is a block terminal: it runs on a protocol that carries records (%s), and %s carries none",
			termType, strings.Join(recordProtocols(), ", "), proto)
	}
	return binding{cp, d, p}, nil
}

type binding struct {
	proto  ClientProtocol
	device ClientDevice
	prof   term.Profile
}
