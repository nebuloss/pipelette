package scp

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/nebuloss/pipelette/internal/vfs"
)

const (
	// maxLine is scp.c's control line buffer.
	maxLine = 2048
	// maxDepth bounds directory nesting on upload: each level is a
	// recursive call, and the sender chooses the depth.
	maxDepth = 256
	// umask is the emulated account's, applied when -p is absent.
	umask = 0o022
	// blockSize is the copy unit, as scp.c's COPY_BUFLEN.
	blockSize = 32 << 10
	// maxFileSizeNoQuota bounds an upload when the tree has no quota.
	maxFileSizeNoQuota = 1 << 30
)

// errExit ends the program with status 1 after scp.c's exit(1); the
// reason has already been sent or the connection is gone.
var errExit = errors.New("scp: exit")

type options struct {
	sink, source bool
	recursive    bool
	preserve     bool
	targetDir    bool
}

type scp struct {
	ctx  context.Context
	fs   *vfs.FS
	cwd  string
	log  *slog.Logger
	in   *bufio.Reader
	out  io.Writer
	opt  options
	errs int
}

// Run executes an scp command line (the SSH exec request, e.g. "scp -t /upload") against fsys, relative paths resolved from cwd. It returns the exit status to send.
//
// args[0] is the program name. The options understood are those scp.c
// passes to the remote side: -t, -f, -r, -p, -d, -v (and -q, ignored).
func Run(ctx context.Context, args []string, ch io.ReadWriter, fsys *vfs.FS, cwd string, log *slog.Logger) int {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if c, ok := ch.(io.Closer); ok {
		stop := context.AfterFunc(ctx, func() { c.Close() })
		defer stop()
	}
	s := &scp{ctx: ctx, fs: fsys, cwd: vfs.Clean(cwd), log: log, in: bufio.NewReaderSize(ch, blockSize), out: ch}
	opt, operands, err := parseArgs(args)
	if err != nil {
		s.runErr("%v", err)
		log.Warn("SCP got a bad command line", "args", args, "err", err)
		return 1
	}
	s.opt = opt
	log.Info("SCP started a transfer", "args", args, "cwd", s.cwd)
	switch {
	// scp.c tests -f first.
	case opt.source:
		// The receiving side speaks first, with a ready byte.
		if _, err := s.response(); err == nil {
			err = s.sendAll(operands)
		}
		if err != nil {
			return s.exit(err)
		}
	case opt.sink:
		if len(operands) != 1 {
			s.runErr("ambiguous target")
			return 1
		}
		target := vfs.Join(s.cwd, operands[0])
		if opt.targetDir {
			if st, err := fsys.Stat(target); err != nil || !st.IsDir() {
				if err == nil {
					err = errNotDirectory
				}
				s.runErr("%s: %s", operands[0], strerror(err))
				return 1
			}
		}
		if err := s.sink(target, 0); err != nil {
			return s.exit(err)
		}
	}
	return s.exit(nil)
}

func (s *scp) exit(err error) int {
	status := 0
	if err != nil || s.errs > 0 {
		status = 1
	}
	s.log.Info("SCP finished a transfer", "status", status, "errors", s.errs, "err", err)
	return status
}

func parseArgs(args []string) (options, []string, error) {
	var o options
	if len(args) > 0 {
		args = args[1:]
	}
	for len(args) > 0 {
		a := args[0]
		if a == "--" {
			args = args[1:]
			break
		}
		if len(a) < 2 || a[0] != '-' {
			break
		}
		for _, c := range a[1:] {
			switch c {
			case 't':
				o.sink = true
			case 'f':
				o.source = true
			case 'r':
				o.recursive = true
			case 'p':
				o.preserve = true
			case 'd':
				o.targetDir = true
			case 'v', 'q':
			default:
				return o, nil, fmt.Errorf("unknown option -- %c", c)
			}
		}
		args = args[1:]
	}
	if !o.sink && !o.source {
		return o, nil, errors.New("usage: scp -t|-f [-r] [-p] [-d] [--] path...")
	}
	return o, args, nil
}

var (
	errNotDirectory = errors.New("not a directory")
	errIsDirectory  = errors.New("is a directory")
)

// strerror words errors as the C library does, since scp prints errno.
func strerror(err error) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "No such file or directory"
	case errors.Is(err, fs.ErrPermission):
		return "Permission denied"
	case errors.Is(err, fs.ErrExist):
		return "File exists"
	case errors.Is(err, vfs.ErrQuota):
		return "Disk quota exceeded"
	case errors.Is(err, fs.ErrInvalid):
		return "Invalid argument"
	case errors.Is(err, errNotDirectory):
		return "Not a directory"
	case errors.Is(err, errIsDirectory):
		return "Is a directory"
	}
	msg := err.Error()
	var pe *fs.PathError
	if errors.As(err, &pe) {
		msg = pe.Err.Error()
	}
	if msg != "" {
		msg = strings.ToUpper(msg[:1]) + msg[1:]
	}
	return msg
}

// runErr is scp.c's run_err: a warning record (0x01) carrying the
// message, which the client prints. scp.c uses it for fatal errors as
// well and then exits; 0x02 is never sent.
func (s *scp) runErr(format string, a ...any) {
	s.errs++
	msg := fmt.Sprintf(format, a...)
	s.log.Info("SCP failed", "msg", msg)
	// The newline ends the record; one inside the message would start a
	// new one.
	msg = strings.ReplaceAll(msg, "\n", " ")
	io.WriteString(s.out, "\x01scp: "+msg+"\n")
}

func (s *scp) ack() error {
	_, err := s.out.Write([]byte{0})
	return err
}

// response reads the peer's status byte, as scp.c's response(): 0 is
// fine, 1 a warning (counted, the caller skips the current item), 2
// or anything else is fatal.
func (s *scp) response() (bool, error) {
	b, err := s.in.ReadByte()
	if err != nil {
		return false, errExit
	}
	if b == 0 {
		return true, nil
	}
	msg, err := s.readLine(b)
	if err != nil {
		return false, errExit
	}
	s.errs++
	s.log.Info("The SCP client reported an error", "code", b, "msg", strings.TrimSuffix(msg, "\n"))
	if b == 1 {
		return false, nil
	}
	return false, errExit
}

// readLine reads a line starting with first, newline included, up to
// maxLine bytes.
func (s *scp) readLine(first byte) (string, error) {
	var sb strings.Builder
	sb.WriteByte(first)
	for c := first; c != '\n'; {
		if sb.Len() >= maxLine {
			return sb.String(), protoError("line too long")
		}
		var err error
		if c, err = s.in.ReadByte(); err != nil {
			return sb.String(), err
		}
		sb.WriteByte(c)
	}
	return sb.String(), nil
}

// sink receives into target, as scp.c's sink: answer 0 when ready, then
// read records until E (end of this directory) or the end of input.
func (s *scp) sink(target string, depth int) error {
	st, err := s.fs.Stat(target)
	targIsDir := err == nil && st.IsDir()
	if err := s.ack(); err != nil {
		return errExit
	}
	first := true
	var times *record
	for {
		if err := s.ctx.Err(); err != nil {
			return err
		}
		c, err := s.in.ReadByte()
		if err != nil {
			// The end of input between records ends the transfer.
			return nil
		}
		if c == '\n' {
			return s.screwup(protoError("unexpected <newline>"))
		}
		line, err := s.readLine(c)
		if err != nil {
			var pe protoError
			if errors.As(err, &pe) {
				return s.screwup(pe)
			}
			return s.screwup(protoError("lost connection"))
		}
		if c == 1 || c == 2 {
			s.errs++
			s.log.Info("The SCP client reported an error", "code", c, "msg", strings.TrimSuffix(line[1:], "\n"))
			if c == 2 {
				return errExit
			}
			continue
		}
		if c == 'E' {
			if err := s.ack(); err != nil {
				return errExit
			}
			return nil
		}
		line = strings.TrimSuffix(line, "\n")
		rec, err := parseRecord(line)
		if err == errNotControl && first {
			// A first line that is no record is the peer's own error
			// message: shown, then the end.
			s.runErr("%s", line)
			return errExit
		}
		first = false
		if err != nil {
			var ne nameError
			if errors.As(err, &ne) {
				s.runErr("%v", err)
				return errExit
			}
			return s.screwup(err)
		}
		if rec.kind == 'T' {
			times = &rec
			if err := s.ack(); err != nil {
				return errExit
			}
			continue
		}
		np := target
		if targIsDir {
			np = vfs.Join(target, rec.name)
		}
		if !s.opt.preserve {
			rec.mode &^= umask
		}
		rec.mode &= 0o777
		t := times
		times = nil
		if rec.kind == 'D' {
			if err := s.recvDir(np, rec, t, depth); err != nil {
				return err
			}
			continue
		}
		if err := s.recvFile(np, rec, t); err != nil {
			return err
		}
	}
}

func (s *scp) screwup(err error) error {
	s.runErr("%v", err)
	return errExit
}

func (s *scp) recvDir(np string, rec record, t *record, depth int) error {
	if !s.opt.recursive {
		return s.screwup(protoError("received directory without -r"))
	}
	if depth >= maxDepth {
		return s.screwup(protoError("directory nesting too deep"))
	}
	setMode := s.opt.preserve
	st, err := s.fs.Stat(np)
	switch {
	case err == nil && !st.IsDir():
		s.runErr("%s: %s", np, strerror(errNotDirectory))
		return nil
	case err == nil:
		if s.opt.preserve {
			s.fs.Chmod(np, rec.mode)
		}
	default:
		// Created writable so its content can be received, then given
		// its mode (scp.c: "copying from a read-only directory").
		setMode = true
		if err := s.fs.Mkdir(np, rec.mode|0o700); err != nil {
			s.runErr("%s: %s", np, strerror(err))
			return nil
		}
	}
	s.log.Info("SCP sent a directory", "path", np, "mode", rec.mode)
	if err := s.sink(np, depth+1); err != nil {
		return err
	}
	if t != nil && t.timesOK {
		s.fs.Chtimes(np, time.Unix(t.mtime, 0))
	}
	if setMode {
		s.fs.Chmod(np, rec.mode)
	}
	return nil
}

// recvFile receives one C record's data. The content is gathered and
// written once: the vfs copies a file on every write, so block by block
// writes would cost the square of the size.
func (s *scp) recvFile(np string, rec record, t *record) error {
	st, statErr := s.fs.Stat(np)
	exists := statErr == nil
	var err error
	switch {
	case exists && st.IsDir():
		err = errIsDirectory
	case rec.size > s.room():
		// Refused before the data is sent: the client skips the file.
		err = vfs.ErrQuota
	case exists && st.Mode().Perm()&0o200 == 0:
		err = fs.ErrPermission
	default:
		err = s.fs.WriteFile(np, nil, rec.mode|0o200)
	}
	if err != nil {
		s.runErr("%s: %s", np, strerror(err))
		return nil
	}
	if err := s.ack(); err != nil {
		return errExit
	}
	data := make([]byte, 0, min(rec.size, blockSize))
	for int64(len(data)) < rec.size {
		if err := s.ctx.Err(); err != nil {
			return err
		}
		n := int(min(rec.size-int64(len(data)), blockSize))
		at := len(data)
		data = slices.Grow(data, n)[:at+n]
		if _, err := io.ReadFull(s.in, data[at:]); err != nil {
			s.log.Info("SCP failed", "msg", "lost connection", "path", np)
			return errExit
		}
	}
	var wrErr error
	if len(data) > 0 {
		_, wrErr = s.fs.WriteAt(np, data, 0)
	}
	mode := rec.mode
	if exists && !s.opt.preserve {
		// An existing file keeps its mode unless -p.
		mode = st.Mode().Perm()
	}
	s.fs.Chmod(np, mode)
	// The sender ends the data with its own status byte.
	if _, err := s.response(); err != nil {
		return err
	}
	if wrErr == nil && t != nil && t.timesOK {
		wrErr = s.fs.Chtimes(np, time.Unix(t.mtime, 0))
	}
	s.log.Info("SCP sent a file", "direction", "upload", "path", np, "size", rec.size, "mode", mode, "err", wrErr)
	if wrErr != nil {
		s.runErr("%s: %s", np, strerror(wrErr))
		return nil
	}
	if err := s.ack(); err != nil {
		return errExit
	}
	return nil
}

// room is the largest file an upload may still create.
func (s *scp) room() int64 {
	if q := s.fs.Quota(); q > 0 {
		return max(q-s.fs.Used(), 0)
	}
	return maxFileSizeNoQuota
}

// sendAll is scp.c's source over every operand, with the shell's
// wildcard expansion the remote side would have had.
func (s *scp) sendAll(operands []string) error {
	for _, op := range operands {
		for _, name := range s.glob(op) {
			if err := s.send(name); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *scp) send(name string) error {
	for len(name) > 1 && strings.HasSuffix(name, "/") {
		name = name[:len(name)-1]
	}
	abs := vfs.Join(s.cwd, name)
	st, err := s.fs.Stat(abs)
	if err != nil {
		s.runErr("%s: %s", name, strerror(err))
		return nil
	}
	if strings.Contains(name, "\n") {
		s.runErr("%s: skipping, filename contains a newline", name)
		return nil
	}
	if st.IsDir() {
		if s.opt.recursive {
			return s.sendDir(name, abs, st)
		}
		s.runErr("%s: not a regular file", name)
		return nil
	}
	if st.Mode().Perm()&0o400 == 0 {
		s.runErr("%s: %s", name, strerror(fs.ErrPermission))
		return nil
	}
	last := path.Base(abs)
	if s.opt.preserve {
		if ok, err := s.sendTimes(st); err != nil || !ok {
			return err
		}
	}
	if _, err := fmt.Fprintf(s.out, "C%04o %d %s\n", st.Mode().Perm(), st.Size(), last); err != nil {
		return errExit
	}
	if ok, err := s.response(); err != nil || !ok {
		return err
	}
	s.log.Info("SCP sent a file", "direction", "download", "path", abs, "size", st.Size())
	buf := make([]byte, min(st.Size(), blockSize))
	var readErr error
	for off := int64(0); off < st.Size(); {
		if err := s.ctx.Err(); err != nil {
			return err
		}
		b := buf[:min(st.Size()-off, blockSize)]
		if readErr == nil {
			var n int
			n, readErr = s.fs.ReadAt(abs, b, off)
			if readErr == io.EOF && n == len(b) {
				readErr = nil
			}
			if readErr != nil {
				// The size was promised: the rest is sent as zeros and
				// the error replaces the final status byte, as scp.c.
				clear(b[n:])
			}
		} else {
			clear(b)
		}
		if _, err := s.out.Write(b); err != nil {
			return errExit
		}
		off += int64(len(b))
	}
	if readErr != nil {
		s.runErr("%s: %s", name, strerror(readErr))
	} else if err := s.ack(); err != nil {
		return errExit
	}
	_, err = s.response()
	return err
}

func (s *scp) sendTimes(st vfs.Info) (bool, error) {
	t := max(st.ModTime().Unix(), 0)
	if _, err := fmt.Fprintf(s.out, "T%d 0 %d 0\n", t, t); err != nil {
		return false, errExit
	}
	return s.response()
}

func (s *scp) sendDir(name, abs string, st vfs.Info) error {
	list, err := s.fs.List(abs)
	if err != nil {
		s.runErr("%s: %s", name, strerror(err))
		return nil
	}
	last := path.Base(name)
	if abs == "/" {
		// scp.c takes what follows the last slash: nothing, for "/".
		last = ""
	}
	if s.opt.preserve {
		if ok, err := s.sendTimes(st); err != nil || !ok {
			return err
		}
	}
	if _, err := fmt.Fprintf(s.out, "D%04o 0 %s\n", st.Mode().Perm(), last); err != nil {
		return errExit
	}
	if ok, err := s.response(); err != nil || !ok {
		return err
	}
	s.log.Info("SCP sent a directory", "direction", "download", "path", abs)
	for _, e := range list {
		child := name + "/" + e.Name()
		if name == "/" {
			child = "/" + e.Name()
		}
		if err := s.send(child); err != nil {
			return err
		}
	}
	if _, err := io.WriteString(s.out, "E\n"); err != nil {
		return errExit
	}
	_, err = s.response()
	return err
}

// glob expands shell wildcards in an operand against the tree, as the
// remote shell would before starting scp. A pattern matching nothing,
// or an invalid one, stays as written (the shell's default).
func (s *scp) glob(op string) []string {
	if !strings.ContainsAny(op, "*?[") {
		return []string{op}
	}
	prefix, rest := "", op
	if strings.HasPrefix(op, "/") {
		prefix, rest = "/", strings.TrimLeft(op, "/")
	}
	matches := []string{prefix}
	for _, part := range strings.Split(rest, "/") {
		if part == "" {
			continue
		}
		var next []string
		for _, m := range matches {
			join := func(n string) string {
				if m == "" || strings.HasSuffix(m, "/") {
					return m + n
				}
				return m + "/" + n
			}
			if !strings.ContainsAny(part, "*?[") {
				next = append(next, join(part))
				continue
			}
			dir := m
			if dir == "" {
				dir = "."
			}
			list, err := s.fs.List(vfs.Join(s.cwd, dir))
			if err != nil {
				continue
			}
			for _, e := range list {
				// The shell's wildcards do not match a leading dot.
				if strings.HasPrefix(e.Name(), ".") && !strings.HasPrefix(part, ".") {
					continue
				}
				ok, err := path.Match(part, e.Name())
				if err != nil {
					return []string{op}
				}
				if ok {
					next = append(next, join(e.Name()))
				}
			}
		}
		matches = next
	}
	var out []string
	for _, m := range matches {
		if _, err := s.fs.Stat(vfs.Join(s.cwd, m)); err == nil {
			out = append(out, m)
		}
	}
	if len(out) == 0 {
		return []string{op}
	}
	return out
}
