package tls_test

import (
	"context"
	ctls "crypto/tls"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/plugintest"
	pltls "github.com/nebuloss/pipelette/internal/transport/tls"
)

func TestOptionsDescribed(t *testing.T) {
	_, info, err := plugin.Transports.Lookup("tls")
	if err != nil {
		t.Fatal(err)
	}
	plugintest.CheckFields(t, info, pltls.Options{})
}

// listen opens the transport with opts and echoes on every connection.
func listen(t *testing.T, state string, opts map[string]any) string {
	t.Helper()
	raw, _ := json.Marshal(opts)
	l, err := pltls.Listen(context.Background(), "127.0.0.1:0", raw, plugin.TransportEnv{StateDir: state})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); io.Copy(c, c) }()
		}
	}()
	return l.Addr().String()
}

func dial(addr string, cfg *ctls.Config) (*ctls.Conn, error) {
	cfg.InsecureSkipVerify = true
	c, err := ctls.Dial("tcp", addr, cfg)
	if err != nil {
		return nil, err
	}
	c.Write([]byte("hi"))
	b := make([]byte, 2)
	if _, err := io.ReadFull(c, b); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

// TLS 1.0 is served by default (TTerm's default), with the old RSA
// key exchange suites too; a server asking for 1.2 refuses a 1.0 client.
func TestVersionsAndSuites(t *testing.T) {
	state := t.TempDir()
	addr := listen(t, state, nil)
	c, err := dial(addr, &ctls.Config{MinVersion: ctls.VersionTLS10, MaxVersion: ctls.VersionTLS10, CipherSuites: []uint16{ctls.TLS_RSA_WITH_AES_128_CBC_SHA}})
	if err != nil {
		t.Fatalf("TLS 1.0, RSA key exchange: %v", err)
	}
	if st := c.ConnectionState(); st.Version != ctls.VersionTLS10 || st.CipherSuite != ctls.TLS_RSA_WITH_AES_128_CBC_SHA {
		t.Errorf("negotiated %x %x", st.Version, st.CipherSuite)
	}
	c.Close()
	c, err = dial(addr, &ctls.Config{})
	if err != nil || c.ConnectionState().Version != ctls.VersionTLS13 {
		t.Fatalf("TLS 1.3: %v", err)
	}
	c.Close()

	strict := listen(t, state, map[string]any{"min_version": "1.2"})
	if c, err := dial(strict, &ctls.Config{MinVersion: ctls.VersionTLS10, MaxVersion: ctls.VersionTLS10}); err == nil {
		c.Close()
		t.Error("TLS 1.0 accepted with min_version 1.2")
	}
}

// The certificate is made once per set and kept.
func TestCertificateKept(t *testing.T) {
	state := t.TempDir()
	der := func(opts map[string]any) []byte {
		c, err := dial(listen(t, state, opts), &ctls.Config{})
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		return c.ConnectionState().PeerCertificates[0].Raw
	}
	a, b := der(nil), der(nil)
	if string(a) != string(b) {
		t.Error("the default set's certificate changed")
	}
	if string(der(map[string]any{"cert_set": "other"})) == string(a) {
		t.Error("another set has the same certificate")
	}
	st, err := os.Stat(filepath.Join(state, "tls", "default", "key.pem"))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("key file: %v %v", st, err)
	}
}

func TestBadOptions(t *testing.T) {
	for _, o := range []map[string]any{
		{"min_version": "3.0"}, {"min_version": "1.3", "max_version": "1.0"}, {"ciphers": "export"}, {"cert_set": "../x"}, {"bogus": 1},
	} {
		raw, _ := json.Marshal(o)
		if l, err := pltls.Listen(context.Background(), "127.0.0.1:0", raw, plugin.TransportEnv{StateDir: t.TempDir()}); err == nil {
			l.Close()
			t.Errorf("%v accepted", o)
		}
	}
}

var _ net.Conn = (*ctls.Conn)(nil)
