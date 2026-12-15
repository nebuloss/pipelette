package ssh

import (
	"io"
	"net"
	"strconv"
	"time"

	xssh "golang.org/x/crypto/ssh"

	"github.com/nebuloss/pipelette/internal/plugin"
)

// Forwarding (RFC 4254 section 7) never touches the network: a local
// forward reaches one of pipelette's built-in services in-process, and a
// remote forward is answered by opening one channel back to the client.

type directTCPIPReq struct {
	Host     string
	Port     uint32
	OrigHost string
	OrigPort uint32
}

type tcpipForwardReq struct {
	Addr string
	Port uint32
}

type tcpipForwardReply struct{ Port uint32 }

type forwardedTCPIP struct {
	Addr     string
	Port     uint32
	OrigAddr string
	OrigPort uint32
}

func (c *conn) directTCPIP(nch xssh.NewChannel) {
	var req directTCPIPReq
	if err := xssh.Unmarshal(nch.ExtraData(), &req); err != nil {
		nch.Reject(xssh.ConnectionFailed, "malformed direct-tcpip request")
		return
	}
	target := net.JoinHostPort(req.Host, strconv.Itoa(int(req.Port)))
	proto, ok := c.h.ports[int(req.Port)]
	if !on(c.h.o.Forwarding) || !ok {
		c.log.Info("Refused a local port forward", "target", target)
		nch.Reject(xssh.Prohibited, "pipelette only forwards to its built-in services")
		return
	}
	factory, _, err := plugin.Protocols.Lookup(proto)
	if err != nil {
		nch.Reject(xssh.ConnectionFailed, err.Error())
		return
	}
	h, err := factory(nil, c.h.env)
	if err != nil {
		nch.Reject(xssh.ConnectionFailed, err.Error())
		return
	}
	ch, reqs, err := nch.Accept()
	if err != nil {
		return
	}
	go xssh.DiscardRequests(reqs)
	c.log.Info("The client opened a local port forward", "target", target, "service", proto)
	c.setFact("ssh.local-forward", target+" -> "+proto)
	cc := &chanConn{Channel: ch, local: addr(target), remote: addr(net.JoinHostPort(req.OrigHost, strconv.Itoa(int(req.OrigPort))))}
	defer ch.Close()
	h.Serve(c.ctx, cc)
}

func (c *conn) remoteForward(r *xssh.Request) {
	var req tcpipForwardReq
	if !on(c.h.o.Forwarding) || xssh.Unmarshal(r.Payload, &req) != nil {
		r.Reply(false, nil)
		return
	}
	port := req.Port
	if port == 0 {
		// "Allocate a port": any number works, nothing really listens.
		port = 40000
	}
	r.Reply(true, xssh.Marshal(tcpipForwardReply{port}))
	c.setFact("ssh.remote-forward", net.JoinHostPort(req.Addr, strconv.Itoa(int(port))))
	c.log.Info("The client asked for a remote port forward", "addr", req.Addr, "port", port)
	// Show the client its forward works: one connection, a greeting.
	go func() {
		payload := xssh.Marshal(forwardedTCPIP{Addr: req.Addr, Port: port, OrigAddr: "127.0.0.1", OrigPort: 40001})
		// A client may register the forward only after reading our reply,
		// and refuses channels for forwards it does not know yet: retry.
		var ch xssh.Channel
		var reqs <-chan *xssh.Request
		var err error
		for try := 0; try < 10; try++ {
			time.Sleep(time.Duration(try*50) * time.Millisecond)
			if ch, reqs, err = c.sc.OpenChannel("forwarded-tcpip", payload); err == nil {
				break
			}
		}
		if err != nil {
			c.log.Info("The client refused a forwarded connection", "err", err)
			return
		}
		go xssh.DiscardRequests(reqs)
		io.WriteString(ch, forwardedGreeting)
		ch.CloseWrite()
		ch.Close()
	}()
}

// chanConn presents a channel as a net.Conn for built-in services.
type chanConn struct {
	xssh.Channel
	local, remote net.Addr
}

type addr string

func (a addr) Network() string { return "ssh-channel" }
func (a addr) String() string  { return string(a) }

func (c *chanConn) LocalAddr() net.Addr              { return c.local }
func (c *chanConn) RemoteAddr() net.Addr             { return c.remote }
func (c *chanConn) SetDeadline(time.Time) error      { return nil }
func (c *chanConn) SetReadDeadline(time.Time) error  { return nil }
func (c *chanConn) SetWriteDeadline(time.Time) error { return nil }
