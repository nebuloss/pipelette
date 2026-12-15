package hpvt

import (
	"bytes"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
)

// unhex reads hex with spaces.
func unhex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(strings.Join(strings.Fields(s), ""))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func decode(t *testing.T, s string) msg {
	t.Helper()
	m, err := readMessage(bytes.NewReader(unhex(t, s)))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func same(t *testing.T, what string, got []byte, want string) {
	t.Helper()
	if w := unhex(t, want); !bytes.Equal(got, w) {
		t.Errorf("%s:\n got % x\nwant % x", what, got, w)
	}
}

// A worked exchange with TTerm, message by message.

func TestWorkedExchangeClientMessages(t *testing.T) {
	// AM negotiation reply (TTerm's 26 bytes).
	m := decode(t, "00 1a 02 01 00 01 00 01  80 00 80 00 c0 00 00 16  2e f4 06 1e 00 00 00 03 00 03")
	if m.cls != clsEnvResp || m.typ != typAMNeg || m.id != 1 || m.u16(8) != statusSuccess {
		t.Errorf("AM negotiation reply: %v status %#x", m, m.u16(8))
	}
	// TM negotiation request: node name PC1.DEV.ORG.
	tm := "00 47 02 00 00 00 00 01  01 00 00 04 20 20 20 20 20 20  00 0b 50 43 31 2e 44 45 56 2e 4f 52 47" +
		strings.Repeat(" 00", 39) + " 00"
	m = decode(t, tm)
	if m.cls != clsEnvReq || m.typ != typTMNeg || m.id != 1 {
		t.Errorf("TM negotiation request: %v", m)
	}
	if got := tmNodeName(m); got != "PC1.DEV.ORG" {
		t.Errorf("node name %q", got)
	}
	same(t, "TM negotiation reply", tmNegotiationReply(m).encode(), "00 0e 02 01 00 00 00 01  80 00 00 00 00 04")

	// Read completion: "ls", the CR not included.
	rc, err := readCompletion(decode(t, "00 10 02 03 00 00 00 04  80 00 80 00  00 02  6c 73"))
	if err != nil || rc.status != 0x8000 || rc.reason != 0x8000 || string(rc.data) != "ls" {
		t.Errorf("read completion: %+v %v", rc, err)
	}
	// Break, index 1, the client's id 2.
	m = decode(t, "00 0a 02 06 00 00 00 02  00 01")
	if m.cls != clsApplReq || m.id != 2 || m.u16(8) != breakSystem {
		t.Errorf("break: %v index %d", m, m.u16(8))
	}
	// TTerm's aborted read: byte 4 and the count are garbage.
	rc, err = readCompletion(decode(t, "00 0e 02 03 a5 00 00 05  40 00 04 00 7f 3c"))
	if err != nil || len(rc.data) != 0 || rc.reason != reasonAborted {
		t.Errorf("aborted read: %+v %v", rc, err)
	}
	// A timed-out read.
	rc, err = readCompletion(decode(t, "00 0e 02 03 00 00 00 09 40 00 08 00 00 00"))
	if err != nil || len(rc.data) != 0 || rc.reason != reasonTimeout {
		t.Errorf("timed-out read: %+v %v", rc, err)
	}
	// A count larger than the message is capped.
	rc, _ = readCompletion(decode(t, "00 0f 02 03 00 00 00 04  80 00 80 00  00 09  41"))
	if string(rc.data) != "A" {
		t.Errorf("capped count: %q", rc.data)
	}
	// An empty completion: the key was a bare CR.
	rc, _ = readCompletion(decode(t, "00 0e 02 03 00 00 00 05  80 00 80 00  00 00"))
	if rc.data == nil || len(rc.data) != 0 {
		t.Errorf("empty completion: %q", rc.data)
	}
	if _, err := readCompletion(decode(t, "00 0a 02 03 00 00 00 05 80 00")); err == nil {
		t.Error("a 10-byte read completion was accepted")
	}
}

func TestWorkedExchangeHostMessages(t *testing.T) {
	same(t, "set break", setBreak(2, breakSystem, true).encode(), "00 0a 02 04 00 00 00 02  01 01")
	same(t, "terminate", terminate(8, terminateNormal).encode(), "00 0c 02 00 00 02 00 08  00 00 00 00")
	// The worked exchange's write asks for a completion (flag 0x1000);
	// pipelette's writes do not: flags 0.
	same(t, "write", writeRequest(3, []byte("Hello\r\n")).encode(),
		"00 19 02 02 00 01 00 03  00 00 00 00 00 00  00 00  00 07  48 65 6c 6c 6f 0d 0a")
	// The worked exchange's character-mode read, with flag 0x2000 (no LF
	// echo after CR) and still no timeout.
	same(t, "read", readRequest(5, 1).encode(), "00 12 02 02 00 00 00 05  20 00  00 01  00 00  00 00 00 00")
	// Driver control: echo off (the exchange's message) plus edit mode
	// off, and CR as freevt3k's unedited line terminator.
	same(t, "driver control", driverControl(7, false).encode(),
		"00 14 02 04 00 01 00 07  c0 00  01 02 00 00 0d 00 00 00 00 00")
	same(t, "driver control, client echo", driverControl(7, true).encode(),
		"00 14 02 04 00 01 00 07  c0 00  03 02 00 00 0d 00 00 00 00 00")
}

func TestAMNegotiation(t *testing.T) {
	for _, tc := range []struct {
		clientEcho, breaks bool
		want               string
	}{
		// Echo off; the delete keys BS (echoed BS SP BS, style 3) and
		// ^X; the break block at 46 (offset at 27); the line-delete
		// echo "!!!" CR LF at 54, its offset at 38 and length at 40.
		{false, true, "00 3b 02 00 00 01 00 01  00 00 00 00 1f 40 00 00  00 01 08 03 18 00 00 00" +
			"  00 00 00 2e 00 02 00 00  00 00 00 00 00 00 00 36  00 05 00 00 00 00" +
			"  01 01 01 01 00 00 00 19  21 21 21 0d 0a"},
		{true, false, "00 33 02 00 00 01 00 01  00 00 00 00 1f 40 00 00  01 02 08 03 18 00 00 00" +
			"  00 00 00 00 00 00 00 00  00 00 00 00 00 00 00 2e  00 05 00 00 00 00" +
			"  21 21 21 0d 0a"},
	} {
		b := amNegotiation(1, tc.clientEcho, tc.breaks).encode()
		same(t, "AM negotiation", b, tc.want)
		// What TTerm reads: at least 42 bytes, a delete echo style
		// below 4, a line-delete echo string of 7 bytes at most.
		if len(b) < 42 || b[19] >= 4 || b[40] != 0 || b[41] > 7 {
			t.Errorf("AM negotiation unsafe for TTerm: % x", b)
		}
	}
}

func TestReadMessageErrors(t *testing.T) {
	for _, s := range []string{
		"00 07 02 00 00 00 00",    // shorter than a header
		"1f 41",                   // 8001: longer than TTerm's limit
		"47 45 54 20 2f 20 48 54", // "GET / HT": not NS/VT
		"00 0a 02 06 00 00",       // cut short
	} {
		if _, err := readMessage(bytes.NewReader(unhex(t, s))); err == nil {
			t.Errorf("% s: accepted", s)
		}
	}
	m, err := readMessage(bytes.NewReader(unhex(t, "00 0a 03 06 00 00 00 02 00 01")))
	if !errors.Is(err, errProtocol) || m.cls != 6 {
		t.Errorf("protocol id 3: %v %v", m, err)
	}
	// Back to back, as a TCP read may deliver them.
	r := bytes.NewReader(unhex(t, "00 0a 02 05 00 00 00 02 80 00  00 0c 02 05 00 01 00 03 80 00 80 00"))
	for _, want := range []uint16{2, 3} {
		if m, err := readMessage(r); err != nil || m.id != want {
			t.Errorf("message %d: %v %v", want, m, err)
		}
	}
}

func TestMessageRoundTrip(t *testing.T) {
	big := bytes.Repeat([]byte{'x'}, maxWriteData)
	m := writeRequest(9, big)
	b := m.encode()
	if len(b) != maxMessage {
		t.Fatalf("largest write is %d bytes", len(b))
	}
	got, err := readMessage(bytes.NewReader(b))
	if err != nil || got.cls != clsIOReq || got.typ != typWrite || got.id != 9 || !bytes.Equal(got.body[10:], big) {
		t.Errorf("round trip: %v %v", got, err)
	}
	if r := got.reply(nil); r.cls != clsIOResp || r.id != 9 || r.typ != typWrite {
		t.Errorf("reply header: %v", r)
	}
}

// Every terminate reason names the VT error of HP's manual it stands for.
func TestReasonText(t *testing.T) {
	for r, vt := range map[uint16]string{0: "VT 48", 1: "VT 33", 2: "VT 46", 3: "VT 31", 4: "VT 36", 5: "VT 37", 6: "VT 32", 7: "VT 35", 8: "VT 50"} {
		if got := reasonText(r); !strings.Contains(got, vt) {
			t.Errorf("reason %d: %q, want %s", r, got, vt)
		}
	}
}
