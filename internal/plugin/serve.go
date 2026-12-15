package plugin

import (
	"errors"
	"fmt"
	"strings"
)

// ServerGroup is a family of protocols, as the admin UI lists them under
// a heading when a server is added. The set is fixed: a new protocol
// joins one of these.
type ServerGroup string

const (
	// ServeTerminal: interactive sessions on a terminal, signed in, that
	// run an emulation (SSH, telnet, NS/VT, raw TCP).
	ServeTerminal ServerGroup = "terminal"
	// ServeFile: file transfer on the in-memory files (FTP).
	ServeFile ServerGroup = "file"
	// ServeProxy: proxies whose tunnels reach pipelette's own servers
	// (SOCKS, HTTP CONNECT).
	ServeProxy ServerGroup = "proxy"
	// ServeService: the small services of RFC 862 to 868, no sign-in.
	ServeService ServerGroup = "service"
)

// ServerGroupInfo is a group with its heading, for the admin UI.
type ServerGroupInfo struct {
	ID      ServerGroup `json:"id"`
	Title   string      `json:"title"`
	Summary string      `json:"summary"`
}

// ServerGroups are the groups in the order the admin UI shows them: the
// terminal sessions pipelette is for first, the small services last.
var ServerGroups = []ServerGroupInfo{
	{ServeTerminal, "Remote terminals", "interactive sessions: a sign-in, then an emulation on the terminal"},
	{ServeFile, "File transfer", "files sent and received on the in-memory test tree"},
	{ServeProxy, "Proxies", "tunnels a client's proxy setting opens to pipelette's own servers"},
	{ServeService, "Small services", "the early Internet's test services (RFC 862 to 868), no sign-in"},
}

func (g ServerGroup) valid() bool {
	for _, i := range ServerGroups {
		if i.ID == g {
			return true
		}
	}
	return false
}

// ServerMeta says, for a protocol, how the admin UI offers its servers:
// what it calls them, where it lists them, the port it suggests.
type ServerMeta struct {
	// Title names the protocol to people: "Telnet", "HP NS/VT",
	// "Character generator".
	Title string      `json:"title"`
	Group ServerGroup `json:"group"`
	// Port is the port suggested for a new server: a usual test port,
	// above 1023 so no privilege is needed.
	Port int `json:"port"`
	// Emulation: its connections are terminal sessions that run an
	// emulation (a backend) on a terminal type, so a server's emulation
	// and terminal type apply.
	Emulation bool `json:"emulation,omitempty"`
	// ReportsTerm: the protocol tells the server the client's terminal
	// type (telnet TERMINAL-TYPE, SSH pty-req), so a server's type is
	// only a default the client overrides unless forced. False: every
	// session gets the server's type.
	ReportsTerm bool `json:"reports_term,omitempty"`
	// Term is the terminal type a new server starts with when the
	// protocol never says what the terminal is (NS/VT: hp2392); empty:
	// the server's default (vt100). A term.Profiles name.
	Term string `json:"term,omitempty"`
	// Terminal: the admin UI's terminal opens sessions on its servers
	// (package termclient has a client for it).
	Terminal bool `json:"terminal,omitempty"`
	// TerminalHint, for a protocol the admin terminal opens, says what its
	// keys do there when it is worth saying (NS/VT's break key); a text
	// from the protocol's res/.
	TerminalHint string `json:"terminal_hint,omitempty"`
}

// Validate checks the metadata is complete.
func (m ServerMeta) Validate() error {
	if strings.TrimSpace(m.Title) == "" {
		return errors.New("server metadata without a title")
	}
	if !m.Group.valid() {
		return fmt.Errorf("server metadata: unknown group %q", m.Group)
	}
	if m.Port < 1 || m.Port > 65535 {
		return fmt.Errorf("server metadata: port %d not in 1-65535", m.Port)
	}
	if m.ReportsTerm && !m.Emulation {
		return errors.New("server metadata: reports a terminal type without an emulation")
	}
	if m.Term != "" {
		if !m.Emulation {
			return errors.New("server metadata: a terminal type without an emulation")
		}
		if !nameRE.MatchString(m.Term) {
			return fmt.Errorf("server metadata: invalid terminal type %q", m.Term)
		}
	}
	if m.Terminal && !m.Emulation {
		return errors.New("server metadata: an admin terminal without an emulation")
	}
	if m.TerminalHint != "" && !m.Terminal {
		return errors.New("server metadata: a terminal hint without the admin terminal")
	}
	return nil
}

// requireServer is the protocols' own check: every protocol says how its
// servers are offered.
func requireServer(i Info) error {
	if i.Server == nil {
		return errors.New("protocol without server metadata")
	}
	return nil
}

func init() {
	Protocols.require = requireServer
}
