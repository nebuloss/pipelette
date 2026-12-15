package tn5250_test

import (
	"bytes"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/plugintest"
	"github.com/nebuloss/pipelette/internal/proto/telnet/ebcdic"
	"github.com/nebuloss/pipelette/internal/proto/telnet/scs"
	"github.com/nebuloss/pipelette/internal/proto/telnet/tn5250"
)

// dialPrinter connects a scripted printer emulator, as lp5250d behaves:
// its terminal type, and the USERVARs kv in every NEW-ENVIRON answer;
// options are the listener's.
func dialPrinter(t *testing.T, term, options string, kv ...string) *client {
	srv := plugintest.NewServer(t, t.TempDir())
	l := model.Listener{Name: "telnet", Proto: "telnet", Addr: "127.0.0.1:0"}
	if options != "" {
		l.Options = json.RawMessage(options)
	}
	a, err := srv.Open(l)
	if err != nil {
		t.Fatal(err)
	}
	c, err := net.Dial("tcp", a.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	env := func([]byte) []byte { return uservars(kv...) }
	cl := &client{t: t, c: c, term: term, recs: make(chan []byte, 32), state: map[[2]byte]bool{}, env: env, srv: srv}
	go cl.run()
	return cl
}

func (cl *client) record() []byte {
	cl.t.Helper()
	select {
	case r, ok := <-cl.recs:
		if !ok {
			cl.t.Fatal("connection closed")
		}
		return r
	case <-time.After(plugintest.Timeout):
		cl.t.Fatal("no record")
	}
	return nil
}

// startup reads the Startup Response Record: its code and device name.
func (cl *client) startup() (string, string) {
	cl.t.Helper()
	r := cl.record()
	if len(r) != 0x49 || r[4] != 0x90 || r[5] != 0x00 {
		cl.t.Fatalf("not a Startup Response Record: % X", r)
	}
	return ebcdic.Decode(r[16:20]), strings.TrimSpace(ebcdic.Decode(r[28:38]))
}

// printComplete is the printer's answer to a print record (RFC 2877
// 10.2, figure 5).
var printComplete = []byte{0x00, 0x0A, 0x12, 0xA0, 0x01, 0x02, 0x04, 0x00, 0x00, 0x01}

// job reads print records, each acknowledged, up to the null print
// record; it returns the SCS decoded and the records' count.
func (cl *client) job() (string, int) {
	cl.t.Helper()
	var data []byte
	for n := 0; ; n++ {
		r := cl.record()
		if len(r) < 16 || !bytes.Equal(r[2:7], []byte{0x12, 0xA0, 0x01, 0x01, 0x0A}) || r[9] != tn5250.OpPrint {
			cl.t.Fatalf("not a print record: % X", r)
		}
		if int(r[0])<<8|int(r[1]) != len(r) {
			cl.t.Fatalf("record length % X, %d bytes", r[:2], len(r))
		}
		if first := r[7]&tn5250.FlagFirstChain != 0; first != (n == 0) {
			cl.t.Errorf("record %d: flags %02X", n, r[7])
		}
		cl.c.Write(append(append([]byte(nil), printComplete...), iac, eor))
		if bytes.Equal(r, tn5250.NullPrintRecord()) {
			text, err := scs.Decode(data)
			if err != nil {
				cl.t.Fatal(err)
			}
			return text, n + 1
		}
		if r[7]&tn5250.FlagLastChain != 0 {
			cl.t.Errorf("record %d: last of chain before the null record", n)
		}
		data = append(data, r[16:]...)
	}
}

// quiet checks that nothing comes for a while.
func (cl *client) quiet(d time.Duration) {
	cl.t.Helper()
	select {
	case r, ok := <-cl.recs:
		if ok {
			cl.t.Fatalf("a record while idle: % X", r)
		}
		cl.t.Fatal("connection closed while idle")
	case <-time.After(d):
	}
}

// closed checks that the server closes the connection.
func (cl *client) closed() {
	cl.t.Helper()
	select {
	case r, ok := <-cl.recs:
		if ok {
			cl.t.Fatalf("a record: % X", r)
		}
	case <-time.After(plugintest.Timeout):
		cl.t.Fatal("still connected")
	}
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(plugintest.Timeout); !ok(); {
		if time.Now().After(end) {
			t.Fatal(what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// An IBM-3812-1 with the variables of RFC 2877 section 8's example:
// I902, the test job in SCS (text, lines, a form feed, the ruler, code
// page 037), then the session stays open until the printer leaves.
func TestPrinter(t *testing.T) {
	cl := dialPrinter(t, "IBM-3812-1", "", "DEVNAME", "PCPRINTER", "IBMMSGQNAME", "QSYSOPR", "IBMMSGQLIB", "*LIBL",
		"IBMTRANSFORM", "0", "IBMFONT", "12", "IBMFORMFEED", "C", "IBMPPRSRC1", "\x01", "IBMPPRSRC2", "\x04", "IBMENVELOPE", "\xff")
	if code, dev := cl.startup(); code != "I902" || dev != "PCPRINTER" {
		t.Fatalf("start-up %s %s", code, dev)
	}
	text, records := cl.job()
	if records < 3 {
		t.Errorf("%d records: the job should span several", records)
	}
	pages := strings.Split(text, "\f")
	if len(pages) != 2 {
		t.Fatalf("%d pages:\n%s", len(pages), text)
	}
	lines := strings.Split(pages[0], "\n")
	for i, want := range map[int]string{
		0:  "PIPELETTE 5250 PRINTER TEST JOB 1",
		1:  "Printer PCPRINTER (IBM-3812-1) on system PIPELETT, printed ",
		2:  "Font 12, forms C, host print transform 0.",
		3:  "Type and model none, message queue *LIBL/QSYSOPR.",
		7:  "The quick brown fox jumps over the lazy dog. 0123456789",
		11: "         1         2         3         4         5         6         7         8",
		12: strings.Repeat("1234567890", 8),
		13: "|1        |11       |21                 |41                 |61                |",
		16: "40-4F    \u00a0 â ä à á ã å ç ñ ¢ . < ( + |",
		27: "F0-FF  0 1 2 3 4 5 6 7 8 9 ³ Û Ü Ù Ú",
		28: "Accents: café, naïve, Ærøskøbing, señor, Grüße.",
		34: "After one empty line.",
		49: "Line 50 of the page (absolute position).",
		52: "Line 53, two empty lines above.",
		53: "5. FORM FEED: the next line starts page 2.",
	} {
		if i >= len(lines) || !strings.HasPrefix(lines[i], want) {
			t.Errorf("line %d: want %q:\n%s", i+1, want, pages[0])
		}
	}
	for _, i := range []int{5, 35, 48, 50, 51} {
		if i < len(lines) && lines[i] != "" {
			t.Errorf("line %d not empty: %q", i+1, lines[i])
		}
	}
	if want := "PAGE 2\nEnd of test job 1.\n"; pages[1] != want {
		t.Errorf("page 2 %q, want %q", pages[1], want)
	}
	waitFor(t, "no print-jobs fact", func() bool { return cl.facts()["tn5250.print-jobs"] == "1" })
	f := cl.facts()
	for k, v := range map[string]string{
		"tn5250.printer": "IBM-3812-1", "tn5250.devname": "PCPRINTER", "tn5250.startup-response": "I902",
		"tn5250.printer.ibmfont": "12", "tn5250.printer.ibmpprsrc1": "01", "tn5250.printer.ibmenvelope": "FF",
		"telnet.mode": "tn5250",
	} {
		if f[k] != v {
			t.Errorf("fact %s = %q, want %q", k, f[k], v)
		}
	}
	cl.quiet(300 * time.Millisecond)
	cl.c.Close()
	waitFor(t, "the session outlived the printer", func() bool { return len(cl.srv.Sessions("telnet")) == 0 })
}

// Start-up errors (RFC 2877 9.3): the record, then the connection closed.
func TestPrinterRefused(t *testing.T) {
	for _, c := range []struct {
		name, term string
		kv         []string
		code       string
	}{
		{"not a printer type", "IBM-4214-2", []string{"IBMFONT", "12"}, "8903"},
		{"DBCS printer with host print transform", "IBM-5553-B01", []string{"IBMTRANSFORM", "1"}, "8903"},
		{"forms not C, U or A", "IBM-3812-1", []string{"IBMFORMFEED", "X"}, "8925"},
		{"not a device name", "IBM-3812-1", []string{"DEVNAME", "1PRT"}, "8925"},
		{"paper source not in the table", "IBM-3812-1", []string{"IBMPPRSRC1", "\x20"}, "8925"},
		{"IGC feature", "IBM-5553-B01", []string{"IBMIGCFEAT", "2424X0"}, "8925"},
	} {
		t.Run(c.name, func(t *testing.T) {
			cl := dialPrinter(t, c.term, "", c.kv...)
			if code, _ := cl.startup(); code != c.code {
				t.Errorf("code %s, want %s", code, c.code)
			}
			cl.closed()
		})
	}
}

// A device name in use by another session: 8902, device not available.
func TestPrinterInUse(t *testing.T) {
	first := dialPrinter(t, "IBM-3812-1", "", "DEVNAME", "TWICE")
	if code, _ := first.startup(); code != "I902" {
		t.Fatal(code)
	}
	first.job()
	second := dialPrinter(t, "IBM-3812-1", "", "DEVNAME", "twice")
	if code, dev := second.startup(); code != "8902" || dev != "TWICE" {
		t.Errorf("second session: %s %s", code, dev)
	}
	second.closed()
}

// Host print transform asked: I901 (less function), the job in SCS; no
// DEVNAME: a generated name.
func TestPrinterTransform(t *testing.T) {
	cl := dialPrinter(t, "IBM-3812-1", "", "IBMTRANSFORM", "1", "IBMMFRTYPMDL", "*HP4")
	code, dev := cl.startup()
	if code != "I901" || !strings.HasPrefix(dev, "PRT") {
		t.Fatalf("start-up %s %s", code, dev)
	}
	if text, _ := cl.job(); !strings.Contains(text, "Printer "+dev+" ") || !strings.Contains(text, "Type and model *HP4,") {
		t.Errorf("job:\n%s", text)
	}
}

// print_repeat_s: the job again.
func TestPrinterRepeat(t *testing.T) {
	cl := dialPrinter(t, "IBM-5553-B01", `{"print_repeat_s":1}`, "DEVNAME", "REPEAT")
	cl.startup()
	cl.job()
	if text, _ := cl.job(); !strings.HasPrefix(text, "PIPELETTE 5250 PRINTER TEST JOB 2\n") {
		t.Errorf("second job:\n%s", text)
	}
	if err := plugintest.Prepare(t, model.Listener{Proto: "telnet", Options: json.RawMessage(`{"print_repeat_s":-1}`)}); err == nil {
		t.Error("print_repeat_s -1 accepted")
	}
}

// RFC 2877 10.1 (figure 4's header) and 10.3 (figure 6).
func TestPrintRecord(t *testing.T) {
	if got, want := tn5250.NullPrintRecord(), unhex(t, "0011 12A0 0101 0A 0800 01 000000000000 00"); !bytes.Equal(got, want) {
		t.Errorf("null print record % X, want % X", got, want)
	}
	data := make([]byte, 0x85-16)
	got := tn5250.PrintRecord(tn5250.FlagFirstChain|tn5250.FlagLastChain, tn5250.OpPrint, data)
	if want := unhex(t, "0085 12A0 0101 0A 1800 01 000000000000"); !bytes.Equal(got[:16], want) || len(got) != 0x85 {
		t.Errorf("print record header % X, want % X", got[:16], want)
	}
}
