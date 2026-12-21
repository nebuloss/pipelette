package control

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"syscall"

	"github.com/nebuloss/pipelette/internal/plugin"
)

// PortCheck is what the admin UI says about an address while it is typed,
// before anything is saved: whether a server can listen there, who holds
// it if not, and a port that is free.
type PortCheck struct {
	// Addr is the address checked, Port its port.
	Addr string `json:"addr"`
	Port int    `json:"port"`
	// Free: no enabled server is set on it and nothing else on the host
	// holds it. A server switched off on it (Servers) does not make it
	// taken, but both cannot run at once.
	Free bool `json:"free"`
	// Servers are the other stored servers on this port whose interface
	// overlaps (the same address, or either on every interface).
	Servers []PortUser `json:"servers"`
	// Host: something outside pipelette's servers listens there (the bind
	// test failed with "address already in use").
	Host bool `json:"host"`
	// Error is why the bind test failed otherwise (no right to a port
	// below 1024, an address this machine does not have); free then
	// means only that nobody holds it.
	Error string `json:"error,omitempty"`
	// Suggestion is the next port a server could open on here, when this
	// one is taken, cannot be opened or is set for a server switched off;
	// 0 otherwise.
	Suggestion int `json:"suggestion,omitempty"`
	// Taken are the other ports held near this one (PortWindow on each
	// side), by a server (named) or by the host (no name).
	Taken []TakenPort `json:"taken"`
}

// PortUser is a stored server on a port.
type PortUser struct {
	ID    int64  `json:"id"`
	UID   string `json:"uid"`
	Name  string `json:"name"`
	Addr  string `json:"addr"`
	State State  `json:"state"`
}

// TakenPort is a port held near the one checked.
type TakenPort struct {
	Port int `json:"port"`
	// Server is the name of the server set on it; empty: the host.
	Server string `json:"server,omitempty"`
	UID    string `json:"uid,omitempty"`
}

// PortWindow is how far on each side of a checked port Taken looks.
const PortWindow = 10

// maxTries bounds the search for a suggestion.
const maxTries = 2000

// CheckPort says whether a server could listen on addr ("host:port", the
// host empty for every interface). ignore is the server being edited (0:
// none): its own port is not taken from its point of view, and a bind
// failing because it runs there is not a clash. proto, if known, gives
// where a suggestion starts for a port below 1024: its usual test port
// (plugin.ServerMeta.Port).
//
// It tests the host by listening on the address and closing at once:
// a local bind, nothing is sent anywhere.
func (c *Control) CheckPort(ctx context.Context, addr string, ignore int64, proto string) (PortCheck, error) {
	host, ps, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return PortCheck{}, invalid(fmt.Errorf("addr: %w", err))
	}
	port, err := strconv.Atoi(ps)
	if err != nil || port < 0 || port > 65535 {
		return PortCheck{}, invalid(fmt.Errorf("addr: the port is a number from 0 to 65535"))
	}
	views, err := c.Listeners(ctx)
	if err != nil {
		return PortCheck{}, err
	}
	type held struct {
		v    ListenerView
		host string
		port int
	}
	var others []held
	var self *held
	for _, v := range views {
		h, p, ok := portOf(v)
		if !ok {
			continue
		}
		if v.ID == ignore {
			self = &held{v, h, p}
			continue
		}
		others = append(others, held{v, h, p})
	}
	// on lists the other servers on port p whose interface overlaps.
	on := func(p int) []held {
		var out []held
		for _, o := range others {
			if o.port == p && hostsOverlap(host, o.host) {
				out = append(out, o)
			}
		}
		return out
	}
	// hostHolds: the bind fails as in use, and no running server of
	// pipelette (the one edited included) explains it.
	hostHolds := func(p int, bindErr error, users []held) bool {
		if !errors.Is(bindErr, syscall.EADDRINUSE) {
			return false
		}
		for _, u := range users {
			if u.v.State == Running {
				return false
			}
		}
		return self == nil || self.v.State != Running || self.port != p || !hostsOverlap(host, self.host)
	}

	out := PortCheck{Addr: net.JoinHostPort(host, ps), Port: port, Free: true, Servers: []PortUser{}, Taken: []TakenPort{}}
	if port == 0 {
		return out, nil // the system chooses a free one when it opens
	}
	users := on(port)
	for _, u := range users {
		out.Servers = append(out.Servers, PortUser{ID: u.v.ID, UID: u.v.UID, Name: u.v.Name, Addr: u.v.Addr, State: u.v.State})
		if u.v.Enabled {
			out.Free = false
		}
	}
	berr := bindTest(ctx, host, port)
	switch {
	case berr == nil:
	case hostHolds(port, berr, users):
		out.Host, out.Free = true, false
	case errors.Is(berr, syscall.EADDRINUSE):
	default:
		out.Error = bindMessage(berr)
	}

	// usable: a port a new server could open on here, now and later.
	// The edited server's own port is usable: it moves off it as it opens.
	usable := func(p int) bool {
		if len(on(p)) > 0 {
			return false
		}
		err := bindTest(ctx, host, p)
		return err == nil || errors.Is(err, syscall.EADDRINUSE) && !hostHolds(p, err, nil)
	}
	if !out.Free || out.Error != "" || len(out.Servers) > 0 {
		from := port + 1
		if port < 1024 {
			from = 1024
			if info, ok := plugin.Protocols.Info(proto); ok && info.Server != nil && info.Server.Port > 0 {
				from = info.Server.Port
			}
		}
		for p, n := from, 0; p <= 65535 && n < maxTries; p, n = p+1, n+1 {
			if usable(p) {
				out.Suggestion = p
				break
			}
		}
	}

	for p := max(1, port-PortWindow); p <= min(65535, port+PortWindow); p++ {
		if p == port {
			continue
		}
		if us := on(p); len(us) > 0 {
			out.Taken = append(out.Taken, TakenPort{Port: p, Server: us[0].v.Name, UID: us[0].v.UID})
			continue
		}
		if err := bindTest(ctx, host, p); hostHolds(p, err, nil) {
			out.Taken = append(out.Taken, TakenPort{Port: p})
		}
	}
	sort.Slice(out.Taken, func(i, j int) bool { return out.Taken[i].Port < out.Taken[j].Port })
	return out, nil
}

// portOf is where a stored server is: its configured host, and the port
// it holds (the bound one while it runs, which says the port the system
// chose for port 0). A server on port 0 that does not run holds none.
func portOf(v ListenerView) (string, int, bool) {
	host, ps, err := net.SplitHostPort(v.Addr)
	if err != nil {
		return "", 0, false
	}
	if v.State == Running && v.Bound != "" {
		if _, bp, err := net.SplitHostPort(v.Bound); err == nil {
			ps = bp
		}
	}
	p, err := strconv.Atoi(ps)
	if err != nil || p == 0 {
		return "", 0, false
	}
	return host, p, true
}

// hostsOverlap reports whether two listening hosts can clash on a port:
// the same address, or either on every interface.
func hostsOverlap(a, b string) bool {
	if wildcard(a) || wildcard(b) {
		return true
	}
	ia, ib := hostIPs(a), hostIPs(b)
	for _, x := range ia {
		for _, y := range ib {
			if x.Equal(y) {
				return true
			}
		}
	}
	return len(ia) == 0 && len(ib) == 0 && strings.EqualFold(a, b)
}

func wildcard(h string) bool {
	h = strings.Trim(h, "[]")
	return h == "" || h == "0.0.0.0" || h == "::"
}

// hostIPs is a host as addresses, without asking a resolver: an IP, or
// localhost as both loopbacks. Another name is compared as written.
func hostIPs(h string) []net.IP {
	h = strings.Trim(h, "[]")
	if strings.EqualFold(h, "localhost") {
		return []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback}
	}
	if ip := net.ParseIP(h); ip != nil {
		return []net.IP{ip}
	}
	return nil
}

// bindTest listens on host:port over TCP, as the transports do, and
// closes at once.
func bindTest(ctx context.Context, host string, port int) error {
	var lc net.ListenConfig
	l, err := lc.Listen(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return err
	}
	return l.Close()
}

// bindMessage is the system's reason, without the "listen tcp ...:"
// prefix the UI already says.
func bindMessage(err error) string {
	var op *net.OpError
	if errors.As(err, &op) && op.Err != nil {
		var se interface{ Unwrap() error }
		if errors.As(op.Err, &se) {
			if inner := se.Unwrap(); inner != nil {
				return inner.Error()
			}
		}
		return op.Err.Error()
	}
	return err.Error()
}
