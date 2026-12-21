package termclient

import (
	"bufio"
	"bytes"
	"io"
	"net"
	"testing"
	"time"
)

// host is the server's end of a record channel under test.
type host struct {
	t    *testing.T
	conn net.Conn
	r    *bufio.Reader
}

func startRecords(t *testing.T, id Identity) (*telnetRecords, *host) {
	t.Helper()
	// Loopback TCP, buffered both ways: the client answers while the
	// host is still writing.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	cli, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	srv, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cli.Close(); srv.Close() })
	c := newTelnetRecords(cli, id)
	done := make(chan error, 1)
	go func() { done <- c.Run() }()
	t.Cleanup(func() { cli.Close(); <-done })
	return c, &host{t: t, conn: srv, r: bufio.NewReader(srv)}
}

func (h *host) send(b ...byte) {
	h.t.Helper()
	if _, err := h.conn.Write(b); err != nil {
		h.t.Fatal(err)
	}
}

// expect reads exactly want from the client.
func (h *host) expect(want ...byte) {
	h.t.Helper()
	h.conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	got := make([]byte, len(want))
	if _, err := io.ReadFull(h.r, got); err != nil || !bytes.Equal(got, want) {
		h.t.Fatalf("got % x (%v), want % x", got, err, want)
	}
}

func sb(opt byte, data ...byte) []byte {
	return append(append([]byte{tIAC, tSB, opt}, data...), tIAC, tSE)
}

func recv(t *testing.T, c *telnetRecords) []byte {
	t.Helper()
	select {
	case r := <-c.Recv():
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("no record")
		return nil
	}
}

// TN3270E (RFC 2355): the device type the device names, no functions;
// then the header comes off what is received (other data types
// dropped) and goes on what is sent, with its sequence number; the LU
// is the device name.
func TestTelnetRecordsTN3270E(t *testing.T) {
	c, h := startRecords(t, Identity{TermType: "IBM-3278-2-E", DeviceType: "IBM-3278-2-E"})
	h.send(tIAC, tDO, optTN3270E)
	h.expect(tIAC, tWILL, optTN3270E)
	h.send(sb(optTN3270E, eSend, eDeviceType)...)
	h.expect(sb(optTN3270E, append([]byte{eDeviceType, eRequest}, "IBM-3278-2-E"...)...)...)
	h.send(sb(optTN3270E, append([]byte{eDeviceType, eIs}, "IBM-3278-2-E\x01LU1"...)...)...)
	h.expect(sb(optTN3270E, eFunctions, eRequest)...)
	if c.DeviceName() != "" {
		t.Error("device name before the functions")
	}
	h.send(sb(optTN3270E, eFunctions, eIs)...)
	h.send(0x05, 0, 0, 0, 1, 'N', tIAC, tEOR) // NVT data: not the device's
	h.send(0, 0, 0, 0, 2, 0xF5, 0xC3, tIAC, tIAC, tIAC, tEOR)
	if r := recv(t, c); !bytes.Equal(r, []byte{0xF5, 0xC3, tIAC}) {
		t.Errorf("record % x", r)
	}
	if c.DeviceName() != "LU1" {
		t.Errorf("device name %q", c.DeviceName())
	}
	go func() { c.Send([]byte{0x6E}); c.Send([]byte{0x6E}) }()
	h.expect(0, 0, 0, 0, 0, 0x6E, tIAC, tEOR, 0, 0, 0, 0, 1, 0x6E, tIAC, tEOR)
}

// A rejected device type turns TN3270E off and the host goes on in
// TN3270: records without header.
func TestTelnetRecordsTN3270ERejected(t *testing.T) {
	c, h := startRecords(t, Identity{TermType: "IBM-3278-2", DeviceType: "IBM-3278-2"})
	h.send(tIAC, tDO, optTN3270E)
	h.expect(tIAC, tWILL, optTN3270E)
	h.send(sb(optTN3270E, eDeviceType, eReject, 0x05, 0x01)...)
	h.expect(tIAC, tWONT, optTN3270E)
	h.send(tIAC, tDO, optTN3270E)
	h.expect(tIAC, tWONT, optTN3270E)
	h.send(0xF5, 0xC3, tIAC, tEOR)
	if r := recv(t, c); !bytes.Equal(r, []byte{0xF5, 0xC3}) {
		t.Errorf("record % x", r)
	}
}

// Without a device type, TN3270E is refused; without an environment,
// NEW-ENVIRON. TERMINAL-TYPE, BINARY and EOR are always agreed.
func TestTelnetRecordsIdentity(t *testing.T) {
	_, h := startRecords(t, Identity{TermType: "IBM-3179-2"})
	h.send(tIAC, tDO, optTN3270E, tIAC, tDO, optNewEnviron, tIAC, tDO, optTType, tIAC, tDO, optBinary, tIAC, tWILL, optEOR)
	h.expect(tIAC, tWONT, optTN3270E, tIAC, tWONT, optNewEnviron, tIAC, tWILL, optTType, tIAC, tWILL, optBinary, tIAC, tDO, optEOR)
	h.send(sb(optTType, ttypeSEND)...)
	h.expect(sb(optTType, append([]byte{ttypeIS}, "IBM-3179-2"...)...)...)
}

// NEW-ENVIRON: every value of the device's environment, codes escaped,
// answered to a SEND.
func TestTelnetRecordsEnviron(t *testing.T) {
	env := []EnvVar{{Name: "USER", Value: "A\x01B"}, {User: true, Name: "CODEPAGE", Value: "37"}}
	_, h := startRecords(t, Identity{TermType: "IBM-3179-2", Environ: env})
	h.send(tIAC, tDO, optNewEnviron)
	h.expect(tIAC, tWILL, optNewEnviron)
	h.send(sb(optNewEnviron, envSEND, envUSERVAR)...)
	h.expect(sb(optNewEnviron, envIS, envVAR, 'U', 'S', 'E', 'R', envVALUE, 'A', envESC, 1, 'B',
		envUSERVAR, 'C', 'O', 'D', 'E', 'P', 'A', 'G', 'E', envVALUE, '3', '7')...)
}

// The device comes from the terminal type's class and family, never
// the protocol; a block display needs a protocol with records.
func TestBind(t *testing.T) {
	for _, c := range []struct {
		proto, term string
		records     bool // a display device
		err         bool
	}{
		{"telnet", "xterm-256color", false, false},
		{"telnet", "hp2392", false, false}, // a stream terminal of block family hp
		{"telnet", "no-such-terminal", false, false},
		{"telnet", "IBM-3278-2-E", true, false},
		{"telnet", "ibm-3477-fc", true, false},
		{"raw", "vt220", false, false},
		{"ssh", "IBM-3278-2", true, true},
		{"hpvt", "IBM-3179-2", true, true},
		{"raw", "IBM-3279-2", true, true},
		{"telnet", "IBM-3287-1", false, true}, // a printer: no device
		{"ftp", "xterm", false, true},
	} {
		b, err := bind(c.proto, c.term)
		if (err != nil) != c.err {
			t.Errorf("%s %s: error %v", c.proto, c.term, err)
			continue
		}
		if err == nil && b.device.Records != c.records {
			t.Errorf("%s %s: records %v", c.proto, c.term, b.device.Records)
		}
	}
}

// Before records are on (a host that refused the terminal), what the
// host sends is text.
func TestTelnetRecordsText(t *testing.T) {
	c, h := startRecords(t, Identity{TermType: "IBM-3278-2"})
	h.send([]byte("not served\r\n")...)
	var got []byte
	deadline := time.After(5 * time.Second)
	for !bytes.Contains(got, []byte("not served\r\n")) {
		select {
		case b := <-c.Text():
			got = append(got, b...)
		case <-deadline:
			t.Fatalf("text %q", got)
		}
	}
}
