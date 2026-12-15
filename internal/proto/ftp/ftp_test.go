package ftp_test

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/model"
	_ "github.com/nebuloss/pipelette/internal/plugins"
	"github.com/nebuloss/pipelette/internal/plugintest"
	"github.com/nebuloss/pipelette/internal/proto/ftp"
)

func TestOptionsChecked(t *testing.T) {
	for _, o := range []ftp.Options{
		{PassivePorts: "40000-40100"},
		{PassivePorts: "40000"},
		{PassiveAddress: "192.0.2.7"},
		{Anonymous: true},
	} {
		if err := plugintest.Prepare(t, model.Listener{Proto: "ftp", Addr: "127.0.0.1:0", Options: plugintest.Options(t, o)}); err != nil {
			t.Errorf("%+v refused: %v", o, err)
		}
	}
	for _, o := range []ftp.Options{
		{PassivePorts: "70000"},
		{PassivePorts: "0-10"},
		{PassivePorts: "50-40"},
		{PassivePorts: "a-b"},
		{PassiveAddress: "2001:db8::1"},
		{PassiveAddress: "ftp.example"},
		{IdleSeconds: -1},
	} {
		if err := plugintest.Prepare(t, model.Listener{Proto: "ftp", Addr: "127.0.0.1:0", Options: plugintest.Options(t, o)}); err == nil {
			t.Errorf("%+v accepted", o)
		}
	}
}

func start(t *testing.T, o ftp.Options) string {
	return plugintest.Start(t, model.Listener{Proto: "ftp", Options: plugintest.Options(t, o)})["ftp"]
}

// client is a scripted FTP client.
type client struct {
	t    *testing.T
	nc   net.Conn
	tp   *textproto.Conn
	addr string
}

// dial connects and reads the 220 greeting.
func dial(t *testing.T, addr string) (*client, string) {
	t.Helper()
	nc, err := net.DialTimeout("tcp", addr, plugintest.Timeout)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { nc.Close() })
	nc.SetDeadline(time.Now().Add(4 * plugintest.Timeout))
	c := &client{t: t, nc: nc, tp: textproto.NewConn(nc), addr: addr}
	return c, c.expect(220)
}

// signIn dials and signs in as the test account.
func signIn(t *testing.T, addr string) *client {
	t.Helper()
	c, _ := dial(t, addr)
	c.do(331, "USER "+plugintest.User)
	c.do(230, "PASS "+plugintest.Password)
	return c
}

func (c *client) send(line string) {
	c.t.Helper()
	if err := c.tp.PrintfLine("%s", line); err != nil {
		c.t.Fatal(err)
	}
}

// expect reads a reply and checks its code.
func (c *client) expect(code int) string {
	c.t.Helper()
	got, msg, err := c.tp.ReadResponse(0)
	if err != nil {
		c.t.Fatalf("reading the reply: %v", err)
	}
	if got != code {
		c.t.Fatalf("reply %d %q, want %d", got, msg, code)
	}
	return msg
}

// do sends a command and checks the reply's code.
func (c *client) do(code int, line string) string {
	c.t.Helper()
	c.send(line)
	return c.expect(code)
}

var (
	pasvRe = regexp.MustCompile(`\((\d+),(\d+),(\d+),(\d+),(\d+),(\d+)\)`)
	epsvRe = regexp.MustCompile(`\(\|\|\|(\d+)\|\)`)
)

// pasv opens a data connection with PASV.
func (c *client) pasv() net.Conn {
	c.t.Helper()
	m := pasvRe.FindStringSubmatch(c.do(227, "PASV"))
	if m == nil {
		c.t.Fatal("PASV reply without an address")
	}
	n := make([]int, 6)
	for i := range n {
		n[i], _ = strconv.Atoi(m[i+1])
	}
	return c.dialData(fmt.Sprintf("%d.%d.%d.%d:%d", n[0], n[1], n[2], n[3], n[4]<<8|n[5]))
}

// epsv opens a data connection with EPSV, to the control connection's
// host (RFC 2428 3).
func (c *client) epsv() net.Conn {
	c.t.Helper()
	m := epsvRe.FindStringSubmatch(c.do(229, "EPSV"))
	if m == nil {
		c.t.Fatal("EPSV reply without a port")
	}
	host, _, _ := net.SplitHostPort(c.addr)
	return c.dialData(net.JoinHostPort(host, m[1]))
}

func (c *client) dialData(addr string) net.Conn {
	c.t.Helper()
	dc, err := net.DialTimeout("tcp", addr, plugintest.Timeout)
	if err != nil {
		c.t.Fatal(err)
	}
	c.t.Cleanup(func() { dc.Close() })
	dc.SetDeadline(time.Now().Add(4 * plugintest.Timeout))
	return dc
}

// get runs a command that sends data (RETR, LIST...) and returns it.
func (c *client) get(open func() net.Conn, line string) []byte {
	c.t.Helper()
	dc := open()
	c.do(150, line)
	b, err := io.ReadAll(dc)
	if err != nil {
		c.t.Fatal(err)
	}
	c.expect(226)
	return b
}

// put runs a command that receives data (STOR, APPE).
func (c *client) put(open func() net.Conn, line string, data []byte) {
	c.t.Helper()
	dc := open()
	c.do(150, line)
	if _, err := dc.Write(data); err != nil {
		c.t.Fatal(err)
	}
	dc.Close()
	c.expect(226)
}

func (c *client) quit() {
	c.t.Helper()
	c.do(221, "QUIT")
	if _, err := c.tp.ReadLine(); err == nil {
		c.t.Error("connection still open after QUIT")
	}
}

// crlf.txt of the seeded tree.
const crlfTxt = "first line\r\nsecond line\r\nthird line\r\n"

// RFC 959 5.4: 220 on connection (multi-line, 4.2), 331 then 230, 221 on
// QUIT, then the server closes.
func TestSignIn(t *testing.T) {
	addr := start(t, ftp.Options{})
	c, banner := dial(t, addr)
	if !strings.Contains(banner, "pipelette") || !strings.Contains(banner, "\n") {
		t.Errorf("banner %q", banner)
	}
	c.do(530, "PWD")
	c.do(530, "LIST")
	c.do(215, "SYST")
	c.do(503, "PASS secret")
	c.do(331, "USER "+plugintest.User)
	c.do(230, "PASS "+plugintest.Password)
	c.do(202, "PASS again")
	if got := c.do(257, "PWD"); !strings.HasPrefix(got, `"/"`) {
		t.Errorf("PWD: %q", got)
	}
	c.do(200, "NOOP")
	c.do(530, "USER other")
	c.quit()
}

// Three wrong passwords end the connection; an unknown name is no
// different from a wrong password.
func TestSignInRefused(t *testing.T) {
	addr := start(t, ftp.Options{})
	c, _ := dial(t, addr)
	c.do(331, "USER nobody")
	c.do(530, "PASS x")
	c.do(331, "USER "+plugintest.User)
	c.do(530, "PASS wrong")
	c.do(331, "USER "+plugintest.User)
	c.do(530, "PASS wrong")
	if _, err := c.tp.ReadLine(); err == nil {
		t.Error("connection still open after three wrong passwords")
	}
}

// An account without a password is signed in by USER alone (230, RFC
// 959 4.1.1); a PASS sent anyway is superfluous (202).
func TestNoPasswordAndAnonymous(t *testing.T) {
	addr := start(t, ftp.Options{})
	c, _ := dial(t, addr)
	if got := c.do(230, "USER "+plugintest.Guest); !strings.Contains(got, plugintest.Guest) {
		t.Errorf("USER guest: %q", got)
	}
	c.do(202, "PASS anything")
	c.get(c.pasv, "NLST")
	c.quit()

	c, _ = dial(t, addr)
	c.do(331, "USER anonymous")
	c.do(530, "PASS me@example.org")

	addr = start(t, ftp.Options{Anonymous: true})
	for _, name := range []string{"anonymous", "ftp", "Anonymous"} {
		c, _ = dial(t, addr)
		c.do(331, "USER "+name)
		if got := c.do(230, "PASS me@example.org"); !strings.Contains(got, "anonymous") {
			t.Errorf("%s: %q", name, got)
		}
		c.get(c.pasv, "NLST")
		c.quit()
	}
}

var lsRe = regexp.MustCompile(`^[-d][-rwx]{9} +\d+ \S+ +\S+ +\d+ [A-Z][a-z]{2} [ 1-3]\d ( \d{4}|\d\d:\d\d) (.+)$`)

func TestList(t *testing.T) {
	addr := start(t, ftp.Options{})
	c := signIn(t, addr)
	for name, open := range map[string]func() net.Conn{"PASV": c.pasv, "EPSV": c.epsv} {
		list := string(c.get(open, "LIST"))
		if !strings.HasSuffix(list, "\r\n") {
			t.Errorf("%s LIST does not end in CR LF: %q", name, list)
		}
		seen := map[string]bool{}
		for _, l := range strings.Split(strings.TrimSuffix(list, "\r\n"), "\r\n") {
			m := lsRe.FindStringSubmatch(l)
			if m == nil {
				t.Errorf("%s LIST: not an ls -l line: %q", name, l)
				continue
			}
			seen[m[2]] = true
		}
		for _, want := range []string{"README.txt", "crlf.txt", "upload", "readonly"} {
			if !seen[want] {
				t.Errorf("%s LIST: no %s in %q", name, want, list)
			}
		}
	}
	if got := string(c.get(c.pasv, "LIST /crlf.txt")); !strings.Contains(got, " 37 Aug  1  1978 /crlf.txt\r\n") {
		t.Errorf("LIST of a file: %q", got)
	}
	names := string(c.get(c.pasv, "NLST /names"))
	if strings.Contains(names, ".hidden") || !strings.Contains(names, "with spaces.txt\r\n") {
		t.Errorf("NLST /names: %q", names)
	}
	if got := string(c.get(c.pasv, "LIST -la /names")); !strings.Contains(got, " .hidden\r\n") {
		t.Errorf("LIST -la: no dot file: %q", got)
	}
	if got := string(c.get(c.epsv, "NLST /unicode/*.txt")); !strings.Contains(got, "/unicode/日本語.txt\r\n") {
		t.Errorf("NLST with a pattern: %q", got)
	}
	c.do(450, "LIST /nowhere")
	c.do(425, "LIST")
}

func TestRetrTypes(t *testing.T) {
	addr := start(t, ftp.Options{})
	c := signIn(t, addr)
	c.do(200, "TYPE I")
	if got := string(c.get(c.pasv, "RETR /crlf.txt")); got != crlfTxt {
		t.Errorf("RETR crlf.txt, TYPE I: %q", got)
	}
	readme := c.get(c.epsv, "RETR README.txt")
	if c.do(213, "SIZE README.txt") != strconv.Itoa(len(readme)) {
		t.Error("SIZE in TYPE I is not the file size")
	}
	// TYPE A: LF becomes CR LF on the wire (RFC 959 3.1.1.1); a CR LF
	// already there stays as it is.
	c.do(200, "TYPE A")
	want := bytes.ReplaceAll(readme, []byte("\n"), []byte("\r\n"))
	if got := c.get(c.pasv, "RETR README.txt"); !bytes.Equal(got, want) {
		t.Errorf("RETR README.txt, TYPE A: %q", got)
	}
	if c.do(213, "SIZE README.txt") != strconv.Itoa(len(want)) {
		t.Error("SIZE in TYPE A is not the size on the wire (RFC 3659 4)")
	}
	if got := string(c.get(c.epsv, "RETR crlf.txt")); got != crlfTxt {
		t.Errorf("RETR crlf.txt, TYPE A: %q", got)
	}
	c.do(200, "TYPE A N")
	c.do(200, "TYPE L 8")
	c.do(550, "RETR /nowhere")
	c.do(550, "RETR /upload")
	c.do(550, "SIZE /upload")
	c.do(425, "RETR crlf.txt")
}

func TestStorRetr(t *testing.T) {
	addr := start(t, ftp.Options{})
	c := signIn(t, addr)
	c.do(250, "CWD /upload")
	c.do(200, "TYPE I")
	var bin []byte
	for i := 0; i < 70000; i++ {
		bin = append(bin, byte(i), byte(i>>8))
	}
	c.put(c.pasv, "STOR all bytes.bin", bin)
	if got := c.get(c.epsv, "RETR /upload/all bytes.bin"); !bytes.Equal(got, bin) {
		t.Errorf("round trip in TYPE I: %d bytes back of %d", len(got), len(bin))
	}
	if c.do(213, "SIZE all bytes.bin") != strconv.Itoa(len(bin)) {
		t.Error("SIZE after STOR")
	}
	// TYPE A upload: CR LF becomes LF, a lone CR stays.
	c.do(200, "TYPE A")
	c.put(c.epsv, "STOR text.txt", []byte("one\r\ntwo\r\nthree\rfour\r\n"))
	c.do(200, "TYPE I")
	if got := string(c.get(c.pasv, "RETR text.txt")); got != "one\ntwo\nthree\rfour\n" {
		t.Errorf("TYPE A upload stored %q", got)
	}
	// STOR replaces; APPE appends.
	c.put(c.pasv, "STOR text.txt", []byte("new\n"))
	c.put(c.pasv, "APPE text.txt", []byte("more\n"))
	c.put(c.pasv, "APPE fresh.txt", []byte("fresh\n"))
	if got := string(c.get(c.pasv, "RETR text.txt")); got != "new\nmore\n" {
		t.Errorf("STOR then APPE: %q", got)
	}
	if got := string(c.get(c.pasv, "RETR fresh.txt")); got != "fresh\n" {
		t.Errorf("APPE to a new file: %q", got)
	}
	c.pasv()
	c.do(550, "STOR /readonly/x")
	c.do(550, "STOR /big/10MiB.bin")
	c.do(550, "STOR /upload")
	c.do(213, "MDTM text.txt")
}

// Without a data port, STOR, APPE and REST + STOR answer 425 and leave
// the file as it was (RFC 959: the file is not touched on a 425).
func TestStorWithoutDataPort(t *testing.T) {
	addr := start(t, ftp.Options{})
	c := signIn(t, addr)
	c.do(250, "CWD /upload")
	c.do(200, "TYPE I")
	c.put(c.pasv, "STOR keep.txt", []byte("keep me\n"))
	c.do(425, "STOR keep.txt")
	c.do(350, "REST 2")
	c.do(425, "STOR keep.txt")
	c.do(425, "APPE new.txt")
	if got := string(c.get(c.pasv, "RETR keep.txt")); got != "keep me\n" {
		t.Errorf("after the refused uploads: %q", got)
	}
	c.do(550, "SIZE new.txt")
}

// REST STREAM (RFC 3659 5): the marker is a byte count on the wire.
func TestRest(t *testing.T) {
	addr := start(t, ftp.Options{})
	c := signIn(t, addr)
	c.do(200, "TYPE I")
	c.do(350, "REST 5")
	if got := string(c.get(c.pasv, "RETR crlf.txt")); got != crlfTxt[5:] {
		t.Errorf("REST 5 RETR: %q", got)
	}
	// The marker lasts one transfer.
	if got := string(c.get(c.pasv, "RETR crlf.txt")); got != crlfTxt {
		t.Errorf("RETR after a restarted one: %q", got)
	}
	c.do(350, fmt.Sprint("REST ", len(crlfTxt)))
	if got := c.get(c.pasv, "RETR crlf.txt"); len(got) != 0 {
		t.Errorf("REST at the end: %q", got)
	}
	c.do(350, fmt.Sprint("REST ", len(crlfTxt)+1))
	c.do(554, "RETR crlf.txt")
	c.do(501, "REST -1")

	// TYPE A: every marker on the wire, including between the CR and the
	// LF the server adds.
	readme := c.get(c.pasv, "RETR README.txt")
	c.do(200, "TYPE A")
	wire := bytes.ReplaceAll(readme, []byte("\n"), []byte("\r\n"))
	cr := bytes.IndexByte(wire, '\r')
	for _, k := range []int{1, cr, cr + 1, cr + 2, len(wire)} {
		c.do(350, fmt.Sprint("REST ", k))
		if got := c.get(c.epsv, "RETR README.txt"); !bytes.Equal(got, wire[k:]) {
			t.Errorf("TYPE A REST %d: %q", k, got[:min(len(got), 40)])
		}
	}

	// A resumed upload.
	c.do(200, "TYPE I")
	whole := []byte(strings.Repeat("0123456789", 1000))
	c.put(c.pasv, "STOR /upload/r.bin", whole[:4321])
	c.do(350, "REST 4321")
	c.put(c.pasv, "STOR /upload/r.bin", whole[4321:])
	if got := c.get(c.pasv, "RETR /upload/r.bin"); !bytes.Equal(got, whole) {
		t.Errorf("resumed upload: %d bytes", len(got))
	}
	c.do(350, "REST 10")
	c.do(554, "STOR /upload/new.bin")
}

// RFC 959 Appendix II: a quote in a directory name is doubled in 257.
func TestDirectories(t *testing.T) {
	addr := start(t, ftp.Options{})
	c := signIn(t, addr)
	if got := c.do(257, "MKD /upload/d"); !strings.HasPrefix(got, `"/upload/d" `) {
		t.Errorf("MKD: %q", got)
	}
	if got := c.do(257, `XMKD /upload/foo"bar`); !strings.HasPrefix(got, `"/upload/foo""bar" `) {
		t.Errorf("MKD with a quote: %q", got)
	}
	c.do(250, "CWD /upload/d")
	if got := c.do(257, "XPWD"); !strings.HasPrefix(got, `"/upload/d"`) {
		t.Errorf("PWD: %q", got)
	}
	c.do(200, "TYPE I")
	c.put(c.pasv, "STOR f", []byte("x"))
	c.do(200, "CDUP")
	c.do(550, "RMD d")
	c.do(550, "RMD d/f")
	c.do(550, "DELE d")
	c.do(250, "DELE d/f")
	c.do(250, "XRMD d")
	c.do(550, "CWD d")
	c.do(550, "CWD /crlf.txt")
	c.do(250, "XCWD ..")
	c.do(200, "XCUP")
	c.do(550, "MKD /readonly/x")
	c.do(550, "DELE /readonly/locked.txt")
	c.do(550, "MKD /upload")
}

func TestRename(t *testing.T) {
	addr := start(t, ftp.Options{})
	c := signIn(t, addr)
	c.do(503, "RNTO /upload/x")
	c.do(350, "RNFR /crlf.txt")
	c.do(250, "RNTO /upload/moved.txt")
	c.do(550, "SIZE /crlf.txt")
	c.do(213, "SIZE /upload/moved.txt")
	// RNTO must follow RNFR at once.
	c.do(350, "RNFR /upload/moved.txt")
	c.do(200, "NOOP")
	c.do(503, "RNTO /upload/again.txt")
	c.do(550, "RNFR /nowhere")
	c.do(350, "RNFR /readonly/locked.txt")
	c.do(553, "RNTO /upload/locked.txt")
}

// PORT and EPRT are refused: pipelette opens no outgoing connection.
func TestActiveRefused(t *testing.T) {
	addr := start(t, ftp.Options{})
	c := signIn(t, addr)
	if got := c.do(502, "PORT 127,0,0,1,4,1"); !strings.Contains(got, "no outgoing connection") {
		t.Errorf("PORT: %q", got)
	}
	c.do(502, "EPRT |1|127.0.0.1|1025|")
	c.do(502, "EPRT |2|::1|1025|")
}

// RFC 2428: EPSV with a protocol number, EPSV ALL.
func TestEPSV(t *testing.T) {
	addr := start(t, ftp.Options{})
	c := signIn(t, addr)
	if got := c.do(522, "EPSV 2"); !strings.Contains(got, "(1)") {
		t.Errorf("EPSV 2 on IPv4: %q", got)
	}
	c.do(501, "EPSV x")
	if m := epsvRe.FindStringSubmatch(c.do(229, "EPSV 1")); m == nil {
		t.Error("EPSV 1: no port")
	}
	c.do(200, "EPSV ALL")
	c.do(503, "PASV")
	c.get(c.epsv, "NLST")
}

// The PASV reply announces passive_address; the ports come from
// passive_ports.
func TestPassiveOptions(t *testing.T) {
	addr := start(t, ftp.Options{PassiveAddress: "192.0.2.7", PassivePorts: "40000-40099"})
	c := signIn(t, addr)
	m := pasvRe.FindStringSubmatch(c.do(227, "PASV"))
	if m == nil || strings.Join(m[1:5], ".") != "192.0.2.7" {
		t.Fatalf("PASV with passive_address: %v", m)
	}
	p1, _ := strconv.Atoi(m[5])
	p2, _ := strconv.Atoi(m[6])
	if p := p1<<8 | p2; p < 40000 || p > 40099 {
		t.Errorf("port %d outside passive_ports", p)
	}
	// EPSV gives only the port: the client uses the control address.
	c.get(c.epsv, "NLST")
}

// A data connection from another address than the control connection's
// is refused; the client's own is still taken.
func TestDataFromOtherAddress(t *testing.T) {
	addr := start(t, ftp.Options{})
	c := signIn(t, addr)
	m := epsvRe.FindStringSubmatch(c.do(229, "EPSV"))
	port := m[1]
	d := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.IPv4(127, 0, 0, 2)}, Timeout: plugintest.Timeout}
	other, err := d.Dial("tcp", "127.0.0.1:"+port)
	if err != nil {
		t.Skipf("no second loopback address: %v", err)
	}
	defer other.Close()
	other.SetDeadline(time.Now().Add(plugintest.Timeout))
	if _, err := other.Read(make([]byte, 1)); err == nil {
		t.Error("the connection from 127.0.0.2 was kept")
	}
	dc := c.dialData("127.0.0.1:" + port)
	c.do(150, "NLST")
	if b, _ := io.ReadAll(dc); !strings.Contains(string(b), "README.txt") {
		t.Errorf("NLST after a refused connection: %q", b)
	}
	c.expect(226)
}

// ABOR during a transfer: 426 for the transfer, then 226 (RFC 959 4.1.3).
func TestAbort(t *testing.T) {
	addr := start(t, ftp.Options{})
	c := signIn(t, addr)
	c.do(200, "TYPE I")
	dc := c.pasv()
	c.do(150, "RETR /big/100MiB.txt")
	if _, err := io.ReadFull(dc, make([]byte, 1000)); err != nil {
		t.Fatal(err)
	}
	c.do(426, "ABOR")
	c.expect(226)
	c.do(226, "ABOR")
	c.do(200, "NOOP")
}

// STAT during a transfer reports it; other commands wait for its end.
func TestDuringTransfer(t *testing.T) {
	addr := start(t, ftp.Options{})
	c := signIn(t, addr)
	c.do(200, "TYPE I")
	dc := c.pasv()
	c.do(150, "RETR /big/10MiB.bin")
	if _, err := io.ReadFull(dc, make([]byte, 100)); err != nil {
		t.Fatal(err)
	}
	c.do(213, "STAT")
	c.send("NOOP")
	n, err := io.Copy(io.Discard, dc)
	if err != nil || n != 10<<20-100 {
		t.Errorf("rest of the file: %d %v", n, err)
	}
	c.expect(226)
	c.expect(200)
}

func TestFeatOpts(t *testing.T) {
	addr := start(t, ftp.Options{})
	c, _ := dial(t, addr)
	// RFC 2389 3.2: each feature on its own line, starting with a space.
	feat := c.do(211, "FEAT")
	for _, f := range []string{"EPSV", "PASV", "SIZE", "MDTM", "REST STREAM", "TVFS", "UTF8", "MLST type*;size*;modify*;perm*;"} {
		if !strings.Contains(feat, "\n "+f+"\n") {
			t.Errorf("FEAT: no %q in %q", f, feat)
		}
	}
	c.do(200, "OPTS UTF8 ON")
	c.do(501, "OPTS NOTHING")
	c.do(501, "OPTS")
	if got := c.do(200, "OPTS MLST type;size;nonsense;"); got != "MLST OPTS type;size;" {
		t.Errorf("OPTS MLST: %q", got)
	}
	if got := c.do(211, "FEAT"); !strings.Contains(got, " MLST type*;size*;modify;perm;") {
		t.Errorf("FEAT after OPTS MLST: %q", got)
	}
	if got := c.do(214, "HELP"); !strings.Contains(got, "RETR") {
		t.Errorf("HELP: %q", got)
	}
	c.do(214, "HELP retr")
	c.do(502, "HELP xyzzy")
}

// RFC 3659 3 and 7: MDTM's time and MLST/MLSD facts.
func TestMachineListings(t *testing.T) {
	addr := start(t, ftp.Options{})
	c := signIn(t, addr)
	if got := c.do(213, "MDTM /crlf.txt"); got != "19780801120000" {
		t.Errorf("MDTM: %q", got)
	}
	mlst := c.do(250, "MLST /crlf.txt")
	if !strings.Contains(mlst, "\n type=file;size=37;modify=19780801120000;perm=adfrw; /crlf.txt\n") {
		t.Errorf("MLST: %q", mlst)
	}
	if got := c.do(250, "MLST /readonly/locked.txt"); !strings.Contains(got, "perm=r; ") {
		t.Errorf("MLST read-only: %q", got)
	}
	if got := c.do(250, "MLST /upload"); !strings.Contains(got, "type=dir;modify=19780801120000;perm=cdeflmp; /upload") {
		t.Errorf("MLST of a directory: %q", got)
	}
	c.do(550, "MLST /nowhere")
	mlsd := string(c.get(c.pasv, "MLSD /names"))
	if !strings.Contains(mlsd, "type=file;size=12;modify=19780801120000;perm=adfrw; .hidden\r\n") {
		t.Errorf("MLSD: %q", mlsd)
	}
	c.do(227, "PASV")
	c.do(501, "MLSD /crlf.txt")
	c.do(550, "MLSD /nowhere")
}

func TestStatus(t *testing.T) {
	addr := start(t, ftp.Options{})
	c := signIn(t, addr)
	if got := c.do(211, "STAT"); !strings.Contains(got, "Signed in as test") {
		t.Errorf("STAT: %q", got)
	}
	if got := c.do(212, "STAT /names"); !strings.Contains(got, " with spaces.txt") {
		t.Errorf("STAT of a directory: %q", got)
	}
	c.do(213, "STAT /crlf.txt")
	c.do(450, "STAT /nowhere")
}

// Replies to what is unknown, unimplemented or malformed.
func TestReplies(t *testing.T) {
	addr := start(t, ftp.Options{})
	c := signIn(t, addr)
	c.do(500, "XYZZY")
	c.do(502, "ACCT x")
	c.do(502, "SITE CHMOD 600 x")
	c.do(502, "AUTH TLS")
	c.do(504, "MODE B")
	c.do(200, "MODE S")
	c.do(504, "STRU R")
	c.do(200, "STRU F")
	c.do(504, "TYPE E")
	c.do(501, "TYPE Z")
	c.do(501, "RETR")
	c.do(202, "ALLO 100")
	c.do(226, "ABOR")
	c.do(200, "noop")
	c.do(500, strings.Repeat("A", 5000))
	c.do(200, "NOOP")
}

// Telnet on the control connection (RFC 959 4.1, RFC 1123 4.1.2.12):
// options are refused, IP and a Synch's IAC are dropped.
func TestTelnetControl(t *testing.T) {
	addr := start(t, ftp.Options{})
	c, _ := dial(t, addr)
	c.nc.Write([]byte("\xff\xfd\x01\xff\xfb\x03\xff\xf4\xffNOOP\r\n"))
	b := make([]byte, 0, 64)
	buf := make([]byte, 64)
	for !bytes.Contains(b, []byte("200 ")) {
		n, err := c.nc.Read(buf)
		if err != nil {
			t.Fatalf("%q: %v", b, err)
		}
		b = append(b, buf[:n]...)
	}
	if !bytes.Contains(b, []byte("\xff\xfc\x01")) || !bytes.Contains(b, []byte("\xff\xfe\x03")) {
		t.Errorf("options not refused: %q", b)
	}
}

// RFC 1123 4.1.3.2: an idle signed-in connection is closed, with 421.
func TestIdle(t *testing.T) {
	addr := start(t, ftp.Options{IdleSeconds: 1})
	c := signIn(t, addr)
	c.expect(421)
	if _, err := c.tp.ReadLine(); err == nil {
		t.Error("connection still open after the idle timeout")
	}
}
