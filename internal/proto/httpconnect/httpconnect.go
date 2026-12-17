// Package httpconnect is an HTTP proxy that only tunnels: the CONNECT
// method (RFC 9110 9.3.6), with Basic Proxy-Authorization (RFC 9110 11.7,
// RFC 7617) if asked for. A CONNECT reaches only pipelette's own servers,
// inside the process: the port picks the server, the host is logged and
// otherwise ignored. Any other method is refused: nothing is fetched and
// nothing goes out to the network.
package httpconnect

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/proto/tunnel"
)

// Options are the listener's "options".
type Options struct {
	// Auth is "none" (default) or "password" (Basic, checked against the
	// listener's accounts).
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
		Name:    "httpconnect",
		Summary: "HTTP proxy, CONNECT only, to pipelette's own servers (TTerm's HTTP tunnel)",
		Specs: []plugin.Spec{
			{ID: "RFC 9110", Title: "HTTP Semantics (9.3.6 CONNECT, 11.7 Proxy-Authorization)"},
			{ID: "RFC 9112", Title: "HTTP/1.1"},
			{ID: "RFC 7617", Title: "The 'Basic' HTTP Authentication Scheme"},
		},
		Maturity: plugin.Experimental,
		Options:  plugin.MustFields(optionsJSON),
		Auth:     []plugin.AuthMethod{plugin.AuthPassword},
		Account:  plugin.MustAccountForm(accountJSON, nil),
		Server:   &plugin.ServerMeta{Title: "HTTP CONNECT proxy", Group: plugin.ServeProxy, Port: 3128, Proxy: plugin.MustProxyMeta(proxyJSON)},
	}, New)
}

type handler struct {
	o   Options
	env plugin.Env
}

// New builds an HTTP CONNECT handler.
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

const handshakeTime = 30 * time.Second

// maxRequest bounds one request: its line and its header (net/http's
// own default, http.DefaultMaxHeaderBytes, is 1 MB).
const maxRequest = 64 << 10

func (h *handler) Serve(ctx context.Context, conn net.Conn) error {
	remote := conn.RemoteAddr()
	log := h.env.Log.With("remote", remote.String())
	// http.ReadRequest bounds neither the request line nor the header
	// (only http.Server does): the reader is.
	lr := &io.LimitedReader{R: conn}
	r := bufio.NewReader(lr)
	answer := func(code int, extra string) {
		fmt.Fprintf(conn, "HTTP/1.1 %d %s\r\n%sContent-Length: 0\r\n\r\n", code, http.StatusText(code), extra)
	}
	// One connection may carry several requests while it is refused
	// (a 407, then the same CONNECT with credentials).
	for {
		conn.SetDeadline(time.Now().Add(handshakeTime))
		lr.N = maxRequest
		req, err := http.ReadRequest(r)
		if err != nil {
			if lr.N <= 0 {
				log.Info("Refused an HTTP proxy request larger than the limit", "limit", maxRequest)
				answer(http.StatusRequestHeaderFieldsTooLarge, "Connection: close\r\n")
			}
			return nil
		}
		if req.Method != http.MethodConnect {
			log.Info("Refused an HTTP proxy request other than CONNECT", "method", req.Method, "url", req.RequestURI)
			answer(http.StatusMethodNotAllowed, "Allow: CONNECT\r\nConnection: close\r\n")
			return nil
		}
		host, portStr, err := net.SplitHostPort(req.RequestURI)
		port, perr := strconv.Atoi(portStr)
		if err != nil || perr != nil || port < 1 || port > 65535 {
			log.Info("Refused a CONNECT without host:port", "target", req.RequestURI)
			answer(http.StatusBadRequest, "Connection: close\r\n")
			return nil
		}
		user, pass, hasAuth := proxyAuth(req)
		if h.o.Auth == "password" {
			if !hasAuth {
				answer(http.StatusProxyAuthRequired, "Proxy-Authenticate: Basic realm=\"pipelette\"\r\n")
				continue
			}
			if h.env.Users == nil {
				answer(http.StatusProxyAuthRequired, "Proxy-Authenticate: Basic realm=\"pipelette\"\r\n")
				continue
			}
			if _, ok := h.env.Users.Password(user, pass); !ok {
				log.Warn("Refused an HTTP proxy sign-in", "user", user)
				answer(http.StatusProxyAuthRequired, "Proxy-Authenticate: Basic realm=\"pipelette\"\r\n")
				continue
			}
		}
		if hasAuth && h.env.SignedIn != nil {
			h.env.SignedIn(remote, user)
		}
		if h.env.Reach == nil {
			answer(http.StatusBadGateway, "Connection: close\r\n")
			return nil
		}
		target, name, err := h.env.Reach(port, conn.LocalAddr(), remote)
		if err != nil {
			log.Info("Refused a CONNECT", "target", req.RequestURI, "err", err)
			answer(http.StatusBadGateway, "Connection: close\r\n")
			return nil
		}
		log.Info("Opened an HTTP CONNECT tunnel", "target", net.JoinHostPort(host, portStr), "server", name, "agent", req.UserAgent())
		// RFC 9110 9.3.6: a 2xx with no content; the tunnel starts after it.
		fmt.Fprint(conn, "HTTP/1.1 200 Connection established\r\n\r\n")
		conn.SetDeadline(time.Time{})
		early, _ := r.Peek(r.Buffered())
		tunnel.Pipe(ctx, conn, early, target)
		return nil
	}
}

// proxyAuth reads Basic Proxy-Authorization (net/http only parses
// Authorization, so the header is copied there for it).
func proxyAuth(req *http.Request) (user, pass string, ok bool) {
	v := req.Header.Get("Proxy-Authorization")
	if v == "" {
		return "", "", false
	}
	r := &http.Request{Header: http.Header{"Authorization": {v}}}
	return r.BasicAuth()
}
