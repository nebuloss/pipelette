package kexlog

import (
	"encoding/binary"
	"net"
	"slices"
	"testing"
	"time"

	xssh "golang.org/x/crypto/ssh"
)

// A real SSH client's opening, produced by x/crypto/ssh, parses into the
// algorithms it was configured with.
func TestRealClientOffer(t *testing.T) {
	cli, srv := net.Pipe()
	defer cli.Close()
	defer srv.Close()
	cfg := &xssh.ClientConfig{
		User:            "u",
		HostKeyCallback: xssh.InsecureIgnoreHostKey(),
		Config: xssh.Config{
			KeyExchanges: []string{xssh.KeyExchangeCurve25519, xssh.InsecureKeyExchangeDH1SHA1},
			Ciphers:      []string{xssh.CipherAES128CTR},
			MACs:         []string{xssh.HMACSHA256},
		},
		ClientVersion: "SSH-2.0-kexlog_test",
		Timeout:       time.Second,
	}
	go xssh.NewClientConn(cli, "x", cfg)

	got := make(chan Offer, 1)
	c := Wrap(srv, func(o Offer, err error) {
		if err != nil {
			t.Error(err)
		}
		got <- o
	})
	// Answer the version so the client sends its KEXINIT.
	go srv.Write([]byte("SSH-2.0-test\r\n"))
	buf := make([]byte, 4096)
	deadline := time.Now().Add(5 * time.Second)
	for {
		select {
		case o := <-got:
			if o.ClientVersion != "SSH-2.0-kexlog_test" {
				t.Errorf("version %q", o.ClientVersion)
			}
			if !slices.Contains(o.Kex, xssh.KeyExchangeCurve25519) || !slices.Contains(o.Kex, xssh.InsecureKeyExchangeDH1SHA1) {
				t.Errorf("kex %v", o.Kex)
			}
			if !slices.Equal(o.CiphersC2S, []string{xssh.CipherAES128CTR}) || !slices.Equal(o.MACsS2C, []string{xssh.HMACSHA256}) {
				t.Errorf("ciphers %v macs %v", o.CiphersC2S, o.MACsS2C)
			}
			if _, ok := c.Offer(); !ok {
				t.Error("Offer not stored")
			}
			return
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("no offer")
		}
		srv.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
		c.Read(buf)
	}
}

func TestMalformed(t *testing.T) {
	for _, in := range [][]byte{
		[]byte("HTTP/1.1 200 OK\r\n"),
		append([]byte("SSH-2.0-x\r\n"), 0, 0, 0, 1, 0),
		append([]byte("SSH-2.0-x\r\n"), 0xff, 0xff, 0xff, 0xff, 4),
	} {
		if _, _, err := Parse(in); err == nil {
			t.Errorf("Parse(%q) accepted", in)
		}
	}
	if _, complete, err := Parse([]byte("SSH-2.0-x\r\n\x00\x00")); complete || err != nil {
		t.Error("incomplete input not waited for")
	}
}

func FuzzParse(f *testing.F) {
	pkt := make([]byte, 4)
	binary.BigEndian.PutUint32(pkt, 30)
	f.Add(append(append([]byte("SSH-2.0-x\r\n"), pkt...), make([]byte, 30)...))
	f.Fuzz(func(t *testing.T, b []byte) {
		Parse(b)
	})
}
