package tn5250

import (
	"context"
	_ "embed"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nebuloss/pipelette/internal/form/ibm5250"
	"github.com/nebuloss/pipelette/internal/ibm/scs"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/proto/telnet"
	"github.com/nebuloss/pipelette/internal/session"
	ibmterm "github.com/nebuloss/pipelette/internal/term"
)

// 5250 printer sessions, RFC 2877 sections 7 to 11 and RFC 4777
// sections 8 to 12: a printer terminal type (IBM-3812-1, IBM-5553-B01)
// and printer USERVARs; the server answers with a Startup Response
// Record, then sends print records (SCS) that the printer acknowledges
// one by one, a null print record ending the job.

// printerVars are the RFC's printer USERVARs (RFC 2877 7, RFC 4777 8),
// DEVNAME aside: displays send it too.
var printerVars = []string{
	"IBMIGCFEAT", "IBMMSGQNAME", "IBMMSGQLIB", "IBMFONT", "IBMFORMFEED", "IBMTRANSFORM",
	"IBMMFRTYPMDL", "IBMPPRSRC1", "IBMPPRSRC2", "IBMENVELOPE", "IBMASCII899", "IBMWSCSTNAME", "IBMWSCSTLIB",
}

// binaryVars hold one byte, not text: shown in hexadecimal.
var binaryVars = map[string]bool{"IBMPPRSRC1": true, "IBMPPRSRC2": true, "IBMENVELOPE": true}

// isPrinterType: a 5250 printer's terminal type (RFC 2877 8, RFC 4777
// 9).
func isPrinterType(t string) bool { return entry(t).Printer(plugin.Block5250) }

// isPrinter reports whether a connection is a printer session: a
// printer terminal type, or another IBM terminal type that is not a
// 5250 display's with printer variables (refused, device not valid).
func isPrinter(term string, env map[string]string) bool {
	if isPrinterType(term) {
		return true
	}
	if isDisplay(term) || !ibmterm.IBMNamed(term) {
		return false
	}
	for _, k := range printerVars {
		if _, ok := env[k]; ok {
			return true
		}
	}
	return false
}

// Startup Response Record codes for printers (RFC 2877 9.3, RFC 4777
// 10.4); codeStarted is in signon.go.
const (
	codeLessFunction = "I901" // virtual device has less function than source device
	codeNotAvailable = "8902" // device not available
	codeNotValid     = "8903" // device not valid for session
	codeCreateFailed = "8925" // creation of device failed
)

// Printer pass-through header (RFC 2877 10, RFC 4777 11).
const (
	flowPrinter     = 0x0101 // printer record, server to client
	printHeaderLen  = 0x0A   // LL: bytes 6 to 15, the data from byte 16
	FlagFirstChain  = 0x10
	FlagLastChain   = 0x08
	FlagReady       = 0x20
	FlagIntervReq   = 0x40
	FlagPrinterErr  = 0x80
	OpPrint         = 0x01 // print, and the client's print complete
	OpClearBuffers  = 0x02
	printRecordData = 512 // print data in a record
)

// PrintRecord is a server print record: the pass-through header (length,
// 12A0, data flow 0101, LL 0A, flags, operation code, zeros to LL) and
// the print data.
func PrintRecord(flags, op byte, data []byte) []byte {
	b := make([]byte, 6+printHeaderLen, 6+printHeaderLen+len(data))
	binary.BigEndian.PutUint16(b, uint16(len(b)+len(data)))
	binary.BigEndian.PutUint16(b[2:], ibm5250.GDSType)
	binary.BigEndian.PutUint16(b[4:], flowPrinter)
	b[6], b[7], b[9] = printHeaderLen, flags, op
	return append(b, data...)
}

// NullPrintRecord ends a print job (RFC 2877 10.3).
func NullPrintRecord() []byte { return PrintRecord(FlagLastChain, OpPrint, []byte{0}) }

// devices are the printer device names in use: a second session asking
// for one gets 8902, device not available.
var devices = struct {
	sync.Mutex
	used map[string]bool
	next int
}{used: map[string]bool{}}

// igcRE is an IBMIGCFEAT value (RFC 2877 7).
var igcRE = regexp.MustCompile(`^2424[JKCS]0$`)

// nameRE is an IBM i object name: 10 characters at most.
var nameRE = regexp.MustCompile(`^[A-Z$#@][A-Z0-9$#@_]{0,9}$`)

// reserve takes a device name, the client's or a generated PRTnnnn.
func reserve(name string) (string, bool) {
	devices.Lock()
	defer devices.Unlock()
	if name == "" {
		for {
			devices.next++
			name = fmt.Sprintf("PRT%04d", devices.next%10000)
			if !devices.used[name] {
				break
			}
		}
	}
	if devices.used[name] {
		return name, false
	}
	devices.used[name] = true
	return name, true
}

func release(name string) {
	devices.Lock()
	delete(devices.used, name)
	devices.Unlock()
}

type printer struct {
	c      *telnet.Conn
	s      *session.Session
	log    *slog.Logger
	ttype  string
	env    map[string]string
	device string
	code   string
	jobs   int
}

func servePrinter(ctx context.Context, c *telnet.Conn, o telnet.BlockOptions) error {
	s := c.Session()
	p := &printer{c: c, s: s, log: c.Log(), ttype: strings.ToUpper(s.RequestedTerm()), env: s.Env()}
	c.StartRecords()
	if !c.RequestRecords(ctx, 5*time.Second) {
		p.log.Warn("The 5250 printer did not agree to BINARY and END-OF-RECORD; closing", "term", p.ttype)
		return fmt.Errorf("tn5250: BINARY and EOR refused")
	}
	s.SetUser("printer")
	s.SetFact("tn5250.printer", p.ttype)
	var vars []string
	for _, k := range printerVars {
		if v, ok := p.env[k]; ok {
			if binaryVars[k] {
				v = strings.ToUpper(hex.EncodeToString([]byte(v)))
			}
			s.SetFact("tn5250.printer."+strings.ToLower(k), v)
			vars = append(vars, k+"="+v)
		}
	}
	code, reason := p.check()
	name := strings.ToUpper(strings.TrimSpace(p.env["DEVNAME"]))
	if code[0] == 'I' {
		dev, ok := reserve(name)
		name = dev
		if ok {
			defer release(dev)
		} else {
			code, reason = codeNotAvailable, "device "+dev+" in use by another session"
		}
	}
	p.device, p.code = name, code
	s.SetFact("tn5250.devname", name)
	s.SetFact("tn5250.startup-response", code)
	if err := c.WriteRecord(StartupResponse(code, systemName, name)); err != nil {
		return err
	}
	if code[0] != 'I' {
		p.log.Warn("Refused a 5250 printer session", "term", p.ttype, "device", name, "code", code, "reason", reason)
		return nil
	}
	p.log.Info("Started a 5250 printer session", "term", p.ttype, "device", name, "code", code, "vars", strings.Join(vars, " "))
	for {
		if err := p.job(ctx); err != nil {
			return nil
		}
		if err := p.idle(ctx, o.PrintRepeat); err != nil {
			p.log.Info("The 5250 printer left", "device", name, "jobs", p.jobs)
			return nil
		}
	}
}

// check validates the terminal type and the variables: the start-up
// response code, and why when it is not a success.
func (p *printer) check() (code, reason string) {
	env := p.env
	if !isPrinterType(p.ttype) {
		return codeNotValid, "terminal type " + p.ttype + " is not a 5250 printer"
	}
	if n := strings.ToUpper(strings.TrimSpace(env["DEVNAME"])); n != "" && !nameRE.MatchString(n) {
		return codeCreateFailed, "DEVNAME " + strconv.Quote(n) + " is not a device name"
	}
	for _, k := range []string{"IBMMSGQNAME", "IBMMSGQLIB", "IBMFONT", "IBMMFRTYPMDL", "IBMWSCSTNAME", "IBMWSCSTLIB"} {
		if len(env[k]) > 10 {
			return codeCreateFailed, k + " is longer than 10 characters"
		}
	}
	oneOf := map[string]string{"IBMFORMFEED": "CUA", "IBMTRANSFORM": "01", "IBMASCII899": "01"}
	for k, set := range oneOf {
		if v, ok := env[k]; ok && (len(v) != 1 || !strings.Contains(set, strings.ToUpper(v))) {
			return codeCreateFailed, k + "=" + strconv.Quote(v) + " is not one of " + strings.Join(strings.Split(set, ""), ", ")
		}
	}
	if v, ok := env["IBMIGCFEAT"]; ok && !igcRE.MatchString(v) {
		return codeCreateFailed, "IBMIGCFEAT=" + strconv.Quote(v) + " is not 2424J0, 2424K0, 2424C0 or 2424S0"
	}
	for k, ok := range map[string]func(byte) bool{
		"IBMPPRSRC1":  func(b byte) bool { return b == 0xFF || b <= 0x08 || (b >= 0x0E && b <= 0x10) },
		"IBMPPRSRC2":  func(b byte) bool { return b == 0xFF || b <= 0x08 || (b >= 0x0E && b <= 0x10) },
		"IBMENVELOPE": func(b byte) bool { return b == 0xFF || b == 0 || b == 6 || (b >= 0x09 && b <= 0x0D) },
	} {
		if v, there := env[k]; there && (len(v) != 1 || !ok(v[0])) {
			return codeCreateFailed, fmt.Sprintf("%s=%X is not in the RFC's table", k, v)
		}
	}
	transform := env["IBMTRANSFORM"] == "1"
	if b := entry(p.ttype).Block; transform && b != nil && b.DBCS {
		// RFC 2877 8: with host print transform the device is a 3812,
		// which a DBCS printer (5553) is not.
		return codeNotValid, p.ttype + " with IBMTRANSFORM=1: host print transform makes a 3812"
	}
	if transform {
		// No host print transform: the job stays SCS.
		return codeLessFunction, "host print transform asked: jobs are sent in SCS"
	}
	return codeStarted, ""
}

// job sends the test job, each print record acknowledged, then the null
// print record.
func (p *printer) job(ctx context.Context) error {
	p.jobs++
	data, err := renderJob(p.vars())
	if err != nil {
		return err
	}
	records := 0
	for first := true; len(data) > 0 || first; first = false {
		n := min(len(data), printRecordData)
		var flags byte
		if first {
			flags = FlagFirstChain
		}
		if err := p.c.WriteRecord(PrintRecord(flags, OpPrint, data[:n])); err != nil {
			return err
		}
		records++
		data = data[n:]
		if ok, err := p.ack(ctx); err != nil {
			return err
		} else if !ok {
			p.log.Warn("The 5250 printer cancelled the print job", "device", p.device, "job", p.jobs)
			return nil
		}
	}
	if err := p.c.WriteRecord(NullPrintRecord()); err != nil {
		return err
	}
	if _, err := p.ack(ctx); err != nil {
		return err
	}
	p.s.SetFact("tn5250.print-jobs", strconv.Itoa(p.jobs))
	p.log.Info("Sent a print job to the 5250 printer", "device", p.device, "job", p.jobs, "records", records+1)
	return nil
}

// ack waits for the printer's print complete; false when it reported an
// error (the job is dropped).
func (p *printer) ack(ctx context.Context) (bool, error) {
	for {
		rec, err := p.c.ReadRecord(ctx)
		if err != nil {
			return false, err
		}
		h, d, err := ibm5250.Unwrap(rec)
		if err != nil {
			p.log.Info("Received a malformed 5250 printer record", "err", err, "bytes", fmt.Sprintf("% x", rec))
			continue
		}
		if h.Op != OpPrint {
			p.log.Info("Received a 5250 printer record", "op", fmt.Sprintf("%02X", h.Op), "flags", fmt.Sprintf("%02X", h.Flags))
			continue
		}
		if h.Flags&(FlagPrinterErr|FlagIntervReq) != 0 {
			p.log.Warn("The 5250 printer reported an error", "flags", fmt.Sprintf("%02X", h.Flags), "diagnostic", fmt.Sprintf("% X", d))
			return h.Flags&FlagPrinterErr == 0, nil
		}
		return true, nil
	}
}

// idle waits as a printer session does, until the client leaves; every,
// when set, is when the next job goes.
func (p *printer) idle(ctx context.Context, every time.Duration) error {
	deadline := time.Now().Add(every)
	for {
		var rec []byte
		var err error
		if every > 0 {
			var ok bool
			rec, ok, err = p.c.ReadRecordTimeout(ctx, time.Until(deadline))
			if err == nil && !ok {
				return nil
			}
		} else {
			rec, err = p.c.ReadRecord(ctx)
		}
		if err != nil {
			return err
		}
		p.log.Debug("Received a 5250 printer record while idle", "bytes", fmt.Sprintf("% x", rec))
	}
}

func (p *printer) vars() map[string]string {
	env := p.env
	msgq := ""
	if q := env["IBMMSGQNAME"]; q != "" {
		msgq = q
		if l := env["IBMMSGQLIB"]; l != "" {
			msgq = l + "/" + q
		}
	}
	return map[string]string{
		"JOB": strconv.Itoa(p.jobs), "DEVICE": p.device, "TTYPE": p.ttype, "SYSTEM": systemName,
		"TIME": time.Now().UTC().Format("2006-01-02 15:04:05 UTC"),
		"FONT": orNone(env["IBMFONT"]), "FORMFEED": orNone(env["IBMFORMFEED"]),
		"TRANSFORM": orNone(env["IBMTRANSFORM"]), "MFRTYPMDL": orNone(env["IBMMFRTYPMDL"]), "MSGQ": orNone(msgq),
	}
}

//go:embed res/print/job.txt
var jobText string

// renderJob turns print/job.txt into SCS.
func renderJob(vars map[string]string) ([]byte, error) {
	head, body, ok := strings.Cut(jobText, "\n---\n")
	if !ok {
		return nil, fmt.Errorf("print/job.txt: no ---")
	}
	width, length := 80, 66
	for _, l := range strings.Split(head, "\n") {
		f := strings.Fields(l)
		if len(f) == 0 || strings.HasPrefix(f[0], "#") {
			continue
		}
		n := 0
		if len(f) == 2 {
			n, _ = strconv.Atoi(f[1])
		}
		switch {
		case n < 1 || n > 255:
			return nil, fmt.Errorf("print/job.txt: %q", l)
		case f[0] == "width":
			width = n
		case f[0] == "length":
			length = n
		default:
			return nil, fmt.Errorf("print/job.txt: %q", l)
		}
	}
	var pairs []string
	for k, v := range vars {
		pairs = append(pairs, "{"+k+"}", v)
	}
	rep := strings.NewReplacer(pairs...)
	w := (&scs.Writer{}).InitialConditions().HorizontalFormat(width).VerticalFormat(length).
		LineDensity(12).CharacterDistance(10).GraphicErrorAction().Line(1)
	line := 1
	nl := func() {
		w.NL()
		line++
	}
	for i, l := range strings.Split(strings.TrimSuffix(body, "\n"), "\n") {
		bad := func(why string) error { return fmt.Errorf("print/job.txt: page line %d: %s", i+1, why) }
		if !strings.HasPrefix(l, ".") {
			w.Text(rep.Replace(l))
			nl()
			continue
		}
		cmd, arg, _ := strings.Cut(l[1:], " ")
		switch cmd {
		case "ruler":
			var tens, units strings.Builder
			for c := 1; c <= width; c++ {
				units.WriteByte(byte('0' + c%10))
				if c%10 == 0 {
					tens.WriteByte(byte('0' + (c/10)%10))
				} else {
					tens.WriteByte(' ')
				}
			}
			w.Text(strings.TrimRight(tens.String(), " "))
			nl()
			w.Text(units.String())
			nl()
		case "charset":
			for row := 0x40; row <= 0xF0; row += 0x10 {
				w.Text(fmt.Sprintf("%X0-%XF ", row>>4, row>>4))
				for b := row; b < row+0x10 && b <= 0xFE; b++ {
					w.Raw(0x40, byte(b))
				}
				nl()
			}
		case "line":
			n, err := strconv.Atoi(arg)
			if err != nil || n <= line || n > length {
				return nil, bad("line " + arg + " is not below the current line, " + strconv.Itoa(line) + ", on the page")
			}
			w.Line(n)
			line = n
		case "at":
			col, text, _ := strings.Cut(arg, " ")
			n, err := strconv.Atoi(col)
			if err != nil || n < 1 || n > width {
				return nil, bad("column " + col)
			}
			w.Column(n).Text(rep.Replace(text))
		case "nl":
			nl()
		case "ff":
			w.FF()
			line = 1
		default:
			return nil, bad("command ." + cmd)
		}
		if line > length {
			return nil, bad("past the page's last line")
		}
	}
	return w.Bytes(), nil
}
