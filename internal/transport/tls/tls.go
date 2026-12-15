// Package tls is the TLS transport (RFC 8446, and RFC 5246, 4346, 2246
// for the older versions a terminal emulator may still offer): TCP, then
// a TLS handshake with a self-signed certificate, then the protocol.
// Everything cryptographic is crypto/tls and crypto/x509.
package tls

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	ctls "crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	_ "embed"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"github.com/nebuloss/pipelette/internal/plugin"
)

// Options are the listener's "transport_options".
type Options struct {
	// MinVersion and MaxVersion bound the versions offered: "1.0" to "1.3".
	MinVersion string `json:"min_version,omitempty"`
	MaxVersion string `json:"max_version,omitempty"`
	// Ciphers is "legacy" (Go's suites and the insecure ones old clients
	// need) or "modern" (Go's defaults).
	Ciphers string `json:"ciphers,omitempty"`
	// CertSet names the certificate kept in <state>/tls/<set>/.
	CertSet string `json:"cert_set,omitempty"`
	// KeepAlive is the TCP keep-alive period in seconds, as tcp's.
	KeepAlive int `json:"keepalive,omitempty"`
}

//go:embed res/options.json
var optionsJSON []byte

func init() {
	plugin.Transports.Register(plugin.Info{
		Name:    "tls",
		Summary: "TCP with TLS: telnet over TLS (telnets, port 992), as TTerm's \"SSL\" security",
		Specs: []plugin.Spec{
			{ID: "RFC 8446", Title: "The Transport Layer Security (TLS) Protocol Version 1.3"},
			{ID: "RFC 5246", Title: "The Transport Layer Security (TLS) Protocol Version 1.2"},
			{ID: "RFC 2246", Title: "The TLS Protocol Version 1.0"},
		},
		Maturity: plugin.Experimental,
		Options:  plugin.MustFields(optionsJSON),
	}, Listen)
}

var versions = map[string]uint16{"1.0": ctls.VersionTLS10, "1.1": ctls.VersionTLS11, "1.2": ctls.VersionTLS12, "1.3": ctls.VersionTLS13}

var certSetRE = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)

// Config is the server configuration the options describe.
func Config(o Options, stateDir string) (*ctls.Config, error) {
	if o.MinVersion == "" {
		o.MinVersion = "1.0"
	}
	if o.MaxVersion == "" {
		o.MaxVersion = "1.3"
	}
	if o.CertSet == "" {
		o.CertSet = "default"
	}
	lo, ok := versions[o.MinVersion]
	if !ok {
		return nil, fmt.Errorf("min_version %q: 1.0, 1.1, 1.2 or 1.3", o.MinVersion)
	}
	hi, ok := versions[o.MaxVersion]
	if !ok {
		return nil, fmt.Errorf("max_version %q: 1.0, 1.1, 1.2 or 1.3", o.MaxVersion)
	}
	if lo > hi {
		return nil, fmt.Errorf("min_version %s is newer than max_version %s", o.MinVersion, o.MaxVersion)
	}
	cfg := &ctls.Config{MinVersion: lo, MaxVersion: hi}
	switch o.Ciphers {
	case "", "legacy":
		// Every suite Go has, insecure ones included: a test server is
		// there to talk to old clients and show what they chose.
		for _, s := range ctls.CipherSuites() {
			cfg.CipherSuites = append(cfg.CipherSuites, s.ID)
		}
		for _, s := range ctls.InsecureCipherSuites() {
			cfg.CipherSuites = append(cfg.CipherSuites, s.ID)
		}
	case "modern":
	default:
		return nil, fmt.Errorf("ciphers %q: legacy or modern", o.Ciphers)
	}
	if !certSetRE.MatchString(o.CertSet) {
		return nil, fmt.Errorf("invalid cert_set %q", o.CertSet)
	}
	cert, err := loadCert(stateDir, o.CertSet)
	if err != nil {
		return nil, err
	}
	cfg.Certificates = []ctls.Certificate{cert}
	return cfg, nil
}

// Listen opens a TCP listener on addr whose connections speak TLS.
func Listen(ctx context.Context, addr string, raw json.RawMessage, env plugin.TransportEnv) (net.Listener, error) {
	var o Options
	if err := plugin.DecodeOptions(raw, &o); err != nil {
		return nil, err
	}
	cfg, err := Config(o, env.StateDir)
	if err != nil {
		return nil, err
	}
	lc := net.ListenConfig{KeepAlive: time.Duration(o.KeepAlive) * time.Second}
	nl, err := lc.Listen(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	log := env.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &listener{Listener: nl, cfg: cfg, log: log}, nil
}

type listener struct {
	net.Listener
	cfg *ctls.Config
	log *slog.Logger
}

// Wrap puts TLS on a connection that did not come through Accept: a
// proxy's tunnel to this listener (server.Reach), which must speak what a
// direct client gets.
func (l *listener) Wrap(c net.Conn) net.Conn {
	return &conn{Conn: ctls.Server(c, l.cfg), log: l.log}
}

// Accept does not shake hands: that would hold up the next client. The
// handshake runs on the connection's first read or write.
func (l *listener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &conn{Conn: ctls.Server(c, l.cfg), log: l.log}, nil
}

// conn logs its handshake: the version and suite chosen, or why none was.
type conn struct {
	*ctls.Conn
	log  *slog.Logger
	once sync.Once
	err  error
}

func (c *conn) handshake() error {
	c.once.Do(func() {
		remote := c.RemoteAddr().String()
		if c.err = c.Conn.Handshake(); c.err != nil {
			c.log.Warn("Refused a TLS handshake", "remote", remote, "err", c.err)
			return
		}
		st := c.ConnectionState()
		c.log.Info("Negotiated TLS", "remote", remote, "version", ctls.VersionName(st.Version),
			"cipher", ctls.CipherSuiteName(st.CipherSuite), "server_name", st.ServerName)
	})
	return c.err
}

func (c *conn) Read(b []byte) (int, error) {
	if err := c.handshake(); err != nil {
		return 0, err
	}
	return c.Conn.Read(b)
}

func (c *conn) Write(b []byte) (int, error) {
	if err := c.handshake(); err != nil {
		return 0, err
	}
	return c.Conn.Write(b)
}

// loadCert reads the set's certificate, or makes a self-signed one (RSA,
// so that RSA key exchange suites are possible too) and keeps it.
func loadCert(stateDir, set string) (ctls.Certificate, error) {
	if stateDir == "" {
		return ctls.Certificate{}, errors.New("no state directory for the TLS certificate")
	}
	dir := filepath.Join(stateDir, "tls", set)
	certFile, keyFile := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	cert, err := ctls.LoadX509KeyPair(certFile, keyFile)
	if err == nil {
		return cert, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return ctls.Certificate{}, fmt.Errorf("tls/%s: %w", set, err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ctls.Certificate{}, err
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return ctls.Certificate{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 62))
	if err != nil {
		return ctls.Certificate{}, err
	}
	host, _ := os.Hostname()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "pipelette", Organization: []string{"pipelette test server"}},
		DNSNames:     []string{"localhost", host},
		IPAddresses:  []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().AddDate(10, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return ctls.Certificate{}, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	if err := os.WriteFile(keyFile, keyPEM, 0o600); err != nil {
		return ctls.Certificate{}, err
	}
	if err := os.WriteFile(certFile, certPEM, 0o644); err != nil {
		return ctls.Certificate{}, err
	}
	return ctls.X509KeyPair(certPEM, keyPEM)
}
