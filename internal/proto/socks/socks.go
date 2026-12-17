// Package socks is a SOCKS proxy server: SOCKS4, SOCKS4A and SOCKS5 (RFC
// 1928, with RFC 1929 user name and password), told apart by the first
// byte. A CONNECT reaches only pipelette's own servers, inside the
// process: the port asked for picks the server, the host is logged and
// otherwise ignored. Nothing goes out to the network.
package socks

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strconv"
	"time"

	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/proto/tunnel"
)

// Options are the listener's "options".
type Options struct {
	// Auth is "none" (default) or "password" (SOCKS5 RFC 1929, checked
	// against the listener's accounts).
	Auth string `json:"auth,omitempty"`
}

//go:embed res/options.json
var optionsJSON []byte

//go:embed res/account.json
var accountJSON []byte

//go:embed res/proxy.json
var proxyJSON []byte

func init() {
	plugin.Protocols.Register(plugin.Info{
		Name:    "socks",
		Summary: "SOCKS4, SOCKS4A and SOCKS5 proxy to pipelette's own servers (TTerm's proxy setting)",
		Specs: []plugin.Spec{
			{ID: "RFC 1928", Title: "SOCKS Protocol Version 5"},
			{ID: "RFC 1929", Title: "Username/Password Authentication for SOCKS V5"},
			{ID: "SOCKS4", Title: "SOCKS: A protocol for TCP proxy across firewalls (Ying-Da Lee)"},
			{ID: "SOCKS4A", Title: "SOCKS 4A: A Simple Extension to SOCKS 4 Protocol"},
		},
		Maturity: plugin.Experimental,
		Options:  plugin.MustFields(optionsJSON),
		Auth:     []plugin.AuthMethod{plugin.AuthPassword},
		Account:  plugin.MustAccountForm(accountJSON, nil),
		Server:   &plugin.ServerMeta{Title: "SOCKS proxy", Group: plugin.ServeProxy, Port: 1080, Proxy: plugin.MustProxyMeta(proxyJSON)},
	}, New)
}

type handler struct {
	o   Options
	env plugin.Env
}

// New builds a SOCKS handler.
func New(raw json.RawMessage, env plugin.Env) (plugin.Handler, error) {
	var o Options
	if err := plugin.DecodeOptions(raw, &o); err != nil {
		return nil, err
	}
	switch o.Auth {
	case "":
		o.Auth = "none"
	case "none", "password":
	default:
		return nil, fmt.Errorf("auth %q: none or password", o.Auth)
	}
	return &handler{o: o, env: env}, nil
}

// handshakeTime bounds the request: a client that says nothing does not
// hold a connection.
const handshakeTime = 30 * time.Second

func (h *handler) Serve(ctx context.Context, conn net.Conn) error {
	conn.SetDeadline(time.Now().Add(handshakeTime))
	r := bufio.NewReader(conn)
	ver, err := r.ReadByte()
	if err != nil {
		return nil
	}
	var target net.Conn
	switch ver {
	case 4:
		target, err = h.socks4(r, conn)
	case 5:
		target, err = h.socks5(r, conn)
	default:
		h.log().Info("Refused a connection that does not speak SOCKS", "remote", conn.RemoteAddr().String(), "first_byte", ver)
		return fmt.Errorf("not SOCKS: first byte %d", ver)
	}
	if err != nil || target == nil {
		return err
	}
	conn.SetDeadline(time.Time{})
	early, _ := r.Peek(r.Buffered())
	tunnel.Pipe(ctx, conn, early, target)
	return nil
}

func (h *handler) log() *slog.Logger { return h.env.Log }

// signedIn records who the proxy's client is, in the connection log.
func (h *handler) signedIn(remote net.Addr, user string) {
	if h.env.SignedIn != nil {
		h.env.SignedIn(remote, user)
	}
}

// reach opens the tunnel to the server on port, logging the outcome.
func (h *handler) reach(conn net.Conn, version, host string, port int) (net.Conn, error) {
	dest := net.JoinHostPort(host, strconv.Itoa(port))
	if h.env.Reach == nil {
		return nil, errors.New("no server to reach")
	}
	t, name, err := h.env.Reach(port, conn.LocalAddr(), conn.RemoteAddr())
	if err != nil {
		h.log().Info("Refused a "+version+" connect", "remote", conn.RemoteAddr().String(), "target", dest, "err", err)
		return nil, err
	}
	h.log().Info("Opened a "+version+" tunnel", "remote", conn.RemoteAddr().String(), "target", dest, "server", name)
	return t, nil
}

// SOCKS4 reply codes.
const (
	s4Granted  = 0x5A
	s4Rejected = 0x5B
)

// socks4: VN=4 CD DSTPORT(2) DSTIP(4) USERID NUL [HOST NUL if 0.0.0.x].
func (h *handler) socks4(r *bufio.Reader, conn net.Conn) (net.Conn, error) {
	var hdr [7]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, nil
	}
	cmd, port, ip := hdr[0], int(binary.BigEndian.Uint16(hdr[1:3])), net.IP(hdr[3:7])
	user, err := cstring(r)
	if err != nil {
		return nil, nil
	}
	version, host := "SOCKS4", ip.String()
	// SOCKS4A: 0.0.0.x with x non-zero, the host name follows the user id.
	if ip[0] == 0 && ip[1] == 0 && ip[2] == 0 && ip[3] != 0 {
		if host, err = cstring(r); err != nil {
			return nil, nil
		}
		version = "SOCKS4A"
	}
	reply := func(code byte) { conn.Write([]byte{0, code, hdr[1], hdr[2], hdr[3], hdr[4], hdr[5], hdr[6]}) }
	// SOCKS4 has no password: only an account without one gets
	// through, its name as the user id.
	if h.o.Auth == "password" && !h.open(user) {
		h.log().Info("Refused "+version+": this server asks for a password, which SOCKS4 cannot send", "remote", conn.RemoteAddr().String(), "user", user)
		reply(s4Rejected)
		return nil, nil
	}
	if cmd != 1 {
		h.log().Info("Refused a "+version+" command other than CONNECT", "remote", conn.RemoteAddr().String(), "command", cmd)
		reply(s4Rejected)
		return nil, nil
	}
	if user != "" {
		h.signedIn(conn.RemoteAddr(), user)
	}
	t, err := h.reach(conn, version, host, port)
	if err != nil {
		reply(s4Rejected)
		return nil, nil
	}
	reply(s4Granted)
	return t, nil
}

// cstring reads a NUL-terminated string of at most 255 bytes.
func cstring(r *bufio.Reader) (string, error) {
	var b []byte
	for {
		c, err := r.ReadByte()
		if err != nil {
			return "", err
		}
		if c == 0 {
			return string(b), nil
		}
		if len(b) == 255 {
			return "", errors.New("SOCKS4 string too long")
		}
		b = append(b, c)
	}
}

// SOCKS5 methods and replies (RFC 1928 3, 6).
const (
	m5None     = 0x00
	m5Password = 0x02
	m5NoneOK   = 0xFF

	r5Succeeded      = 0x00
	r5Refused        = 0x05
	r5CmdUnsupported = 0x07
	r5AddrQuestioned = 0x08
)

func (h *handler) socks5(r *bufio.Reader, conn net.Conn) (net.Conn, error) {
	remote := conn.RemoteAddr()
	n, err := r.ReadByte()
	if err != nil {
		return nil, nil
	}
	methods := make([]byte, n)
	if _, err := io.ReadFull(r, methods); err != nil {
		return nil, nil
	}
	offered := func(m byte) bool {
		for _, x := range methods {
			if x == m {
				return true
			}
		}
		return false
	}
	var method byte = m5NoneOK
	switch {
	case h.o.Auth == "password" && offered(m5Password):
		method = m5Password
	case h.o.Auth == "none" && offered(m5None):
		method = m5None
	case h.o.Auth == "none" && offered(m5Password):
		// Credentials sent but not needed: taken and logged.
		method = m5Password
	}
	conn.Write([]byte{5, method})
	if method == m5NoneOK {
		h.log().Info("Refused SOCKS5: no sign-in method in common", "remote", remote.String(), "offered", fmt.Sprintf("% x", methods))
		return nil, nil
	}
	if method == m5Password {
		// RFC 1929: VER=1 ULEN UNAME PLEN PASSWD; reply VER=1 STATUS.
		ver, err := r.ReadByte()
		if err != nil || ver != 1 {
			return nil, nil
		}
		name, err1 := pstring(r)
		pass, err2 := pstring(r)
		if err1 != nil || err2 != nil {
			return nil, nil
		}
		if h.o.Auth == "password" {
			if h.env.Users == nil {
				conn.Write([]byte{1, 1})
				return nil, nil
			}
			if _, ok := h.env.Users.Password(name, pass); !ok {
				h.log().Warn("Refused a SOCKS5 sign-in", "remote", remote.String(), "user", name)
				conn.Write([]byte{1, 1})
				return nil, nil
			}
		}
		conn.Write([]byte{1, 0})
		h.signedIn(remote, name)
	}
	// Request: VER CMD RSV ATYP DST.ADDR DST.PORT.
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil || hdr[0] != 5 {
		return nil, nil
	}
	reply := func(code byte) {
		// BND.ADDR: 0.0.0.0:0, nothing is bound on the network.
		conn.Write([]byte{5, code, 0, 1, 0, 0, 0, 0, 0, 0})
	}
	var host string
	switch hdr[3] {
	case 1, 4:
		ip := make(net.IP, map[byte]int{1: 4, 4: 16}[hdr[3]])
		if _, err := io.ReadFull(r, ip); err != nil {
			return nil, nil
		}
		host = ip.String()
	case 3:
		if host, err = pstring(r); err != nil {
			return nil, nil
		}
	default:
		reply(r5AddrQuestioned)
		return nil, nil
	}
	var pb [2]byte
	if _, err := io.ReadFull(r, pb[:]); err != nil {
		return nil, nil
	}
	port := int(binary.BigEndian.Uint16(pb[:]))
	if hdr[1] != 1 {
		h.log().Info("Refused a SOCKS5 command other than CONNECT", "remote", remote.String(), "command", hdr[1])
		reply(r5CmdUnsupported)
		return nil, nil
	}
	t, err := h.reach(conn, "SOCKS5", host, port)
	if err != nil {
		// Nothing of pipelette's on that port (or it is full): to the
		// client, the connection was refused.
		reply(r5Refused)
		return nil, nil
	}
	reply(r5Succeeded)
	return t, nil
}

// pstring reads a string preceded by its length byte.
func pstring(r *bufio.Reader) (string, error) {
	n, err := r.ReadByte()
	if err != nil {
		return "", err
	}
	b := make([]byte, n)
	_, err = io.ReadFull(r, b)
	return string(b), err
}

// open reports an account of the server without a password (nor keys):
// it signs in with any password, or none.
func (h *handler) open(name string) bool {
	if h.env.Users == nil || name == "" {
		return false
	}
	u, ok := h.env.Users.Lookup(name)
	return ok && u.Open()
}
