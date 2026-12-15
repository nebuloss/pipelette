package vtwire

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

func decode(t *testing.T, s string) Msg {
	t.Helper()
	m, err := ReadMessage(bytes.NewReader(unhex(t, s)))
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
	if m.Class != ClsEnvResp || m.Type != TypAMNeg || m.ID != 1 || m.U16(8) != StatusSuccess {
		t.Errorf("AM negotiation reply: %v status %#x", m, m.U16(8))
	}
	// TM negotiation request: node name PC1.DEV.ORG.
	tm := "00 47 02 00 00 00 00 01  01 00 00 04 20 20 20 20 20 20  00 0b 50 43 31 2e 44 45 56 2e 4f 52 47" +
		strings.Repeat(" 00", 39) + " 00"
	m = decode(t, tm)
	if m.Class != ClsEnvReq || m.Type != TypTMNeg || m.ID != 1 {
		t.Errorf("TM negotiation request: %v", m)
	}
	if got := TMNodeName(m); got != "PC1.DEV.ORG" {
		t.Errorf("node name %q", got)
	}
	same(t, "TM negotiation reply", TMNegotiationReply(m).Encode(), "00 0e 02 01 00 00 00 01  80 00 00 00 00 04")

	// Read completion: "ls", the CR not included.
	rc, err := ParseCompletion(decode(t, "00 10 02 03 00 00 00 04  80 00 80 00  00 02  6c 73"))
	if err != nil || rc.Status != 0x8000 || rc.Reason != 0x8000 || string(rc.Data) != "ls" {
		t.Errorf("read completion: %+v %v", rc, err)
	}
	// Break, index 1, the client's id 2.
	m = decode(t, "00 0a 02 06 00 00 00 02  00 01")
	if m.Class != ClsApplReq || m.ID != 2 || m.U16(8) != BreakSystem {
		t.Errorf("break: %v index %d", m, m.U16(8))
	}
	// TTerm's aborted read: byte 4 and the count are garbage.
	rc, err = ParseCompletion(decode(t, "00 0e 02 03 a5 00 00 05  40 00 04 00 7f 3c"))
	if err != nil || len(rc.Data) != 0 || rc.Reason != ReasonAborted {
		t.Errorf("aborted read: %+v %v", rc, err)
	}
	// A timed-out read.
	rc, err = ParseCompletion(decode(t, "00 0e 02 03 00 00 00 09 40 00 08 00 00 00"))
	if err != nil || len(rc.Data) != 0 || rc.Reason != ReasonTimeout {
		t.Errorf("timed-out read: %+v %v", rc, err)
	}
	// A count larger than the message is capped.
	rc, _ = ParseCompletion(decode(t, "00 0f 02 03 00 00 00 04  80 00 80 00  00 09  41"))
	if string(rc.Data) != "A" {
		t.Errorf("capped count: %q", rc.Data)
	}
	// An empty completion: the key was a bare CR.
	rc, _ = ParseCompletion(decode(t, "00 0e 02 03 00 00 00 05  80 00 80 00  00 00"))
	if rc.Data == nil || len(rc.Data) != 0 {
		t.Errorf("empty completion: %q", rc.Data)
	}
	if _, err := ParseCompletion(decode(t, "00 0a 02 03 00 00 00 05 80 00")); err == nil {
		t.Error("a 10-byte read completion was accepted")
	}
}

func TestWorkedExchangeHostMessages(t *testing.T) {
	same(t, "set break", SetBreak(2, BreakSystem, true).Encode(), "00 0a 02 04 00 00 00 02  01 01")
	same(t, "terminate", Terminate(8, TerminateNormal).Encode(), "00 0c 02 00 00 02 00 08  00 00 00 00")
	// The worked exchange's write asks for a completion (flag 0x1000);
	// pipelette's writes do not: flags 0.
	same(t, "write", WriteRequest(3, []byte("Hello\r\n")).Encode(),
		"00 19 02 02 00 01 00 03  00 00 00 00 00 00  00 00  00 07  48 65 6c 6c 6f 0d 0a")
	// The worked exchange's character-mode read, with flag 0x2000 (no LF
	// echo after CR) and still no timeout.
	same(t, "read", ReadRequest(5, 1).Encode(), "00 12 02 02 00 00 00 05  20 00  00 01  00 00  00 00 00 00")
	// Driver control: echo off (the exchange's message) plus edit mode
	// off, and CR as freevt3k's unedited line terminator.
	same(t, "driver control", DriverControl(7, false).Encode(),
		"00 14 02 04 00 01 00 07  c0 00  01 02 00 00 0d 00 00 00 00 00")
	same(t, "driver control, client echo", DriverControl(7, true).Encode(),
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
		b := AMNegotiation(1, tc.clientEcho, tc.breaks).Encode()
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
		if _, err := ReadMessage(bytes.NewReader(unhex(t, s))); err == nil {
			t.Errorf("% s: accepted", s)
		}
	}
	m, err := ReadMessage(bytes.NewReader(unhex(t, "00 0a 03 06 00 00 00 02 00 01")))
	if !errors.Is(err, ErrProtocol) || m.Class != 6 {
		t.Errorf("protocol id 3: %v %v", m, err)
	}
	// Back to back, as a TCP read may deliver them.
	r := bytes.NewReader(unhex(t, "00 0a 02 05 00 00 00 02 80 00  00 0c 02 05 00 01 00 03 80 00 80 00"))
	for _, want := range []uint16{2, 3} {
		if m, err := ReadMessage(r); err != nil || m.ID != want {
			t.Errorf("message %d: %v %v", want, m, err)
		}
	}
}

func TestMessageRoundTrip(t *testing.T) {
	big := bytes.Repeat([]byte{'x'}, MaxWriteData)
	m := WriteRequest(9, big)
	b := m.Encode()
	if len(b) != MaxMessage {
		t.Fatalf("largest write is %d bytes", len(b))
	}
	got, err := ReadMessage(bytes.NewReader(b))
	if err != nil || got.Class != ClsIOReq || got.Type != TypWrite || got.ID != 9 || !bytes.Equal(got.Body[10:], big) {
		t.Errorf("round trip: %v %v", got, err)
	}
	if r := got.Reply(nil); r.Class != ClsIOResp || r.ID != 9 || r.Type != TypWrite {
		t.Errorf("reply header: %v", r)
	}
}

// Every terminate reason names the VT error of HP's manual it stands for.
func TestReasonText(t *testing.T) {
	for r, vt := range map[uint16]string{0: "VT 48", 1: "VT 33", 2: "VT 46", 3: "VT 31", 4: "VT 36", 5: "VT 37", 6: "VT 32", 7: "VT 35", 8: "VT 50"} {
		if got := ReasonText(r); !strings.Contains(got, vt) {
			t.Errorf("reason %d: %q, want %s", r, got, vt)
		}
	}
}

// What a client reads of the host's messages is what the host wrote.
func TestClientParsesHostMessages(t *testing.T) {
	for _, tc := range []struct{ echo, breaks bool }{{false, true}, {true, false}} {
		a := ParseAMNegotiation(AMNegotiation(1, tc.echo, tc.breaks))
		if a.Echo != tc.echo || a.Breaks != tc.breaks || a.CharDelete != CharDelete || a.LineDelete != LineDelete || a.LineDeleteEcho != LineDeleteEcho {
			t.Errorf("AM negotiation %+v: %+v", tc, a)
		}
	}
	flags, data := ParseWrite(WriteRequestFlags(3, WriteCCTL|WritePrespace, []byte{0o60, 'h', 'i'}))
	if flags != WriteCCTL|WritePrespace || string(data) != "\x30hi" {
		t.Errorf("write: %#x %q", flags, data)
	}
	if r := ParseRead(ReadRequestFull(5, ReadTypeAhead, 80, 10)); r != (ReadReq{Flags: ReadTypeAhead, Count: 80, Timeout: 10}) {
		t.Errorf("read: %+v", r)
	}
	if d := ParseDriver(DriverRequest(7, DriverEcho|DriverTermChar, EchoOn, 0, ModeBlock, ';')); d != (DriverReq{Mask: DriverEcho | DriverTermChar, Echo: EchoOn, Mode: ModeBlock, Term: ';'}) {
		t.Errorf("driver: %+v", d)
	}
	if i, on := ParseSetBreak(SetBreak(2, BreakSystem, true)); i != BreakSystem || !on {
		t.Errorf("set break: %d %v", i, on)
	}
	if n := TMNodeName(TMNegotiationRequest(1, 0, "PC1.DEV.ORG")); n != "PC1.DEV.ORG" {
		t.Errorf("node name %q", n)
	}
}

// The client's messages, as the host reads them: the worked exchange's
// bytes where it has them.
func TestClientMessages(t *testing.T) {
	read := ReadRequest(5, 1)
	same(t, "read completion", ReadCompletion(read, ReasonSuccess, []byte("ls")).Encode(), "00 10 02 03 00 00 00 05  80 00 80 00  00 02  6c 73")
	rc, err := ParseCompletion(ReadCompletion(read, ReasonBreakRead, []byte("ab;")))
	if err != nil || rc.Reason != ReasonBreakRead || string(rc.Data) != "ab;" {
		t.Errorf("completion %+v %v", rc, err)
	}
	same(t, "break", Break(2, BreakSystem).Encode(), "00 0a 02 06 00 00 00 02  00 01")
	same(t, "set break reply", ControlReply(SetBreak(2, BreakSystem, true), StatusSuccess, 0).Encode(), "00 0a 02 05 00 00 00 02  80 00")
	// freevt3k refusing block mode: bad op, "driver mode failed".
	same(t, "driver mode refused", ControlReply(DriverRequest(9, DriverMode, 0, 0, ModeBlock, 0), StatusBadOp, DriverModeFailed).Encode(),
		"00 0c 02 05 00 01 00 09  10 00 10 00")
	if m := AMNegotiationReply(AMNegotiation(1, false, true)); m.Class != ClsEnvResp || m.Type != TypAMNeg || m.ID != 1 || m.U16(8) != StatusSuccess {
		t.Errorf("AM negotiation reply %v", m)
	}
	tm := TMNegotiationRequest(1, 0, "PC1.DEV.ORG").Encode()
	if len(tm) != 71 || tm[3] != ClsEnvReq || tm[5] != TypTMNeg {
		t.Errorf("TM negotiation request % x", tm)
	}
	same(t, "terminate reply", StatusReply(Terminate(8, TerminateNormal), StatusSuccess).Encode(), "00 0a 02 01 00 02 00 08  80 00")
}
