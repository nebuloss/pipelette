package admin

import (
	"net"
	"net/http"
	"sort"
)

// netInterface is one of the machine's network interfaces, for the
// server editor's interface choice: a server listens on all of them
// (reachable from outside) or on one address of one.
type netInterface struct {
	Name     string   `json:"name"`
	Loopback bool     `json:"loopback"`
	Up       bool     `json:"up"`
	Addrs    []string `json:"addrs"` // IPv4 first, without the prefix length
}

// interfaces answers GET /api/interfaces.
func (a *Admin) interfaces(w http.ResponseWriter, r *http.Request) error {
	ifs, err := net.Interfaces()
	if err != nil {
		return err
	}
	out := []netInterface{}
	for _, ifc := range ifs {
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		n := netInterface{Name: ifc.Name, Loopback: ifc.Flags&net.FlagLoopback != 0, Up: ifc.Flags&net.FlagUp != 0}
		for _, ad := range addrs {
			ipn, ok := ad.(*net.IPNet)
			if !ok || ipn.IP.IsLinkLocalUnicast() {
				continue // fe80::: only with a zone, no use to listen on
			}
			n.Addrs = append(n.Addrs, ipn.IP.String())
		}
		sort.SliceStable(n.Addrs, func(i, j int) bool {
			return net.ParseIP(n.Addrs[i]).To4() != nil && net.ParseIP(n.Addrs[j]).To4() == nil
		})
		if len(n.Addrs) > 0 {
			out = append(out, n)
		}
	}
	return writeJSON(w, http.StatusOK, out)
}
