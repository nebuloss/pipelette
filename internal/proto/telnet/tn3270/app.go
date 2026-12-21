// Package tn3270 is the wire of IBM 3270 terminals and printers over
// telnet: TN3270 (RFC 1576: terminal type IBM-327x, BINARY and EOR) and
// TN3270E (RFC 2355: device type, LU name, functions, headed records).
// A display's session gets a record channel (TN3270E headers added and
// stripped here) and runs its backend through telnet.ServeBlock; its
// device, the 3270 data stream and IND$FILE, is form/ibm3270, which
// form.Open binds to the channel. A 3287 printer session gets a test
// page from here.
package tn3270

import (
	"context"
	"encoding/binary"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/nebuloss/pipelette/internal/form/ibm3270"
	"github.com/nebuloss/pipelette/internal/ibm/ebcdic"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/proto/telnet"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/term"
	"github.com/nebuloss/pipelette/internal/termio"
)

func init() {
	telnet.RegisterBlockMode(plugin.Info{
		Name:    "tn3270",
		Summary: "IBM 3270 terminals (IBM-327x types, TN3270E): sign-on, test panels, IND$FILE",
		Specs: []plugin.Spec{
			{ID: "RFC 1576", Title: "TN3270 Current Practices"},
			{ID: "RFC 2355", Title: "TN3270 Enhancements"},
			{ID: "GA23-0059", Title: "IBM 3270 Data Stream Programmer's Reference"},
		},
		Maturity: plugin.Experimental,
	}, telnet.BlockMode{Match: match, Serve: serve})
}

// match: TN3270E agreed, or a 3270 display's terminal type (RFC 1576;
// the 3287 printer only through TN3270E).
func match(c *telnet.Conn) bool {
	if e, ok := c.Handler(telnet.OptTN3270E).(*e3270); ok && e.agreed() {
		return true
	}
	p, exact := term.Lookup(c.Session().RequestedTerm())
	return p != nil && exact && p.Device().Display(plugin.Block3270)
}

// deviceType is the entry of a TN3270E device type: a 3270 display
// or printer.
func deviceType(t string) (term.Device, bool) {
	p, exact := term.Lookup(t)
	if p == nil || !exact {
		return term.Device{}, false
	}
	d := p.Device()
	return d, d.Display(plugin.Block3270) || d.Printer(plugin.Block3270)
}

// wire is a 3270 connection's record channel (termio.Channel): 3270
// data records, with the TN3270E header in E mode.
type wire struct {
	c      *telnet.Conn
	s      *session.Session
	log    *slog.Logger
	e      *e3270 // nil: classic TN3270
	device string
	lu     string
	o      telnet.BlockOptions
	mu     sync.Mutex
	seq    uint16
}

func serve(ctx context.Context, c *telnet.Conn, env plugin.Env, o telnet.BlockOptions) error {
	w := &wire{c: c, s: c.Session(), log: c.Log(), o: o}
	if w.o.Page == nil {
		w.o.Page = ebcdic.MustLookup("")
	}
	c.Lock()
	if e, ok := c.Handler(telnet.OptTN3270E).(*e3270); ok && e.agreed() {
		w.e, w.device, w.lu = e, e.device, e.name
	}
	c.Unlock()
	c.StartRecords()
	if w.e == nil {
		w.device = strings.ToUpper(w.s.RequestedTerm())
		// RFC 1576: BINARY and EOR both ways, or no 3270 at all.
		if !c.RequestRecords(ctx, 5*time.Second) {
			w.log.Warn("The 3270 client did not agree to BINARY and END-OF-RECORD; closing", "term", w.device)
			return fmt.Errorf("tn3270: BINARY and EOR refused")
		}
	} else {
		// TN3270E implies them; ask anyway, as clients may expect it.
		c.RequestRecords(ctx, time.Second)
	}
	w.s.SetFact("tn3270.device-type", w.device)
	if d, _ := deviceType(w.device); d.Class == plugin.ClassPrinter {
		return w.printer(ctx)
	}
	return c.ServeBlock(ctx, env, o, w, telnet.BlockSignOn{})
}

// WriteRecord implements termio.Channel: a 3270 data record.
func (w *wire) WriteRecord(rec []byte) error { return w.write(dt3270, rec) }

func (w *wire) write(dt byte, rec []byte) error {
	if w.e != nil {
		h := []byte{dt, 0, 0, 0, 0}
		w.mu.Lock()
		binary.BigEndian.PutUint16(h[3:], w.seq)
		w.seq++
		w.mu.Unlock()
		rec = append(h, rec...)
	}
	return w.c.WriteRecord(rec)
}

// ReadRecord implements termio.Channel: the next 3270 data record, the
// other TN3270E data types answered or skipped.
func (w *wire) ReadRecord(ctx context.Context) ([]byte, error) {
	for {
		rec, err := w.c.ReadRecord(ctx)
		if err != nil {
			return nil, err
		}
		if r, ok := w.unhead(rec); ok {
			return r, nil
		}
	}
}

// unhead strips the TN3270E header; false for records that are not 3270
// data (responses, SYSREQ, NVT data).
func (w *wire) unhead(rec []byte) ([]byte, bool) {
	if w.e == nil {
		return rec, true
	}
	if len(rec) < 5 {
		return nil, false
	}
	switch rec[0] {
	case dt3270:
		return rec[5:], true
	case dtResp:
		w.log.Debug("Received a TN3270E response", "flag", rec[2], "seq", binary.BigEndian.Uint16(rec[3:]))
	default:
		w.log.Info("Ignored a TN3270E record", "data_type", rec[0])
	}
	return nil, false
}

// Wire implements termio.Channel: the device type, TN3270 or TN3270E
// and its functions, the LU; the listener's code page and IND$FILE mode.
func (w *wire) Wire() termio.Wire {
	mode, funcs := msg("classic"), msg("none")
	if w.e != nil {
		mode = msg("enhanced")
		w.c.Lock()
		funcs = orDash(w.e.FunctionNames())
		w.c.Unlock()
	}
	return termio.Wire{
		Type:     w.device,
		Facts:    map[string]string{"MODE": mode, "FUNCS": funcs, "LU": w.lu},
		Settings: map[string]string{"code_page": w.o.Page.Name, "ind_file": w.o.IndFile},
	}
}

func orDash(s string) string {
	if s == "" {
		return msg("none")
	}
	return s
}

// printer sends a 3287 a test page, then stays connected as printer
// sessions do, until the client leaves.
func (w *wire) printer(ctx context.Context) error {
	w.s.SetUser("printer")
	funcs := ""
	scs := false
	if w.e != nil {
		w.c.Lock()
		funcs, scs = w.e.FunctionNames(), w.e.has(fnSCSCtlCodes)
		w.c.Unlock()
	}
	how := "3270 data stream (LU 3)"
	if scs {
		how = "SCS (LU 1)"
	}
	lines := []string{
		msg("printer-title"),
		msg("printer-line1", "device", w.device, "lu", w.lu, "funcs", orDash(funcs)),
		msg("printer-line2", "how", how, "time", time.Now().UTC().Format("2006-01-02 15:04:05 UTC")),
		msg("printer-line3"),
		msg("printer-line4"),
	}
	page := w.o.Page
	w.s.SetFact("tn3270.code-page", page.Name)
	var err error
	if scs {
		// SCS: text, NL (0x15) between lines, FF (0x0C) at the end.
		var b []byte
		for _, l := range lines {
			b = append(append(b, page.Encode(l)...), 0x15)
		}
		b = append(b, 0x0C)
		err = w.write(dtSCS, b)
	} else {
		// LU 3: Erase/Write with the start-print WCC bit; NL orders
		// (0x15) end the lines.
		s := ibm3270.NewStream(ibm3270.CmdEraseWrite, ibm3270.WCCReset|ibm3270.WCCPrint|ibm3270.WCCRestore, 80).In(page)
		for _, l := range lines {
			s.Text(l).Order(0x15)
		}
		err = w.WriteRecord(s.Bytes())
	}
	if err != nil {
		return err
	}
	if w.e != nil {
		w.write(dtPrinEOJ, nil)
	}
	w.log.Info("Sent a 3287 test page", "device", w.device, "lu", w.lu, "as", how)
	for {
		if _, err := w.c.ReadRecord(ctx); err != nil {
			return nil
		}
	}
}
