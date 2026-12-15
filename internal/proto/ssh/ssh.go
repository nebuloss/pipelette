// Package ssh is the SSH-2 protocol. The whole cryptographic layer
// (RFC 4253 transport, key exchange, encryption, MACs, host key and user
// signatures, RFC 4252 authentication protocol) is golang.org/x/crypto/ssh,
// the Go team's implementation, used unmodified. This package is the
// policy and the connection layer above it: which algorithms a listener
// offers, who may log in (RFC 4252 / 4256 callbacks), and every channel
// and request of RFC 4254, answered by pipelette's emulated terminal,
// shell and in-memory files. CONFORMANCE.md lists what is implemented.
package ssh

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"strings"
	"sync"

	xssh "golang.org/x/crypto/ssh"

	"github.com/nebuloss/pipelette/internal/auth"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/proto/ssh/kexlog"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/version"
	"github.com/nebuloss/pipelette/internal/vfs"
)

// Options are the listener's "options".
type Options struct {
	// Algorithms is the profile: modern (default), legacy or custom.
	Algorithms string            `json:"algorithms,omitempty"`
	Custom     *CustomAlgorithms `json:"custom,omitempty"`
	// HostKeyTypes to serve (default ed25519, ecdsa, rsa).
	HostKeyTypes []string `json:"host_key_types,omitempty"`
	// KeySet names the host key directory under the state directory; a
	// listener with another set has other keys (to test "host key
	// changed" warnings).
	KeySet string `json:"key_set,omitempty"`
	// Banner is sent before authentication (RFC 4252 section 5.4).
	Banner string `json:"banner,omitempty"`
	// ServerVersion is the identification string (RFC 4253 section 4.2).
	ServerVersion string `json:"server_version,omitempty"`
	MaxAuthTries  int    `json:"max_auth_tries,omitempty"`
	// KeyboardInteractive offers RFC 4256 (default true); ExtraPrompt adds
	// a second question after the password, to test multi-prompt dialogs.
	KeyboardInteractive *bool  `json:"keyboard_interactive,omitempty"`
	ExtraPrompt         string `json:"extra_prompt,omitempty"`
	// Forwarding allows direct-tcpip and tcpip-forward, served in-process
	// (default true); ForwardPorts maps a requested port to a built-in
	// protocol.
	Forwarding   *bool          `json:"forwarding,omitempty"`
	ForwardPorts map[int]string `json:"forward_ports,omitempty"`
	// Agent lists the forwarded agent's public keys (default true).
	Agent *bool `json:"agent,omitempty"`
	// SFTP and SCP (default true).
	SFTP *bool `json:"sftp,omitempty"`
	SCP  *bool `json:"scp,omitempty"`
	// Hostname appears in the shell prompt.
	Hostname string `json:"hostname,omitempty"`
}

func on(b *bool) bool { return b == nil || *b }

// DefaultForwardPorts are the built-in services a local forward can reach.
// 23 is telnet, signing in with this server's accounts: an emulator's
// "telnet through an SSH tunnel" (TTerm's SSH Tunnel) works as it comes.
var DefaultForwardPorts = map[int]string{7: "echo", 9: "discard", 13: "daytime", 19: "chargen", 37: "time", 23: "telnet"}

//go:embed res/text/forwarded.txt
var forwardedGreeting string

// optionsJSON describes the options for the admin UI.
//
//go:embed res/options.json
var optionsJSON []byte

//go:embed res/account.json
var accountJSON []byte

func init() {
	plugin.Protocols.Register(plugin.Info{
		Name:    "ssh",
		Summary: "terminal sessions and file transfer (SFTP, SCP) over SSH",
		Specs: []plugin.Spec{
			{ID: "RFC 4250"}, {ID: "RFC 4251"}, {ID: "RFC 4252"}, {ID: "RFC 4253"}, {ID: "RFC 4254"},
			{ID: "RFC 4256"}, {ID: "RFC 4335"}, {ID: "RFC 8160"},
			{ID: "draft-ietf-secsh-filexfer-02", Title: "SFTP version 3"},
		},
		Maturity: plugin.Experimental,
		Options:  plugin.MustFields(optionsJSON),
		Auth:     []plugin.AuthMethod{plugin.AuthPassword, plugin.AuthPublicKey},
		Account:  plugin.MustAccountForm(accountJSON, nil),
		Server:   &plugin.ServerMeta{Title: "SSH", Group: plugin.ServeTerminal, Port: 2222, Emulation: true, ReportsTerm: true, Terminal: true},
	}, New)
}

type handler struct {
	o     Options
	env   plugin.Env
	cfg   *xssh.ServerConfig
	ports map[int]string
	algos xssh.Algorithms
	// negotiated holds what was chosen, by client address: x/crypto/ssh
	// exposes it to the authentication callbacks only. Serve deletes the
	// entry whatever happens.
	negotiated sync.Map
}

// New builds an SSH handler; host keys are generated here if missing.
func New(raw json.RawMessage, env plugin.Env) (plugin.Handler, error) {
	// A copy: decoding fills the slice in place, and the defaults are shared.
	o := Options{KeySet: "default", HostKeyTypes: slices.Clone(HostKeyTypes), MaxAuthTries: 6}
	if err := plugin.DecodeOptions(raw, &o); err != nil {
		return nil, err
	}
	algos, err := algorithms(o.Algorithms, o.Custom)
	if err != nil {
		return nil, err
	}
	signers, err := loadHostKeys(env.StateDir, o.KeySet, o.HostKeyTypes)
	if err != nil {
		return nil, err
	}
	signers, err = restrictSigners(signers, algos.HostKeys)
	if err != nil {
		return nil, err
	}
	h := &handler{o: o, env: env, algos: algos, ports: DefaultForwardPorts}
	if o.ForwardPorts != nil {
		h.ports = o.ForwardPorts
	}
	for port, proto := range h.ports {
		if _, _, err := plugin.Protocols.Lookup(proto); err != nil {
			return nil, fmt.Errorf("forward_ports %d: %w", port, err)
		}
	}
	if o.ServerVersion == "" {
		o.ServerVersion = "SSH-2.0-pipelette_" + strings.ReplaceAll(version.Version, " ", "_")
	}
	if !strings.HasPrefix(o.ServerVersion, "SSH-2.0-") {
		return nil, errors.New(`server_version must start with "SSH-2.0-"`)
	}
	h.o = o
	h.cfg = h.serverConfig()
	for _, s := range signers {
		h.cfg.AddHostKey(s)
	}
	return h, nil
}

const permUser = "pipelette-user"

func (h *handler) serverConfig() *xssh.ServerConfig {
	users := h.env.Users
	cfg := &xssh.ServerConfig{
		Config: xssh.Config{
			KeyExchanges: h.algos.KeyExchanges,
			Ciphers:      h.algos.Ciphers,
			MACs:         h.algos.MACs,
		},
		MaxAuthTries:  h.o.MaxAuthTries,
		ServerVersion: h.o.ServerVersion,
		PasswordCallback: func(c xssh.ConnMetadata, pw []byte) (*xssh.Permissions, error) {
			u, ok := users.Password(c.User(), string(pw))
			if !ok {
				return nil, errors.New("wrong password")
			}
			return perms(u, "password"), nil
		},
		PublicKeyCallback: func(c xssh.ConnMetadata, key xssh.PublicKey) (*xssh.Permissions, error) {
			u, ok := users.PublicKey(c.User(), key.Marshal())
			if !ok {
				return nil, errors.New("unknown key")
			}
			p := perms(u, "publickey")
			p.Extensions["pipelette-key"] = xssh.FingerprintSHA256(key)
			return p, nil
		},
		NoClientAuthCallback: func(c xssh.ConnMetadata) (*xssh.Permissions, error) {
			// An account without a password (nor keys) needs no
			// authentication: "none" succeeds, per user (RFC 4252 5.2).
			if u, ok := users.Lookup(c.User()); ok && u.Open() {
				return perms(u, "none"), nil
			}
			// The admin terminal, signed in already as this account.
			if name, ok := auth.SignedIn(c.RemoteAddr()); ok && name == c.User() {
				if u, ok := users.Lookup(name); ok {
					return perms(u, "admin"), nil
				}
			}
			return nil, errors.New("authentication required")
		},
		AuthLogCallback: func(c xssh.ConnMetadata, method string, err error) {
			if a, ok := c.(xssh.AlgorithmsConnMetadata); ok {
				h.negotiated.Store(c.RemoteAddr().String(), a.Algorithms())
			}
			if err != nil && method != "none" {
				h.env.Log.Info("SSH authentication failed", "remote", c.RemoteAddr().String(), "user", c.User(), "method", method, "err", err)
			}
		},
	}
	cfg.NoClientAuth = true
	if h.o.Banner != "" {
		cfg.BannerCallback = func(xssh.ConnMetadata) string { return h.o.Banner }
	}
	if on(h.o.KeyboardInteractive) {
		cfg.KeyboardInteractiveCallback = func(c xssh.ConnMetadata, chal xssh.KeyboardInteractiveChallenge) (*xssh.Permissions, error) {
			questions, echos := []string{"Password: "}, []bool{false}
			if h.o.ExtraPrompt != "" {
				questions, echos = append(questions, h.o.ExtraPrompt), append(echos, true)
			}
			ans, err := chal(c.User(), "pipelette keyboard-interactive", questions, echos)
			if err != nil {
				return nil, err
			}
			if len(ans) != len(questions) {
				return nil, errors.New("wrong number of answers")
			}
			u, ok := users.Password(c.User(), ans[0])
			if !ok {
				return nil, errors.New("wrong password")
			}
			p := perms(u, "keyboard-interactive")
			if len(ans) > 1 {
				p.Extensions["pipelette-extra-answer"] = ans[1]
			}
			return p, nil
		}
	}
	return cfg
}

func perms(u auth.User, method string) *xssh.Permissions {
	return &xssh.Permissions{Extensions: map[string]string{permUser: u.Name, "pipelette-method": method}}
}

// conn is one SSH connection.
type conn struct {
	h        *handler
	ctx      context.Context
	sc       *xssh.ServerConn
	log      *slog.Logger
	user     auth.User
	files    *vfs.FS
	mu       sync.Mutex
	facts    map[string]string
	sessions []*session.Session
	wg       sync.WaitGroup
}

func (h *handler) Serve(ctx context.Context, nc net.Conn) error {
	c := &conn{h: h, ctx: ctx, log: h.env.Log.With("remote", nc.RemoteAddr().String()), facts: map[string]string{}}
	defer h.negotiated.Delete(nc.RemoteAddr().String())
	kc := kexlog.Wrap(nc, func(o kexlog.Offer, err error) {
		if err != nil {
			c.log.Info("Could not read the SSH client's first message", "err", err)
			return
		}
		c.log.Info("The SSH client offered its algorithms", "version", o.ClientVersion, "kex", o.Kex, "hostkeys", o.HostKeys,
			"ciphers", o.CiphersC2S, "macs", o.MACsC2S, "compression", o.CompressionC2S)
		c.setFact("ssh.client-offer.kex", strings.Join(o.Kex, ","))
		c.setFact("ssh.client-offer.hostkeys", strings.Join(o.HostKeys, ","))
		c.setFact("ssh.client-offer.ciphers", strings.Join(o.CiphersC2S, ","))
		c.setFact("ssh.client-offer.macs", strings.Join(o.MACsC2S, ","))
		c.setFact("ssh.client-offer.compression", strings.Join(o.CompressionC2S, ","))
	})
	sc, chans, reqs, err := xssh.NewServerConn(kc, h.cfg)
	if err != nil {
		return fmt.Errorf("ssh handshake: %w", err)
	}
	defer sc.Close()
	c.sc = sc
	u, ok := h.env.Users.Lookup(sc.Permissions.Extensions[permUser])
	if !ok {
		return errors.New("ssh: account removed during login")
	}
	c.user = u
	if h.env.SignedIn != nil {
		h.env.SignedIn(nc.RemoteAddr(), u.Name)
	}
	c.files = h.env.NewFiles()
	c.setFact("ssh.client-version", string(sc.ClientVersion()))
	c.setFact("ssh.auth", sc.Permissions.Extensions["pipelette-method"])
	if fp := sc.Permissions.Extensions["pipelette-key"]; fp != "" {
		c.setFact("ssh.auth-key", fp)
	}
	if v, ok := h.negotiated.Load(nc.RemoteAddr().String()); ok {
		n := v.(xssh.NegotiatedAlgorithms)
		c.setFact("ssh.kex", n.KeyExchange)
		c.setFact("ssh.hostkey", n.HostKey)
		c.setFact("ssh.cipher", fmt.Sprintf("in %s, out %s", n.Read.Cipher, n.Write.Cipher))
		mac := func(m string) string {
			if m == "" {
				return "(none: AEAD cipher)"
			}
			return m
		}
		c.setFact("ssh.mac", fmt.Sprintf("in %s, out %s", mac(n.Read.MAC), mac(n.Write.MAC)))
		c.log.Info("Negotiated the SSH algorithms", "user", c.user.Name, "kex", n.KeyExchange, "hostkey", n.HostKey,
			"cipher-in", n.Read.Cipher, "cipher-out", n.Write.Cipher, "mac-in", n.Read.MAC, "mac-out", n.Write.MAC)
	}
	go c.globalRequests(reqs)
	for nch := range chans {
		switch nch.ChannelType() {
		case "session":
			c.wg.Add(1)
			go func() {
				defer c.wg.Done()
				c.session(nch)
			}()
		case "direct-tcpip":
			c.wg.Add(1)
			go func() {
				defer c.wg.Done()
				c.directTCPIP(nch)
			}()
		default:
			c.log.Info("Refused an SSH channel type", "type", nch.ChannelType())
			nch.Reject(xssh.UnknownChannelType, "pipelette does not offer "+nch.ChannelType())
		}
	}
	c.wg.Wait()
	return nil
}

// setFact records a connection fact, also on the sessions already open
// (agent and forwarding facts arrive after the shell started).
func (c *conn) setFact(k, v string) {
	c.mu.Lock()
	c.facts[k] = v
	sessions := append([]*session.Session(nil), c.sessions...)
	c.mu.Unlock()
	for _, s := range sessions {
		s.SetFact(k, v)
	}
}

// globalRequests answers RFC 4254 section 4 requests.
func (c *conn) globalRequests(reqs <-chan *xssh.Request) {
	for r := range reqs {
		switch r.Type {
		case "tcpip-forward":
			c.remoteForward(r)
		case "cancel-tcpip-forward":
			r.Reply(on(c.h.o.Forwarding), nil)
		default:
			// keepalive@openssh.com and unknown requests: failure, as
			// OpenSSH answers keepalives.
			c.log.Debug("Received an SSH global request", "type", r.Type, "want-reply", r.WantReply)
			if r.WantReply {
				r.Reply(false, nil)
			}
		}
	}
}
