package tn5250_test

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/form/ibm5250"
	"github.com/nebuloss/pipelette/internal/ibm/ebcdic"
	"github.com/nebuloss/pipelette/internal/model"
	_ "github.com/nebuloss/pipelette/internal/plugins"
	"github.com/nebuloss/pipelette/internal/plugintest"
	"github.com/nebuloss/pipelette/internal/proto/telnet/tn5250"
	"github.com/nebuloss/pipelette/internal/server"
	"github.com/nebuloss/pipelette/internal/session"
)

const (
	iac  = 255
	dont = 254
	do   = 253
	wont = 252
	will = 251
	sb   = 250
	se   = 240
	eor  = 239

	optBinary  = 0
	optTType   = 24
	optEOR     = 25
	optEnviron = 39
)

// client is a scripted 5250 emulator, as TTerm and tn5250 behave: it
// agrees to BINARY, EOR, TERMINAL-TYPE and NEW-ENVIRON (sending the IBM
// USERVARs), and answers the 5250 query.
type client struct {
	t     *testing.T
	c     net.Conn
	term  string
	recs  chan []byte
	state map[[2]byte]bool
	// env answers a NEW-ENVIRON SEND (the bytes after SEND) with the
	// list after IS; nil: USER test and the IBM display variables.
	env func(send []byte) []byte
	// startups are the Startup Response Records' codes received.
	startups []string
	srv      *server.Server
}

// The default answer: IS VAR USER VALUE test USERVAR DEVNAME VALUE ...
// (RFC 4777).
func defaultEnv([]byte) []byte {
	b := []byte{0}
	b = append(append(append(b, "USER"...), 1), "test"...)
	return append(b, uservars("DEVNAME", "QPADEV0001", "KBDTYPE", "USB", "CODEPAGE", "37", "CHARSET", "697")...)
}

// uservars is USERVAR name VALUE value..., the values ESC-quoted
// (RFC 1572: bytes 0 to 3).
func uservars(kv ...string) []byte {
	var b []byte
	for i := 0; i+1 < len(kv); i += 2 {
		b = append(append(append(b, 3), kv[i]...), 1)
		for _, x := range []byte(kv[i+1]) {
			if x <= 3 {
				b = append(b, 2)
			}
			b = append(b, x)
		}
	}
	return b
}

func dial(t *testing.T, term string) *client { return dialEnv(t, term, nil) }

func dialEnv(t *testing.T, term string, env func([]byte) []byte) *client {
	srv := plugintest.NewServer(t, t.TempDir())
	plugintest.SetUsers(t, srv, "telnet", "telnet", plugintest.Users(t))
	a, err := srv.Open(model.Listener{Name: "telnet", Proto: "telnet", Addr: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := net.Dial("tcp", a.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	if env == nil {
		env = defaultEnv
	}
	cl := &client{t: t, c: c, term: term, recs: make(chan []byte, 32), state: map[[2]byte]bool{}, env: env, srv: srv}
	go cl.run()
	return cl
}

// session is the server side of the connection.
func (cl *client) session() *session.Session {
	cl.t.Helper()
	ss := cl.srv.Sessions("telnet")
	if len(ss) != 1 {
		cl.t.Fatalf("%d sessions", len(ss))
	}
	return ss[0]
}

func (cl *client) facts() map[string]string {
	out := map[string]string{}
	for _, f := range cl.session().Facts() {
		out[f.Key] = f.Value
	}
	return out
}

// sub sends IAC SB data IAC SE, IAC doubled.
func (cl *client) sub(data []byte) {
	b := []byte{iac, sb}
	for _, x := range data {
		if x == iac {
			b = append(b, iac)
		}
		b = append(b, x)
	}
	cl.raw(append(b, iac, se)...)
}

func (cl *client) raw(b ...byte) { cl.c.Write(b) }

func (cl *client) run() {
	defer close(cl.recs)
	r := bufio.NewReader(cl.c)
	var rec []byte
	for {
		x, err := r.ReadByte()
		if err != nil {
			return
		}
		if x != iac {
			rec = append(rec, x)
			continue
		}
		cmd, _ := r.ReadByte()
		switch cmd {
		case iac:
			rec = append(rec, iac)
		case eor:
			cl.recs <- rec
			rec = nil
		case do, dont, will, wont:
			opt, _ := r.ReadByte()
			key := [2]byte{cmd, opt}
			if cl.state[key] || cmd == dont || cmd == wont {
				continue
			}
			cl.state[key] = true
			wants := map[byte]bool{optBinary: true, optEOR: true, optTType: cmd == do, optEnviron: cmd == do}
			yes, no := byte(will), byte(wont)
			if cmd == will {
				yes, no = do, dont
			}
			if wants[opt] {
				cl.raw(iac, yes, opt)
			} else {
				cl.raw(iac, no, opt)
			}
		case sb:
			var d []byte
			for {
				b, _ := r.ReadByte()
				if b == iac {
					if n, _ := r.ReadByte(); n == se {
						break
					} else {
						d = append(d, n)
					}
					continue
				}
				d = append(d, b)
			}
			switch {
			case len(d) >= 2 && d[0] == optTType && d[1] == 1:
				cl.raw(append(append([]byte{iac, sb, optTType, 0}, cl.term...), iac, se)...)
			case len(d) >= 2 && d[0] == optEnviron && d[1] == 1:
				cl.sub(append([]byte{optEnviron, 0}, cl.env(d[2:])...))
			}
		}
	}
}

func (cl *client) send(op, flags byte, data []byte) {
	var b []byte
	for _, x := range ibm5250.Record(op, flags, data) {
		if x == iac {
			b = append(b, iac)
		}
		b = append(b, x)
	}
	cl.c.Write(append(b, iac, eor))
}

// display is what the client shows after a record: text by address,
// and the input fields' first cells (row, col from 0).
type display struct {
	rows, cols int
	text       string
	inputs     [][2]int
	cleared    byte // 0x40 Clear Unit, 0x20 Clear Unit Alternate
}

// next reads records until a display write, answering a query.
func (cl *client) next() display {
	cl.t.Helper()
	for {
		var rec []byte
		select {
		case r, ok := <-cl.recs:
			if !ok {
				cl.t.Fatal("connection closed")
			}
			rec = r
		case <-time.After(plugintest.Timeout):
			cl.t.Fatal("no record")
		}
		if len(rec) == 0x49 && rec[4] == 0x90 && rec[5] == 0x00 {
			// A Startup Response Record (RFC 4777 10).
			cl.startups = append(cl.startups, ebcdic.Decode(rec[16:20]))
			continue
		}
		_, d, err := ibm5250.Unwrap(rec)
		if err != nil {
			cl.t.Fatal(err)
		}
		if bytes.Equal(d, ibm5250.Query()) {
			reply := []byte{0, 0, 0x88, 0x00, 0x3A, 0xD9, 0x70, 0x80, 0x06, 0x00, 0x01, 0x01, 0x00}
			reply = append(reply, make([]byte, 16)...)
			reply = append(append(append(reply, 0x01), ebcdic.Encode("3477")...), ebcdic.Encode("FC ")...)
			reply = append(reply, make([]byte, 21)...)
			cl.send(ibm5250.OpPutGet, 0, reply)
			continue
		}
		return cl.parse(d)
	}
}

func (cl *client) parse(d []byte) display {
	cl.t.Helper()
	ds := display{rows: 24, cols: 80}
	cells := map[int]byte{}
	row, col := 0, 0
	put := func(b byte) {
		cells[row*ds.cols+col] = b
		col++
	}
	for i := 0; i < len(d); i++ {
		switch d[i] {
		case 0x04:
			switch d[i+1] {
			case ibm5250.CmdClearUnit:
				ds.cleared = d[i+1]
				i++
			case ibm5250.CmdClearUnitAlt:
				ds.cleared, ds.rows, ds.cols = d[i+1], 27, 132
				i += 2
			case ibm5250.CmdWriteToDisplay, ibm5250.CmdReadMDTFields:
				i += 3
			default:
				cl.t.Fatalf("command %02X", d[i+1])
			}
		case ibm5250.OrdSOH:
			i += 1 + int(d[i+1])
		case ibm5250.OrdSBA, ibm5250.OrdIC:
			if d[i] == ibm5250.OrdSBA {
				row, col = int(d[i+1])-1, int(d[i+2])-1
			}
			i += 2
		case ibm5250.OrdSF:
			put(' ')
			ds.inputs = append(ds.inputs, [2]int{row, col})
			i += 5
		case ibm5250.OrdRA:
			to := (int(d[i+1])-1)*ds.cols + int(d[i+2]) - 1
			for row*ds.cols+col <= to {
				put(d[i+3])
			}
			i += 3
		default:
			if d[i] < 0x40 {
				put(' ') // a display attribute
			} else {
				put(d[i])
			}
		}
	}
	var sb strings.Builder
	for a := 0; a < ds.rows*ds.cols; a++ {
		if a%ds.cols == 0 {
			sb.WriteByte('\n')
		}
		if c, ok := cells[a]; ok && c >= 0x40 {
			sb.WriteString(ebcdic.Decode([]byte{c}))
		} else {
			sb.WriteByte(' ')
		}
	}
	ds.text = sb.String()
	return ds
}

// key sends an AID and fields.
func (cl *client) key(aid byte, fields map[[2]int]string) {
	d := []byte{1, 1, aid}
	for at, text := range fields {
		d = append(append(d, ibm5250.OrdSBA, byte(at[0]+1), byte(at[1]+1)), ebcdic.Encode(text)...)
	}
	cl.send(ibm5250.OpPutGet, 0, d)
}

func expect(t *testing.T, ds display, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(ds.text, w) {
			t.Fatalf("display lacks %q:%s", w, ds.text)
		}
	}
}

// A 27x132 3477-FC: Clear Unit Alternate, sign on (USER from
// NEW-ENVIRON filled in), the terminal display, Attention on the keys
// display, sign off.
func TestWide(t *testing.T) {
	cl := dial(t, "IBM-3477-FC")
	ds := cl.next()
	if ds.cleared != ibm5250.CmdClearUnitAlt {
		t.Errorf("cleared with %02X, want Clear Unit Alternate", ds.cleared)
	}
	expect(t, ds, "Sign On", "QPADEV0001", "IBM-3477-FC", "27 x 132", "TEST")
	if len(ds.inputs) != 2 {
		t.Fatalf("inputs %v", ds.inputs)
	}
	cl.key(ibm5250.AIDEnter, map[[2]int]string{ds.inputs[1]: "wrong"})
	ds = cl.next()
	expect(t, ds, "CPF1120")
	cl.key(ibm5250.AIDEnter, map[[2]int]string{ds.inputs[1]: plugintest.Password})
	ds = cl.next()
	expect(t, ds, "5250 TEST MENU", plugintest.User)
	cl.key(ibm5250.AIDEnter, map[[2]int]string{ds.inputs[0]: "4"})
	ds = cl.next()
	expect(t, ds, "3477-FC", "KBDTYPE=USB", "Code page       37", "Device name     QPADEV0001")
	cl.key(ibm5250.AIDF3, nil)
	ds = cl.next()
	cl.key(ibm5250.AIDEnter, map[[2]int]string{ds.inputs[0]: "3"})
	cl.next()
	cl.send(ibm5250.OpNoOp, ibm5250.FlagATN, nil)
	expect(t, cl.next(), "Key       Attention")
	cl.key(0x37, nil) // F7
	expect(t, cl.next(), "Key       F7", "Attention F7")
	cl.key(ibm5250.AIDF3, nil)
	cl.next()
	cl.key(ibm5250.AIDF3, nil)
	ds = cl.next()
	expect(t, ds, "5250 TEST MENU")
	cl.key(ibm5250.AIDEnter, map[[2]int]string{ds.inputs[0]: "90"})
	select {
	case _, ok := <-cl.recs:
		if ok {
			t.Error("a record after signing off")
		}
	case <-time.After(plugintest.Timeout):
		t.Error("still connected after signing off")
	}
}

// A 5555-C01 is 24x80: Clear Unit.
func TestNarrow(t *testing.T) {
	cl := dial(t, "IBM-5555-C01")
	ds := cl.next()
	if ds.cleared != ibm5250.CmdClearUnit {
		t.Errorf("cleared with %02X, want Clear Unit", ds.cleared)
	}
	expect(t, ds, "Sign On", "24 x 80")
}

func TestRecord(t *testing.T) {
	rec := ibm5250.Record(ibm5250.OpPutGet, ibm5250.FlagATN, []byte{1, 2, 3})
	if want := []byte{0, 13, 0x12, 0xA0, 0, 0, 4, 0x40, 0, 3, 1, 2, 3}; !bytes.Equal(rec, want) {
		t.Errorf("Record % x, want % x", rec, want)
	}
	h, d, err := ibm5250.Unwrap(rec)
	if err != nil || h.Op != ibm5250.OpPutGet || h.Flags != ibm5250.FlagATN || !bytes.Equal(d, []byte{1, 2, 3}) {
		t.Errorf("Unwrap %+v % x %v", h, d, err)
	}
	for _, bad := range [][]byte{{0, 5}, append([]byte{0, 99}, rec[2:]...), append([]byte{0, 13, 0x12, 0xA1}, rec[4:]...)} {
		if _, _, err := ibm5250.Unwrap(bad); err == nil {
			t.Errorf("% x accepted", bad)
		}
	}
}

func unhex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(strings.Join(strings.Fields(s), ""))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// RFC 4777 5.1 step 9 and the DUMMYUSR trace of section 5; 5.2 step 6;
// draft-garvey-networking-rfc4777bis-02 5.3 step 7.
func TestPasswordSubstitutes(t *testing.T) {
	cases := []struct {
		name, user, pw, rs, cs, want string
		f                            func(string, string, []byte, []byte) ([]byte, error)
	}{
		{"DES 5.1", "USER123", "ABCDEFG", "7D4C2319F28004B2", "08BEF662D851F4B1", "5A58BD50E4DD9B5F", tn5250.DESSubstitute},
		{"DES trace", "DUMMYUSR", "DUMMYPW", "7D3E488F18080404", "4E4142334E414233", "DFB0402F22ABA3BA", tn5250.DESSubstitute},
		{"DES lower case", "user123", "abcdefg", "7D4C2319F28004B2", "08BEF662D851F4B1", "5A58BD50E4DD9B5F", tn5250.DESSubstitute},
		{"SHA-1 5.2", "USER123", "AbCdEfGh123?+", "3E3A71C78795E5F5", "B1C806D5D377D994", "E7FAB5F034BEDA42E91F439DD07532A24140E3DD", tn5250.SHA1Substitute},
		{"PBKDF2 bis 5.3", "USER123", "AbCdEfGh123?+", "3E3A71C78795E5F5", "B1C806D5D377D994",
			"81AE4149D6EBCDA8FBF2DFC5D5585D4F 6F14D12C6F42A8A8ECD7AEB9AE4D5924 6CF602E08612752203CB0550D5F70D41 176BD3CCB044E337222706023D5C4A75", tn5250.PBKDF2Substitute},
	}
	for _, c := range cases {
		got, err := c.f(c.user, c.pw, unhex(t, c.rs), unhex(t, c.cs))
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if want := unhex(t, c.want); !bytes.Equal(got, want) {
			t.Errorf("%s: % X, want % X", c.name, got, want)
		}
	}
	salt, err := tn5250.PBKDF2Salt("USER123", "AbCdEfGh123?+")
	if want := unhex(t, "AFD1D1EC977FF49E7E88B6CC114E0E18 1DA6A56FE4C66598952EF22F88C37B4D"); err != nil || !bytes.Equal(salt, want) {
		t.Errorf("salt % X %v", salt, err)
	}
	tok, err := tn5250.PBKDF2Token("USER123", "AbCdEfGh123?+")
	if want := unhex(t, "C5DD3B0245DBB729492254704EA8A2AA 386611BCBADDFD150E5BECB47D3AF854 3D5F03DAD7CC9B32B830063D0B3EE526 A29D65DA522D0053EF8571F572F84338"); err != nil || !bytes.Equal(tok, want) {
		t.Errorf("token % X %v", tok, err)
	}
	// Lengths the RFC refuses; 9 and 10 characters are computed.
	seed := make([]byte, 8)
	for _, c := range [][2]string{{"", "pw"}, {"ELEVENCHARS", "pw"}, {"U", ""}, {"U", "ELEVENCHARS"}} {
		if _, err := tn5250.DESSubstitute(c[0], c[1], seed, seed); err == nil {
			t.Errorf("DES %q/%q accepted", c[0], c[1])
		}
	}
	a, err1 := tn5250.DESSubstitute("TENCHARSID", "PASSWORD9X", seed, seed)
	b, err2 := tn5250.DESSubstitute("TENCHARSID", "PASSWORD9Y", seed, seed)
	if err1 != nil || err2 != nil || bytes.Equal(a, b) {
		t.Errorf("10 characters: % X % X %v %v", a, b, err1, err2)
	}
}

func TestPasswordForm(t *testing.T) {
	zero, seed := make([]byte, 8), []byte("NAB3NAB3")
	for _, c := range []struct {
		cs   []byte
		sub  int
		want string
	}{
		{nil, 7, tn5250.FormPlain}, {zero, 7, tn5250.FormPlain}, {nil, 0, ""}, {nil, 129, ""},
		{seed, 8, tn5250.FormDES}, {seed, 20, tn5250.FormSHA1}, {seed, 64, tn5250.FormPBKDF2},
		{seed, 7, ""}, {[]byte("short"), 8, ""},
	} {
		if got := tn5250.PasswordForm(c.cs, make([]byte, c.sub)); got != c.want {
			t.Errorf("%q, %d bytes: %q, want %q", c.cs, c.sub, got, c.want)
		}
	}
}

// RFC 4777 section 5's trace: the server's SEND with seed 7D3E488F18080404.
func TestSeedRequest(t *testing.T) {
	want := unhex(t, "03 49 42 4D 52 53 45 45 44 7D 3E 48 8F 18 08 04 04 03 49 42 4D 53 55 42 53 50 57 03 00")
	if got := tn5250.SeedRequest(unhex(t, "7D3E488F18080404")); !bytes.Equal(got, want) {
		t.Errorf("% X", got)
	}
	for i := 0; i < 200; i++ {
		if s := tn5250.NewSeed(); len(s) != 8 || bytes.ContainsAny(s, "\x00\x01\x02\x03") {
			t.Fatalf("seed % X", s)
		}
	}
}

// RFC 4777 10.1 and 10.2, figures 1 and 2.
func TestStartupResponse(t *testing.T) {
	ok := unhex(t, "004912A090000560060020C0003D0000C9F9F0F2E3C1D9C7C5E34040D7C3D7D9 C9D5E3C5D940"+strings.Repeat("00", 35))
	bad := unhex(t, "004912A09000056006008200003D0000F8F9F0F2E3C1D9C7C5E34040D7C3D7D9 C9D5E3C5D940"+strings.Repeat("00", 35))
	if got := tn5250.StartupResponse("I902", "TARGET", "PCPRINTER"); !bytes.Equal(got, ok) {
		t.Errorf("I902:\n% X\n% X", got, ok)
	}
	if got := tn5250.StartupResponse("8902", "TARGET", "PCPRINTER"); !bytes.Equal(got, bad) {
		t.Errorf("8902:\n% X\n% X", got, bad)
	}
}

// signOnEnv answers the seed request (a SEND naming IBMRSEED<seed>) with
// USER, IBMRSEED, IBMSUBSPW from sub(seed) and IBMSENDCONFREC=YES; other
// SENDs get the default answer.
func signOnEnv(user string, sub func(seed []byte) (clientSeed, pw []byte)) func([]byte) []byte {
	return func(send []byte) []byte {
		i := bytes.Index(send, []byte("IBMRSEED"))
		if i < 0 || len(send) < i+16 {
			return defaultEnv(send)
		}
		cs, pw := sub(send[i+8 : i+16])
		b := []byte{0}
		b = append(append(append(b, "USER"...), 1), user...)
		return append(b, uservars("DEVNAME", "QPADEV0001", "IBMRSEED", string(cs), "IBMSUBSPW", string(pw), "IBMSENDCONFREC", "YES")...)
	}
}

func plain(pw string) func([]byte) ([]byte, []byte) {
	return func([]byte) ([]byte, []byte) { return nil, []byte(pw) }
}

func checkStartups(t *testing.T, cl *client, want string) {
	t.Helper()
	if len(cl.startups) != 1 || cl.startups[0] != want {
		t.Errorf("Startup Response Records %q, want %s", cl.startups, want)
	}
}

// The plain-text form (empty client seed) checked against the account:
// the sign-on display is skipped; the password stays out of the
// environment.
func TestAutoSignOnPlain(t *testing.T) {
	cl := dialEnv(t, "IBM-3477-FC", signOnEnv("TEST", plain(plugintest.Password)))
	expect(t, cl.next(), "5250 TEST MENU", plugintest.User)
	checkStartups(t, cl, "I902")
	f := cl.facts()
	if f["tn5250.auto-signon"] != "I902" || f["tn5250.auto-signon.check"] != "password" || f["tn5250.auto-signon.form"] != "plain" || f["tn5250.auto-signon.server-seed"] == "" {
		t.Errorf("facts %v", f)
	}
	if _, ok := f["tn5250.auto-signon.substitute"]; ok {
		t.Error("a plain password recorded as a substitute")
	}
	if v := cl.session().Env()["IBMSUBSPW"]; strings.Contains(v, plugintest.Password) {
		t.Errorf("IBMSUBSPW in the environment: %q", v)
	}
}

// A wrong password: 0004, the sign-on display with the message, then a
// typed sign-on.
func TestAutoSignOnWrong(t *testing.T) {
	cl := dialEnv(t, "IBM-5555-C01", signOnEnv("TEST", plain("wrong")))
	ds := cl.next()
	expect(t, ds, "Sign On", "0004 Automatic sign-on refused", "TEST")
	checkStartups(t, cl, "0004")
	if f := cl.facts(); f["tn5250.auto-signon"] != "0004" || f["tn5250.auto-signon.check"] != "refused" {
		t.Errorf("facts %v", f)
	}
	cl.key(ibm5250.AIDEnter, map[[2]int]string{ds.inputs[1]: plugintest.Password})
	expect(t, cl.next(), "5250 TEST MENU")
}

// Substitutes sign on to an account without a password; the seeds and the substitute
// are facts a tester can check.
func TestAutoSignOnSubstituteGuest(t *testing.T) {
	cs := unhex(t, "B1C806D5D377D994")
	for _, f := range []struct {
		form string
		sub  func(string, string, []byte, []byte) ([]byte, error)
	}{{tn5250.FormDES, tn5250.DESSubstitute}, {tn5250.FormSHA1, tn5250.SHA1Substitute}, {tn5250.FormPBKDF2, tn5250.PBKDF2Substitute}} {
		t.Run(f.form, func(t *testing.T) {
			var seed, sub []byte
			cl := dialEnv(t, "IBM-3179-2", signOnEnv("GUEST", func(s []byte) ([]byte, []byte) {
				var err error
				seed = append([]byte(nil), s...)
				sub, err = f.sub("GUEST", "anything", s, cs)
				if err != nil {
					t.Error(err)
				}
				return cs, sub
			}))
			expect(t, cl.next(), "5250 TEST MENU", plugintest.Guest)
			checkStartups(t, cl, "I902")
			facts := cl.facts()
			want := map[string]string{
				"tn5250.auto-signon":             "I902",
				"tn5250.auto-signon.check":       "no password",
				"tn5250.auto-signon.form":        f.form,
				"tn5250.auto-signon.user":        "GUEST",
				"tn5250.auto-signon.server-seed": strings.ToUpper(hex.EncodeToString(seed)),
				"tn5250.auto-signon.client-seed": "B1C806D5D377D994",
				"tn5250.auto-signon.substitute":  strings.ToUpper(hex.EncodeToString(sub)),
			}
			for k, v := range want {
				if facts[k] != v {
					t.Errorf("%s = %q, want %q", k, facts[k], v)
				}
			}
		})
	}
}

// A substitute for an account with a password cannot be checked: I906,
// the sign-on display.
func TestAutoSignOnSubstituteHashed(t *testing.T) {
	cs := unhex(t, "08BEF662D851F4B1")
	cl := dialEnv(t, "IBM-3179-2", signOnEnv("TEST", func(s []byte) ([]byte, []byte) {
		sub, _ := tn5250.DESSubstitute("TEST", plugintest.Password, s, cs)
		return cs, sub
	}))
	expect(t, cl.next(), "Sign On", "I906 Auto sign-on: des substitute")
	checkStartups(t, cl, "I906")
}
