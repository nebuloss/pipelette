package telnet

import (
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/nebuloss/pipelette/internal/plugin"
)

// Side is one direction of an option (RFC 1143's "us" and "him").
type Side uint8

const (
	// Us is the server performing the option (it sends WILL, the
	// client DO).
	Us Side = iota
	// Him is the client performing the option (the server sends DO).
	Him
)

func (s Side) String() string {
	if s == Us {
		return "server"
	}
	return "client"
}

// Option is a telnet option an extension implements. Each option is a
// file in opts/ that calls Register from its init.
type Option struct {
	// Code is the option code (IANA "Telnet Options").
	Code byte
	// Aliases are other spellings accepted in the listener's "offer"
	// list (case does not matter): "ttype" for "terminal-type".
	Aliases []string
	// OfferUs and OfferHim say what the server asks for when the option
	// is offered: WILL (we perform it) and/or DO (the client does).
	OfferUs, OfferHim bool
	// AcceptUs and AcceptHim say whether the server agrees when the
	// client asks first (DO, WILL). An offered side is always accepted.
	AcceptUs, AcceptHim bool
	// Default puts the option in the offer list when the listener does
	// not set one.
	Default bool
	// Refused options are never enabled (RFC 855 refusal); the refusal
	// is logged at info level with the reason. They exist to be listed
	// and logged by name; they cannot be offered.
	Refused string
	// New builds the per-connection state; nil means none.
	New func(c *Conn) Handler
}

// Handler is one connection's state for one option. Its methods are
// called one at a time, with the negotiation lock held: they must not
// block, and use the Conn methods to answer.
type Handler interface {
	// Changed reports the option becoming enabled or disabled on one
	// side. Per RFC 1143, an option is enabled exactly when its state
	// is YES.
	Changed(side Side, on bool)
	// Sub receives IAC SB <code> data IAC SE (IAC IAC undoubled), when
	// the option is enabled on at least one side (RFC 855).
	Sub(data []byte)
}

// Busy is implemented by handlers still exchanging their first
// subnegotiations (TERMINAL-TYPE cycling, NEW-ENVIRON waiting for IS).
// The server waits for them, up to the negotiation timeout, before the
// login prompt.
type Busy interface{ Busy() bool }

// Idler is implemented by handlers that act when the program waits for
// input: telling the client about mode changes (LINEMODE, flow control).
type Idler interface{ Idle() }

// Observer is implemented by handlers that depend on another option's
// negotiation (ENVIRON waits to see whether NEW-ENVIRON is refused). It
// is called after every state change of any option, refusals included.
type Observer interface {
	Observe(code byte, side Side, state QState)
}

// Options is the telnet option registry, keyed by name.
var Options = plugin.NewRegistry[Option]("telnet option")

var (
	idxMu   sync.RWMutex
	byCode  = map[byte]string{}
	byAlias = map[string]string{}
)

func init() { plugin.AddLister(Options) }

// Register adds an option. info.Summary is prefixed with the option code
// so `pipelette list` shows it. It panics on a duplicate name, alias or
// code: programming errors found at start-up.
func Register(info plugin.Info, o Option) {
	info.Summary = fmt.Sprintf("option %d: %s", o.Code, info.Summary)
	if o.Refused != "" && (o.OfferUs || o.OfferHim || o.AcceptUs || o.AcceptHim || o.Default) {
		panic(fmt.Sprintf("telnet: option %s is refused but offered or accepted", info.Name))
	}
	idxMu.Lock()
	defer idxMu.Unlock()
	if n, dup := byCode[o.Code]; dup {
		panic(fmt.Sprintf("telnet: option code %d registered by %s and %s", o.Code, n, info.Name))
	}
	for _, a := range o.Aliases {
		a = strings.ToLower(a)
		if _, dup := byAlias[a]; dup {
			panic(fmt.Sprintf("telnet: alias %q registered twice", a))
		}
	}
	Options.Register(info, o)
	byCode[o.Code] = info.Name
	byAlias[info.Name] = info.Name
	for _, a := range o.Aliases {
		byAlias[strings.ToLower(a)] = info.Name
	}
}

// LookupName finds an option by name or alias, ignoring case.
func LookupName(name string) (Option, plugin.Info, error) {
	idxMu.RLock()
	n, ok := byAlias[strings.ToLower(strings.TrimSpace(name))]
	idxMu.RUnlock()
	if !ok {
		n = name
	}
	return Options.Lookup(n)
}

// LookupCode finds an option by code.
func LookupCode(code byte) (Option, plugin.Info, bool) {
	idxMu.RLock()
	n, ok := byCode[code]
	idxMu.RUnlock()
	if !ok {
		return Option{}, plugin.Info{}, false
	}
	o, info, err := Options.Lookup(n)
	return o, info, err == nil
}

// OptionName is the registered name of a code, or its number.
func OptionName(code byte) string {
	idxMu.RLock()
	defer idxMu.RUnlock()
	if n, ok := byCode[code]; ok {
		return n
	}
	return fmt.Sprintf("option-%d", code)
}

// DefaultOffer lists the options with Default set, in code order.
func DefaultOffer() []string {
	idxMu.RLock()
	codes := make([]int, 0, len(byCode))
	for c := range byCode {
		codes = append(codes, int(c))
	}
	idxMu.RUnlock()
	sort.Ints(codes)
	var out []string
	for _, c := range codes {
		if o, info, ok := LookupCode(byte(c)); ok && o.Default {
			out = append(out, info.Name)
		}
	}
	return out
}
