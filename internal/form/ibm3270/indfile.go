package ibm3270

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"
)

// IND$FILE, the host side of IBM's 3270 file transfer. The emulator
// types "IND$FILE GET name [ASCII CRLF]" (download to the PC) or
// "IND$FILE PUT name ..." (upload) on the command line. In DFT mode (Data
// Transfer structured fields, ID D0; CUT mode is in cut.go) the host then
// drives the transfer with Write Structured Field records and the
// emulator answers with AID 88 records. The layouts are x3270's (its ft_dft.c and
// ft_dft_ds.h, the reference emulator side); the file is in the session's
// copy of the emulated file system.

// DFT request and reply codes.
const (
	sfDFT        = 0xD0
	trOpenReq    = 0x0012
	trOpenAck    = 0x0009
	trCloseReq   = 0x4112
	trCloseReply = 0x4109
	trGetReq     = 0x4611
	trGetReply   = 0x4605
	trGetError   = 0x4608
	trDataInsert = 0x4704
	trInsertAck  = 0x4705
	trInsertErr  = 0x4708
	trErrEOF     = 0x2200
)

// dftTimeout bounds each step: an emulator that stopped answering ends
// the transfer.
const dftTimeout = 30 * time.Second

// maxUpload bounds an upload, whatever the quota says.
const maxUpload = 16 << 20

// transfer is one IND$FILE command.
type transfer struct {
	get   bool // download to the PC
	name  string
	ascii bool
	crlf  bool
	cut   bool // CUT mode, else DFT (chosen by the host, not typed)
}

// parseIndFile reads "IND$FILE GET|PUT name [opts] / (opts" (TSO or CMS
// style); ok false when the text is not an IND$FILE command.
func parseIndFile(cmd string) (transfer, bool, error) {
	f := strings.Fields(strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(cmd), "TSO ")))
	orig := strings.Fields(strings.TrimPrefix(strings.TrimSpace(cmd), "TSO "))
	if len(f) == 0 || f[0] != "IND$FILE" {
		return transfer{}, false, nil
	}
	if len(f) < 3 || (f[1] != "GET" && f[1] != "PUT") {
		return transfer{}, true, errors.New("IND$FILE GET|PUT name")
	}
	t := transfer{get: f[1] == "GET"}
	// TSO: 'USER.FILE' or FILE; CMS: fn ft [fm]; the options follow,
	// after "(" for CMS.
	var name []string
	i := 2
	for ; i < len(f); i++ {
		if strings.HasPrefix(f[i], "(") || f[i] == "ASCII" || f[i] == "CRLF" || f[i] == "BINARY" ||
			strings.HasPrefix(f[i], "RECFM") || strings.HasPrefix(f[i], "LRECL") || strings.HasPrefix(f[i], "BLKSIZE") ||
			strings.HasPrefix(f[i], "SPACE") || f[i] == "APPEND" {
			break
		}
		name = append(name, strings.Trim(orig[i], "'"))
	}
	for ; i < len(f); i++ {
		switch strings.Trim(f[i], "()") {
		case "ASCII":
			t.ascii = true
		case "CRLF":
			t.crlf = true
		}
	}
	if len(name) == 0 {
		return t, true, errors.New("IND$FILE: no file name")
	}
	t.name = strings.Join(name, ".")
	return t, true, nil
}

// dftField builds one D0 structured field: length, D0, the request
// code, then the rest.
func dftField(code uint16, rest ...byte) []byte {
	b := make([]byte, 5, 5+len(rest))
	binary.BigEndian.PutUint16(b, uint16(5+len(rest)))
	b[2] = sfDFT
	binary.BigEndian.PutUint16(b[3:], code)
	return append(b, rest...)
}

// openReq is an Open request naming the channel: "FT:DATA" for the
// file, "FT:MSG " for the closing message. The 23 bytes before the name
// are those of an IBM host's open; x3270 reads only the name.
func openReq(name string) []byte {
	rest := []byte{0x01, 0x06, 0x01, 0x01, 0x03, 0x0A, 0x0A, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0x03, 0x09, 0x0A}
	n := []byte(fmt.Sprintf("%-7s", name))[:7]
	return dftField(trOpenReq, append(rest, n...)...)
}

// dataInsert carries data to the emulator: not compressed, begin data,
// the data length (counting its own two bytes and the three before).
func dataInsert(data []byte) []byte {
	rest := []byte{0xC0, 0x80, 0x61, 0, 0}
	binary.BigEndian.PutUint16(rest[3:], uint16(len(data)+5))
	return dftField(trDataInsert, append(rest, data...)...)
}

// wsf sends one Write Structured Field record.
func (a *Terminal) wsf(field []byte) error {
	return a.send(append([]byte{CmdWriteStructure}, field...))
}

// dftReply waits for the emulator's next D0 reply: its code and what
// follows.
func (a *Terminal) dftReply(ctx context.Context) (uint16, []byte, error) {
	deadline := time.Now().Add(dftTimeout)
	for {
		rec, ok, err := a.readTimeout(ctx, time.Until(deadline))
		if err != nil {
			return 0, nil, err
		}
		if !ok {
			return 0, nil, errors.New("the emulator stopped answering")
		}
		if len(rec) == 0 {
			return 0, nil, errors.New("the emulator sent an empty record instead of a transfer reply")
		}
		if len(rec) < 6 || rec[0] != AIDQuery || rec[3] != sfDFT {
			// A key pressed meanwhile (an emulator that has no DFT
			// types on the screen instead): the transfer is off.
			return 0, nil, fmt.Errorf("the emulator sent %s instead of a transfer reply", AIDName(rec[0]))
		}
		n := int(binary.BigEndian.Uint16(rec[1:]))
		if n < 5 || 1+n > len(rec) {
			n = len(rec) - 1
		}
		return binary.BigEndian.Uint16(rec[4:]), rec[6 : 1+n], nil
	}
}

// expect sends a field and checks the reply code.
func (a *Terminal) expect(ctx context.Context, field []byte, want uint16) ([]byte, error) {
	if err := a.wsf(field); err != nil {
		return nil, err
	}
	code, rest, err := a.dftReply(ctx)
	if err != nil {
		return nil, err
	}
	if code != want {
		return rest, fmt.Errorf("the emulator answered %04X, not %04X", code, want)
	}
	return rest, nil
}

// message sends the closing message on the FT:MSG channel; x3270 shows
// text up to "$", and takes "TRANS03" as success.
func (a *Terminal) message(ctx context.Context, text string) error {
	if _, err := a.expect(ctx, openReq("FT:MSG"), trOpenAck); err != nil {
		return err
	}
	if _, err := a.expect(ctx, dataInsert([]byte(text+"$")), trInsertAck); err != nil {
		return err
	}
	// x3270 ends the transfer on the message itself and leaves this
	// close unanswered; other emulators answer it. Wait briefly.
	if err := a.wsf(dftField(trCloseReq)); err != nil {
		return err
	}
	_, _, err := a.readTimeout(ctx, 2*time.Second)
	return err
}

// chunk is how much data goes in one insert: the emulator's DFT buffer
// (from the DDM query reply) less the headers, or a size every emulator
// takes.
func (a *Terminal) chunk() int {
	if a.qr.DFTBuffer > 64 {
		return a.qr.DFTBuffer - 32
	}
	return 2016
}

func (a *Terminal) filePath(name string) string { return path.Clean("/" + name) }

// indFile runs one transfer and returns the line shown on the menu.
func (a *Terminal) indFile(ctx context.Context, t transfer) string {
	p := a.filePath(t.name)
	if _, err := a.files.Stat(p); err != nil && t.get {
		// TSO names are upper case; the files here are not.
		if lp := a.filePath(strings.ToLower(t.name)); lp != p {
			if _, err := a.files.Stat(lp); err == nil {
				p = lp
			}
		}
	}
	how := "binary"
	if t.ascii {
		how = "ASCII"
	}
	t.cut = a.useCut()
	mode := "DFT"
	if t.cut {
		mode = "CUT"
		if err := a.cutScreenOK(); err != nil {
			a.log.Info("An IND$FILE transfer failed", "file", p, "get", t.get, "err", err)
			return msg("ft-failed", "err", err.Error())
		}
	}
	var err error
	var n int
	if t.get {
		n, err = a.download(ctx, p, t)
	} else {
		n, err = a.upload(ctx, p, t)
	}
	if err != nil {
		a.log.Info("An IND$FILE transfer failed", "file", p, "get", t.get, "transfer", mode, "err", err)
		return msg("ft-failed", "err", err.Error())
	}
	if t.get {
		a.log.Info("Sent a file with IND$FILE", "file", p, "bytes", n, "mode", how, "transfer", mode)
	} else {
		a.log.Info("Received a file with IND$FILE", "file", p, "bytes", n, "mode", how, "transfer", mode)
	}
	return msg("ft-done", "file", p, "bytes", fmt.Sprint(n))
}

func (a *Terminal) download(ctx context.Context, p string, t transfer) (int, error) {
	data, err := a.files.ReadFile(p, maxUpload)
	if err != nil {
		if t.cut {
			x := &cutXfer{a: a}
			return 0, x.fail(ctx, ccAbortFile, msg("ft-notfound", "file", t.name), err)
		}
		a.message(ctx, msg("ft-notfound", "file", t.name))
		return 0, err
	}
	if t.crlf {
		data = bytes.ReplaceAll(data, []byte("\n"), []byte("\r\n"))
	}
	if t.cut {
		x := &cutXfer{a: a}
		return len(data), x.get(ctx, data)
	}
	if _, err := a.expect(ctx, openReq("FT:DATA"), trOpenAck); err != nil {
		return 0, err
	}
	for off := 0; off < len(data) || off == 0; {
		end := min(off+a.chunk(), len(data))
		code, _, err := a.send2(ctx, dataInsert(data[off:end]))
		if err != nil {
			return off, err
		}
		if code != trInsertAck {
			return off, fmt.Errorf("the emulator refused the data (%04X)", code)
		}
		off = end
		if len(data) == 0 {
			break
		}
	}
	if _, err := a.expect(ctx, dftField(trCloseReq), trCloseReply); err != nil {
		return len(data), err
	}
	return len(data), a.message(ctx, msg("ft-complete"))
}

// send2 sends a field and returns the reply code, whatever it is.
func (a *Terminal) send2(ctx context.Context, field []byte) (uint16, []byte, error) {
	if err := a.wsf(field); err != nil {
		return 0, nil, err
	}
	return a.dftReply(ctx)
}

func (a *Terminal) upload(ctx context.Context, p string, t transfer) (int, error) {
	if t.cut {
		x := &cutXfer{a: a}
		data, err := x.put(ctx)
		if err != nil {
			return len(data), err
		}
		data, err = a.store(p, data, t)
		if err != nil {
			return len(data), x.fail(ctx, ccAbortFile, msg("ft-writefail", "err", err.Error()), err)
		}
		return len(data), x.control(ctx, ccComplete, msg("ft-complete"))
	}
	if _, err := a.expect(ctx, openReq("FT:DATA"), trOpenAck); err != nil {
		return 0, err
	}
	var data []byte
	for {
		code, rest, err := a.send2(ctx, dftField(trGetReq))
		if err != nil {
			return len(data), err
		}
		if code == trGetError {
			// 69 04 then the error: 2200 is the end of the file.
			if len(rest) >= 4 && binary.BigEndian.Uint16(rest[2:]) == trErrEOF {
				break
			}
			return len(data), fmt.Errorf("the emulator could not read the file (% X)", rest)
		}
		// 63 06 record(4) C0 80 61 length(2) data.
		if code != trGetReply || len(rest) < 11 {
			return len(data), fmt.Errorf("unexpected reply %04X", code)
		}
		n := int(binary.BigEndian.Uint16(rest[9:])) - 5
		if n < 0 || 11+n > len(rest) {
			n = len(rest) - 11
		}
		data = append(data, rest[11:11+n]...)
		if len(data) > maxUpload {
			a.expect(ctx, dftField(trCloseReq), trCloseReply)
			a.message(ctx, msg("ft-toolarge"))
			return len(data), errors.New("file too large")
		}
	}
	if _, err := a.expect(ctx, dftField(trCloseReq), trCloseReply); err != nil {
		return len(data), err
	}
	data, err := a.store(p, data, t)
	if err != nil {
		a.message(ctx, msg("ft-writefail", "err", err.Error()))
		return len(data), err
	}
	return len(data), a.message(ctx, msg("ft-complete"))
}

// store writes an uploaded file: CRLF back to LF and the ASCII end of
// file (^Z) dropped when asked.
func (a *Terminal) store(p string, data []byte, t transfer) ([]byte, error) {
	if t.crlf {
		data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	}
	if t.ascii {
		data = bytes.TrimRight(data, "\x1a")
	}
	return data, a.files.WriteFile(p, data, 0o644)
}
