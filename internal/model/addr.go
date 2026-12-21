package model

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
)

// A listener's addresses: one "host:port" each, the host empty for every
// interface. A server listens on all of them at once (Listener.Addrs).

// normalAddrs reconciles Addr and Addrs: Addrs is the list, Addr its
// first, kept for the clients that know only one address. A listener
// given only Addr gets it as its one address; only Addrs, Addr follows.
// Both given and disagreeing are kept as they are, for Validate to say.
func (l *Listener) normalAddrs() {
	l.Addr = strings.TrimSpace(l.Addr)
	var out []string
	for _, a := range l.Addrs {
		if a = strings.TrimSpace(a); a != "" {
			out = append(out, a)
		}
	}
	l.Addrs = out
	switch {
	case len(l.Addrs) == 0 && l.Addr != "":
		l.Addrs = []string{l.Addr}
	case len(l.Addrs) > 0 && l.Addr == "":
		l.Addr = l.Addrs[0]
	}
}

// checkAddrs reports addresses that cannot be listened on and two of the
// server's own that overlap (AddrsOverlap): the second would fail.
func (l Listener) checkAddrs() error {
	if len(l.Addrs) == 0 {
		return errors.New("addr is required")
	}
	if l.Addr != l.Addrs[0] {
		return fmt.Errorf("addr %q is not the first of addrs (%s): send one or the other", l.Addr, strings.Join(l.Addrs, ", "))
	}
	var errs []error
	for i, a := range l.Addrs {
		if _, _, err := SplitAddr(a); err != nil {
			errs = append(errs, err)
			continue
		}
		for _, b := range l.Addrs[:i] {
			if AddrsOverlap(a, b) {
				errs = append(errs, fmt.Errorf("addrs: %s and %s overlap (the same port on the same interface, or one on every interface)", b, a))
			}
		}
	}
	return errors.Join(errs...)
}

// SplitAddr is an address's host and port; the port a number from 0 to
// 65535.
func SplitAddr(addr string) (host string, port int, err error) {
	host, ps, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return "", 0, fmt.Errorf("addr %q: %w", addr, err)
	}
	port, err = strconv.Atoi(ps)
	if err != nil || port < 0 || port > 65535 {
		return "", 0, fmt.Errorf("addr %q: the port is a number from 0 to 65535", addr)
	}
	return host, port, nil
}

// AddrsOverlap reports whether two addresses would clash: the same port
// (not 0, which the system picks) on overlapping hosts (HostsOverlap).
func AddrsOverlap(a, b string) bool {
	ha, pa, err := SplitAddr(a)
	if err != nil {
		return false
	}
	hb, pb, err := SplitAddr(b)
	if err != nil {
		return false
	}
	return pa != 0 && pa == pb && HostsOverlap(ha, hb)
}

// HostsOverlap reports whether two listening hosts can clash on a port:
// the same address, or either on every interface. localhost is both
// loopbacks; another name is compared as written, no resolver asked.
func HostsOverlap(a, b string) bool {
	if Wildcard(a) || Wildcard(b) {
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

// Wildcard: a host that means every interface.
func Wildcard(h string) bool {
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

// AddrList is every address: Addrs, else Addr alone, for a listener
// not normalized.
func (l Listener) AddrList() []string {
	if len(l.Addrs) > 0 {
		return l.Addrs
	}
	if l.Addr != "" {
		return []string{l.Addr}
	}
	return nil
}
