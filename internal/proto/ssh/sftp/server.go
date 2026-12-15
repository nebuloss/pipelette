package sftp

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"path"
	"slices"
	"strconv"
	"time"

	"github.com/nebuloss/pipelette/internal/vfs"
)

// The file system has no owners; every file belongs to one emulated
// account, which is what clients display and what chown is checked
// against.
const (
	ownerUID  = 1000
	ownerGID  = 1000
	ownerName = "pipelette"
)

// readdirBatch is how many names one READDIR answer carries, as OpenSSH.
const readdirBatch = 100

// maxFileSizeNoQuota bounds file sizes when the tree has no quota: a
// write far beyond the end of a file materialises the gap in memory.
const maxFileSizeNoQuota = 1 << 30

// Extensions announced in SSH_FXP_VERSION, with their versions from
// OpenSSH's PROTOCOL file. hardlink@openssh.com is answered but not
// announced: the tree has no hard links.
var extensions = [][2]string{
	{"posix-rename@openssh.com", "1"},
	{"statvfs@openssh.com", "2"},
	{"fstatvfs@openssh.com", "2"},
	{"fsync@openssh.com", "1"},
	{"limits@openssh.com", "1"},
}

// statusError is a failure with its own SFTP status code and message.
type statusError struct {
	code uint32
	msg  string
}

func (e *statusError) Error() string { return e.msg }

var (
	errBadHandle      = &statusError{fxFailure, "invalid handle"}
	errTooManyHandles = &statusError{fxFailure, "too many open handles"}
	errIsDir          = &statusError{fxFailure, "is a directory"}
	errNotDir         = &statusError{fxFailure, "not a directory"}
	errNotReadable    = &statusError{fxFailure, "handle not open for reading"}
	errNotWritable    = &statusError{fxFailure, "handle not open for writing"}
	errFileTooLarge   = &statusError{fxFailure, "file too large"}
	errQuota          = &statusError{fxFailure, "quota exceeded"}
	errBadMessage     = &statusError{fxBadMessage, "bad message"}
	errUnsupported    = &statusError{fxOpUnsupported, "operation unsupported"}
)

// statusOf maps a vfs error to a version 3 status code. Version 3 has
// few codes, so most failures are FAILURE with a precise message.
func statusOf(err error) (uint32, string) {
	var se *statusError
	switch {
	case err == nil:
		return fxOK, "Success"
	case errors.As(err, &se):
		return se.code, se.msg
	case errors.Is(err, fs.ErrNotExist):
		return fxNoSuchFile, "No such file"
	case errors.Is(err, fs.ErrPermission):
		return fxPermissionDenied, "Permission denied"
	case errors.Is(err, vfs.ErrQuota):
		return fxFailure, "quota exceeded"
	case errors.Is(err, fs.ErrExist):
		return fxFailure, "file exists"
	case errors.Is(err, fs.ErrInvalid):
		return fxFailure, "invalid argument"
	}
	// The vfs reports "is a directory", "directory not empty"... as
	// plain errors inside a PathError; the inner text is the message.
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return fxFailure, pe.Err.Error()
	}
	return fxFailure, err.Error()
}

type entry struct {
	name string
	info vfs.Info
}

type handle struct {
	path   string
	dir    bool
	read   bool
	write  bool
	append bool
	// mode is applied at close when a file was created with a mode that
	// would forbid the writes its own OPEN asked for (POSIX lets the
	// creator write through that descriptor).
	mode    fs.FileMode
	setMode bool
	entries []entry
	pos     int
}

type server struct {
	fs      *vfs.FS
	log     *slog.Logger
	w       io.Writer
	out     writer
	werr    error
	handles map[string]*handle
	next    uint64
	now     func() time.Time
}

// Serve runs the SFTP protocol on ch (the SSH "sftp" subsystem channel) until the client closes it or ctx ends.
func Serve(ctx context.Context, ch io.ReadWriter, fsys *vfs.FS, log *slog.Logger) error {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	// A blocked Read only returns when the channel closes, so ending the
	// context closes it when it can be closed.
	if c, ok := ch.(io.Closer); ok {
		stop := context.AfterFunc(ctx, func() { c.Close() })
		defer stop()
	}
	s := &server{fs: fsys, log: log, w: ch, handles: map[string]*handle{}, now: time.Now}
	in := bufio.NewReaderSize(ch, 64<<10)
	var buf []byte
	started := false
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		typ, body, nb, err := readPacket(in, buf)
		buf = nb
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err == io.EOF {
				log.Info("The SFTP session ended", "open_handles", len(s.handles))
				return nil
			}
			log.Warn("An SFTP request failed", "err", err)
			return err
		}
		if !started {
			// Section 4: the session starts with INIT; OpenSSH drops a
			// client that sends anything else first.
			if typ != fxpInit {
				err := fmt.Errorf("sftp: packet type %d before INIT", typ)
				log.Warn("An SFTP request failed", "err", err)
				return err
			}
			if err := s.init(body); err != nil {
				log.Warn("An SFTP request failed", "err", err)
				return err
			}
			started = true
			continue
		}
		s.dispatch(typ, body)
		if s.werr != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return s.werr
		}
	}
}

func (s *server) send() {
	if s.werr != nil {
		return
	}
	_, s.werr = s.w.Write(s.out.finish())
}

func (s *server) init(body []byte) error {
	r := &reader{b: body}
	v := r.u32()
	if r.bad {
		return errors.New("sftp: malformed INIT")
	}
	var exts []string
	for len(r.b) > 0 && !r.bad {
		name := r.str()
		r.bytes()
		if !r.bad {
			exts = append(exts, name)
		}
	}
	// Section 4: answer with the lowest of both versions. Older
	// versions differ only by requests this server answers the same way.
	ver := min(v, ProtocolVersion)
	s.log.Info("SFTP session started", "client_version", v, "version", ver, "client_extensions", exts)
	s.out.start(fxpVersion)
	s.out.u32(ver)
	for _, e := range extensions {
		s.out.str(e[0])
		s.out.str(e[1])
	}
	s.send()
	return s.werr
}

func (s *server) status(id uint32, err error) {
	code, msg := statusOf(err)
	s.out.start(fxpStatus)
	s.out.u32(id)
	s.out.u32(code)
	s.out.str(msg)
	s.out.str("en")
	s.send()
}

func (s *server) fail(id uint32, event string, err error, args ...any) {
	code, msg := statusOf(err)
	s.log.Info(event, append(args, "status", code, "err", msg)...)
	s.status(id, err)
}

func (s *server) attrsReply(id uint32, st vfs.Info) {
	s.out.start(fxpAttrs)
	s.out.u32(id)
	s.out.attrs(attrsOf(st))
	s.send()
}

func (s *server) handleReply(id uint32, h string) {
	s.out.start(fxpHandle)
	s.out.u32(id)
	s.out.str(h)
	s.send()
}

func resolve(p string) string { return vfs.Join("/", p) }

func (s *server) dispatch(typ byte, body []byte) {
	r := &reader{b: body}
	id := r.u32()
	if r.bad {
		s.log.Warn("Received a malformed SFTP message", "type", typ)
		s.status(0, errBadMessage)
		return
	}
	switch typ {
	case fxpOpen:
		s.open(id, r)
	case fxpClose:
		s.close(id, r)
	case fxpRead:
		s.read(id, r)
	case fxpWrite:
		s.write(id, r)
	case fxpLstat, fxpStat:
		s.stat(id, r, typ)
	case fxpFstat:
		s.fstat(id, r)
	case fxpSetstat:
		s.setstat(id, r)
	case fxpFsetstat:
		s.fsetstat(id, r)
	case fxpOpendir:
		s.opendir(id, r)
	case fxpReaddir:
		s.readdir(id, r)
	case fxpRemove:
		s.remove(id, r)
	case fxpMkdir:
		s.mkdir(id, r)
	case fxpRmdir:
		s.rmdir(id, r)
	case fxpRealpath:
		s.realpath(id, r)
	case fxpRename:
		s.rename(id, r)
	case fxpReadlink:
		p := r.str()
		s.fail(id, "sftp.readlink", errUnsupported, "path", p)
	case fxpSymlink:
		a, b := r.str(), r.str()
		s.fail(id, "sftp.symlink", errUnsupported, "linkpath", a, "targetpath", b)
	case fxpExtended:
		s.extended(id, r)
	default:
		s.fail(id, "sftp.unknown", errUnsupported, "type", typ)
	}
}

// badMessage answers a request whose fields did not parse.
func (s *server) badMessage(id uint32, event string) {
	s.fail(id, event, errBadMessage)
}

func (s *server) lookupHandle(r *reader) (string, *handle) {
	b := r.bytes()
	if len(b) > maxHandleLen {
		return "", nil
	}
	return string(b), s.handles[string(b)]
}

func (s *server) newHandle(h *handle) (string, error) {
	if len(s.handles) >= MaxHandles {
		return "", errTooManyHandles
	}
	s.next++
	name := strconv.FormatUint(s.next, 10)
	s.handles[name] = h
	return name, nil
}

// sizeLimit is the largest a file may grow.
func (s *server) sizeLimit() (int64, error) {
	if q := s.fs.Quota(); q > 0 {
		return q, errQuota
	}
	return maxFileSizeNoQuota, errFileTooLarge
}

func (s *server) open(id uint32, r *reader) {
	name := r.str()
	pflags := r.u32()
	a := r.attrs()
	if r.bad {
		s.badMessage(id, "sftp.open")
		return
	}
	p := resolve(name)
	h := &handle{path: p}
	h.write = pflags&fxfWrite != 0
	h.read = pflags&fxfRead != 0 || !h.write
	h.append = pflags&fxfAppend != 0
	err := s.openFile(h, pflags, a)
	var hname string
	if err == nil {
		hname, err = s.newHandle(h)
	}
	if err != nil {
		s.fail(id, "sftp.open", err, "path", p, "pflags", pflags)
		return
	}
	s.log.Info("The client opened a file over SFTP", "path", p, "pflags", pflags, "handle", hname)
	s.handleReply(id, hname)
}

func (s *server) openFile(h *handle, pflags uint32, a attrs) error {
	if len(s.handles) >= MaxHandles {
		return errTooManyHandles
	}
	st, err := s.fs.Stat(h.path)
	switch {
	case err == nil:
		if pflags&(fxfCreat|fxfExcl) == fxfCreat|fxfExcl {
			return fs.ErrExist
		}
		if st.IsDir() {
			return errIsDir
		}
		perm := st.Mode().Perm()
		if h.read && perm&0o400 == 0 || h.write && perm&0o200 == 0 {
			return fs.ErrPermission
		}
		if h.write && pflags&fxfTrunc != 0 {
			return s.fs.Truncate(h.path, 0)
		}
		return nil
	case errors.Is(err, fs.ErrNotExist) && pflags&fxfCreat != 0:
		perm := fs.FileMode(0o644)
		if a.flags&attrPermissions != 0 {
			perm = fs.FileMode(a.perm & 0o777)
		}
		create := perm
		if h.write && perm&0o200 == 0 {
			create |= 0o200
			h.mode, h.setMode = perm, true
		}
		if h.read && perm&0o400 == 0 {
			create |= 0o400
			h.mode, h.setMode = perm, true
		}
		return s.fs.WriteFile(h.path, nil, create)
	default:
		return err
	}
}

func (s *server) close(id uint32, r *reader) {
	name, h := s.lookupHandle(r)
	if r.bad {
		s.badMessage(id, "sftp.close")
		return
	}
	if h == nil {
		s.fail(id, "sftp.close", errBadHandle)
		return
	}
	delete(s.handles, name)
	var err error
	if h.setMode {
		err = s.fs.Chmod(h.path, h.mode)
	}
	s.log.Info("The client closed a file over SFTP", "handle", name, "path", h.path)
	s.status(id, err)
}

func (s *server) fileHandle(r *reader) (*handle, error) {
	_, h := s.lookupHandle(r)
	if h == nil || h.dir {
		return nil, errBadHandle
	}
	return h, nil
}

func (s *server) read(id uint32, r *reader) {
	h, herr := s.fileHandle(r)
	off := r.u64()
	n := r.u32()
	if r.bad {
		s.badMessage(id, "sftp.read")
		return
	}
	if herr == nil && !h.read {
		herr = errNotReadable
	}
	if herr != nil {
		s.fail(id, "sftp.read", herr)
		return
	}
	if off > math.MaxInt64 {
		s.status(id, &statusError{fxEOF, "End of file"})
		return
	}
	// Larger requests are shortened, as the draft allows and limits@
	// announces; the buffer never depends on the client's length alone.
	n = min(n, MaxData)
	s.out.start(fxpData)
	s.out.u32(id)
	lenAt := len(s.out.b)
	s.out.u32(0)
	s.out.b = slices.Grow(s.out.b, int(n))
	dataAt := len(s.out.b)
	got, err := s.fs.ReadAt(h.path, s.out.b[dataAt:dataAt+int(n)], int64(off))
	s.log.Debug("The client read a file over SFTP", "path", h.path, "offset", off, "len", n, "got", got)
	if got == 0 && n > 0 {
		if err == nil || err == io.EOF {
			err = &statusError{fxEOF, "End of file"}
		}
		s.status(id, err)
		return
	}
	s.out.b = s.out.b[:dataAt+got]
	s.out.b[lenAt] = byte(got >> 24)
	s.out.b[lenAt+1] = byte(got >> 16)
	s.out.b[lenAt+2] = byte(got >> 8)
	s.out.b[lenAt+3] = byte(got)
	s.send()
}

func (s *server) write(id uint32, r *reader) {
	h, herr := s.fileHandle(r)
	off := r.u64()
	data := r.bytes()
	if r.bad {
		s.badMessage(id, "sftp.write")
		return
	}
	if herr == nil && !h.write {
		herr = errNotWritable
	}
	if herr != nil {
		s.fail(id, "sftp.write", herr)
		return
	}
	if h.append {
		st, err := s.fs.Stat(h.path)
		if err != nil {
			s.fail(id, "sftp.write", err, "path", h.path)
			return
		}
		off = uint64(st.Size())
	}
	limit, lerr := s.sizeLimit()
	if off > uint64(limit) || off+uint64(len(data)) > uint64(limit) {
		s.fail(id, "sftp.write", lerr, "path", h.path, "offset", off, "len", len(data))
		return
	}
	_, err := s.fs.WriteAt(h.path, data, int64(off))
	if err != nil {
		s.fail(id, "sftp.write", err, "path", h.path, "offset", off, "len", len(data))
		return
	}
	s.log.Debug("The client wrote a file over SFTP", "path", h.path, "offset", off, "len", len(data))
	s.status(id, nil)
}

func (s *server) stat(id uint32, r *reader, typ byte) {
	event := "sftp.stat"
	if typ == fxpLstat {
		event = "sftp.lstat"
	}
	p := resolve(r.str())
	if r.bad {
		s.badMessage(id, event)
		return
	}
	// No symbolic links exist, so LSTAT and STAT agree.
	st, err := s.fs.Stat(p)
	if err != nil {
		s.fail(id, event, err, "path", p)
		return
	}
	s.log.Debug(event, "path", p)
	s.attrsReply(id, st)
}

func (s *server) fstat(id uint32, r *reader) {
	_, h := s.lookupHandle(r)
	if r.bad {
		s.badMessage(id, "sftp.fstat")
		return
	}
	if h == nil {
		s.fail(id, "sftp.fstat", errBadHandle)
		return
	}
	st, err := s.fs.Stat(h.path)
	if err != nil {
		s.fail(id, "sftp.fstat", err, "path", h.path)
		return
	}
	s.log.Debug("The client read a file's attributes over SFTP", "path", h.path)
	s.attrsReply(id, st)
}

func (s *server) setstat(id uint32, r *reader) {
	p := resolve(r.str())
	a := r.attrs()
	if r.bad {
		s.badMessage(id, "sftp.setstat")
		return
	}
	err := s.setattrs(p, a)
	s.log.Info("The client set attributes over SFTP", "path", p, "flags", a.flags, "err", err)
	s.status(id, err)
}

func (s *server) fsetstat(id uint32, r *reader) {
	_, h := s.lookupHandle(r)
	a := r.attrs()
	if r.bad {
		s.badMessage(id, "sftp.fsetstat")
		return
	}
	if h == nil {
		s.fail(id, "sftp.fsetstat", errBadHandle)
		return
	}
	err := s.setattrs(h.path, a)
	if err == nil && a.flags&attrPermissions != 0 {
		// An explicit chmod wins over the mode deferred to close.
		h.setMode = false
	}
	s.log.Info("The client set a file's attributes over SFTP", "path", h.path, "flags", a.flags, "err", err)
	s.status(id, err)
}

// setattrs applies the attributes in the order OpenSSH does: size,
// permissions, times, owner.
func (s *server) setattrs(p string, a attrs) error {
	st, err := s.fs.Stat(p)
	if err != nil {
		return err
	}
	if a.flags&attrSize != 0 {
		if st.IsDir() {
			return errIsDir
		}
		limit, lerr := s.sizeLimit()
		if a.size > uint64(limit) {
			return lerr
		}
		if err := s.fs.Truncate(p, int64(a.size)); err != nil {
			return err
		}
	}
	if a.flags&attrPermissions != 0 {
		if err := s.fs.Chmod(p, fs.FileMode(a.perm&0o777)); err != nil {
			return err
		}
	}
	if a.flags&attrACModTime != 0 {
		if err := s.fs.Chtimes(p, time.Unix(int64(a.mtime), 0)); err != nil {
			return err
		}
	}
	if a.flags&attrUIDGID != 0 && (a.uid != ownerUID || a.gid != ownerGID) {
		// There is one account; giving a file away is what a non-root
		// user cannot do either.
		return fs.ErrPermission
	}
	return nil
}

func (s *server) opendir(id uint32, r *reader) {
	p := resolve(r.str())
	if r.bad {
		s.badMessage(id, "sftp.opendir")
		return
	}
	h, err := s.openDir(p)
	var name string
	if err == nil {
		name, err = s.newHandle(h)
	}
	if err != nil {
		s.fail(id, "sftp.opendir", err, "path", p)
		return
	}
	s.log.Info("The client opened a directory over SFTP", "path", p, "handle", name, "entries", len(h.entries))
	s.handleReply(id, name)
}

func (s *server) openDir(p string) (*handle, error) {
	if len(s.handles) >= MaxHandles {
		return nil, errTooManyHandles
	}
	st, err := s.fs.Stat(p)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() {
		return nil, errNotDir
	}
	list, err := s.fs.List(p)
	if err != nil {
		return nil, err
	}
	// "." and ".." come first, as readdir(3) gives them to OpenSSH.
	entries := make([]entry, 0, len(list)+2)
	entries = append(entries, entry{".", st})
	if up, err := s.fs.Stat(path.Dir(p)); err == nil {
		entries = append(entries, entry{"..", up})
	}
	for _, e := range list {
		entries = append(entries, entry{e.Name(), e})
	}
	return &handle{path: p, dir: true, entries: entries}, nil
}

func (s *server) readdir(id uint32, r *reader) {
	_, h := s.lookupHandle(r)
	if r.bad {
		s.badMessage(id, "sftp.readdir")
		return
	}
	if h == nil || !h.dir {
		s.fail(id, "sftp.readdir", errBadHandle)
		return
	}
	if h.pos >= len(h.entries) {
		s.log.Debug("The client listed a directory over SFTP", "path", h.path, "eof", true)
		s.status(id, &statusError{fxEOF, "End of file"})
		return
	}
	now := s.now()
	s.out.start(fxpName)
	s.out.u32(id)
	countAt := len(s.out.b)
	s.out.u32(0)
	count := 0
	// Names are bounded (a component cannot exceed a packet), but the
	// batch also stops well before the client's packet limit.
	for h.pos < len(h.entries) && count < readdirBatch && len(s.out.b) < MaxPacket/2 {
		e := h.entries[h.pos]
		s.out.str(e.name)
		s.out.str(longname(e.name, e.info, now))
		s.out.attrs(attrsOf(e.info))
		h.pos++
		count++
	}
	s.out.b[countAt] = byte(count >> 24)
	s.out.b[countAt+1] = byte(count >> 16)
	s.out.b[countAt+2] = byte(count >> 8)
	s.out.b[countAt+3] = byte(count)
	s.log.Debug("The client listed a directory over SFTP", "path", h.path, "count", count)
	s.send()
}

func (s *server) remove(id uint32, r *reader) {
	p := resolve(r.str())
	if r.bad {
		s.badMessage(id, "sftp.remove")
		return
	}
	err := s.removeFile(p)
	s.log.Info("The client removed a file over SFTP", "path", p, "err", err)
	s.status(id, err)
}

func (s *server) removeFile(p string) error {
	st, err := s.fs.Stat(p)
	if err != nil {
		return err
	}
	// Section 6.5: REMOVE does not remove directories.
	if st.IsDir() {
		return errIsDir
	}
	return s.fs.Remove(p)
}

func (s *server) mkdir(id uint32, r *reader) {
	p := resolve(r.str())
	a := r.attrs()
	if r.bad {
		s.badMessage(id, "sftp.mkdir")
		return
	}
	perm := fs.FileMode(0o755)
	if a.flags&attrPermissions != 0 {
		perm = fs.FileMode(a.perm & 0o777)
	}
	err := s.fs.Mkdir(p, perm)
	if err == nil && a.flags&attrACModTime != 0 {
		err = s.fs.Chtimes(p, time.Unix(int64(a.mtime), 0))
	}
	s.log.Info("The client made a directory over SFTP", "path", p, "perm", perm, "err", err)
	s.status(id, err)
}

func (s *server) rmdir(id uint32, r *reader) {
	p := resolve(r.str())
	if r.bad {
		s.badMessage(id, "sftp.rmdir")
		return
	}
	err := s.removeDir(p)
	s.log.Info("The client removed a directory over SFTP", "path", p, "err", err)
	s.status(id, err)
}

func (s *server) removeDir(p string) error {
	st, err := s.fs.Stat(p)
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return errNotDir
	}
	return s.fs.Remove(p)
}

func (s *server) realpath(id uint32, r *reader) {
	raw := r.str()
	if r.bad {
		s.badMessage(id, "sftp.realpath")
		return
	}
	// The default directory is "/"; canonicalisation is lexical, since
	// there are no symbolic links to follow. Like OpenSSH, a missing
	// final component is not an error (clients canonicalise upload
	// targets before creating them).
	p := resolve(raw)
	s.log.Debug("The client resolved a path over SFTP", "path", raw, "resolved", p)
	s.out.start(fxpName)
	s.out.u32(id)
	s.out.u32(1)
	s.out.str(p)
	s.out.str(p)
	s.out.attrs(attrs{})
	s.send()
}

func (s *server) rename(id uint32, r *reader) {
	oldp := resolve(r.str())
	newp := resolve(r.str())
	if r.bad {
		s.badMessage(id, "sftp.rename")
		return
	}
	err := s.renameExcl(oldp, newp)
	s.log.Info("The client renamed a file over SFTP", "from", oldp, "to", newp, "err", err)
	s.status(id, err)
}

func (s *server) renameExcl(oldp, newp string) error {
	if _, err := s.fs.Stat(oldp); err != nil {
		return err
	}
	// Section 6.5: an existing newpath is an error in version 3.
	if _, err := s.fs.Stat(newp); err == nil {
		return fs.ErrExist
	}
	return s.fs.Rename(oldp, newp)
}

func (s *server) extended(id uint32, r *reader) {
	name := r.str()
	if r.bad {
		s.badMessage(id, "sftp.extended")
		return
	}
	switch name {
	case "posix-rename@openssh.com":
		oldp, newp := resolve(r.str()), resolve(r.str())
		if r.bad {
			s.badMessage(id, "sftp.posix_rename")
			return
		}
		err := s.fs.Rename(oldp, newp)
		s.log.Info("The client renamed a file over SFTP (POSIX)", "from", oldp, "to", newp, "err", err)
		s.status(id, err)
	case "statvfs@openssh.com":
		p := resolve(r.str())
		if r.bad {
			s.badMessage(id, "sftp.statvfs")
			return
		}
		if _, err := s.fs.Stat(p); err != nil {
			s.fail(id, "sftp.statvfs", err, "path", p)
			return
		}
		s.log.Info("The client read file system statistics over SFTP", "path", p)
		s.statvfs(id)
	case "fstatvfs@openssh.com":
		_, h := s.lookupHandle(r)
		if r.bad {
			s.badMessage(id, "sftp.fstatvfs")
			return
		}
		if h == nil {
			s.fail(id, "sftp.fstatvfs", errBadHandle)
			return
		}
		s.log.Info("The client read file system statistics over SFTP", "path", h.path)
		s.statvfs(id)
	case "fsync@openssh.com":
		h, err := s.fileHandle(r)
		if r.bad {
			s.badMessage(id, "sftp.fsync")
			return
		}
		// Memory needs no flushing; only the handle is checked.
		if err == nil {
			s.log.Info("The client synced a file over SFTP", "path", h.path)
		}
		s.status(id, err)
	case "limits@openssh.com":
		s.log.Info("The client asked for the SFTP limits")
		s.out.start(fxpExtendedReply)
		s.out.u32(id)
		s.out.u64(MaxPacket)
		s.out.u64(MaxData)
		s.out.u64(MaxData)
		s.out.u64(MaxHandles)
		s.send()
	default:
		// hardlink@openssh.com lands here too: the tree has no links.
		s.fail(id, "sftp.extended", errUnsupported, "request", name)
	}
}

// statvfs block and inode figures.
const (
	statvfsBlock     = 4096
	statvfsInodes    = 1 << 16
	statvfsNameMax   = 255
	statvfsNoSUID    = 0x2
	statvfsFSID      = 0x706970656c657474 // "pipelett"
	statvfsNoQuotaSz = 1 << 30
)

func (s *server) statvfs(id uint32) {
	total := s.fs.Quota()
	if total <= 0 {
		total = statvfsNoQuotaSz
	}
	free := max(total-s.fs.Used(), 0)
	files := uint64(countNodes(s.fs, "/", statvfsInodes))
	s.out.start(fxpExtendedReply)
	s.out.u32(id)
	s.out.u64(statvfsBlock)                                      // f_bsize
	s.out.u64(statvfsBlock)                                      // f_frsize
	s.out.u64(uint64((total + statvfsBlock - 1) / statvfsBlock)) // f_blocks
	s.out.u64(uint64(free / statvfsBlock))                       // f_bfree
	s.out.u64(uint64(free / statvfsBlock))                       // f_bavail
	s.out.u64(statvfsInodes)                                     // f_files
	s.out.u64(statvfsInodes - files)                             // f_ffree
	s.out.u64(statvfsInodes - files)                             // f_favail
	s.out.u64(statvfsFSID)                                       // f_fsid
	s.out.u64(statvfsNoSUID)                                     // f_flag
	s.out.u64(statvfsNameMax)                                    // f_namemax
	s.send()
}

// countNodes counts the entries below dir, stopping at limit.
func countNodes(f *vfs.FS, dir string, limit int) int {
	n := 1
	list, err := f.List(dir)
	if err != nil {
		return n
	}
	for _, e := range list {
		if n >= limit {
			return limit
		}
		if e.IsDir() {
			n += countNodes(f, path.Join(dir, e.Name()), limit-n)
		} else {
			n++
		}
	}
	return min(n, limit)
}

func clampTime(t time.Time) uint32 {
	u := t.Unix()
	switch {
	case u < 0:
		return 0
	case u > math.MaxUint32:
		return math.MaxUint32
	}
	return uint32(u)
}

func attrsOf(st vfs.Info) attrs {
	perm := uint32(st.Mode().Perm())
	if st.IsDir() {
		perm |= sIFDIR
	} else {
		perm |= sIFREG
	}
	t := clampTime(st.ModTime())
	return attrs{
		flags: attrSize | attrUIDGID | attrPermissions | attrACModTime,
		size:  uint64(max(st.Size(), 0)),
		uid:   ownerUID,
		gid:   ownerGID,
		perm:  perm,
		atime: t,
		mtime: t,
	}
}

// longname formats a READDIR entry the way OpenSSH's ls_file does, the
// layout section 7 recommends: mode, links, owner, group, size, date,
// name, with "Mon dd hh:mm" for the last six months and "Mon dd  yyyy"
// otherwise.
func longname(name string, st vfs.Info, now time.Time) string {
	nlink := 1
	if st.IsDir() {
		nlink = 2
	}
	t := st.ModTime().UTC()
	date := t.Format("Jan _2  2006")
	if t.After(now.Add(-182*24*time.Hour)) && !t.After(now) {
		date = t.Format("Jan _2 15:04")
	}
	return fmt.Sprintf("%s %4d %-8s %-8s %8d %s %s",
		st.Mode().String(), nlink, ownerName, ownerName, st.Size(), date, name)
}
