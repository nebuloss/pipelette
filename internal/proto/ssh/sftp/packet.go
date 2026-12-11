package sftp

import (
	"encoding/binary"
	"errors"
	"io"
)

// Packet types, draft-ietf-secsh-filexfer-02 section 3.
const (
	fxpInit          = 1
	fxpVersion       = 2
	fxpOpen          = 3
	fxpClose         = 4
	fxpRead          = 5
	fxpWrite         = 6
	fxpLstat         = 7
	fxpFstat         = 8
	fxpSetstat       = 9
	fxpFsetstat      = 10
	fxpOpendir       = 11
	fxpReaddir       = 12
	fxpRemove        = 13
	fxpMkdir         = 14
	fxpRmdir         = 15
	fxpRealpath      = 16
	fxpStat          = 17
	fxpRename        = 18
	fxpReadlink      = 19
	fxpSymlink       = 20
	fxpStatus        = 101
	fxpHandle        = 102
	fxpData          = 103
	fxpName          = 104
	fxpAttrs         = 105
	fxpExtended      = 200
	fxpExtendedReply = 201
)

// Status codes, section 7.
const (
	fxOK               = 0
	fxEOF              = 1
	fxNoSuchFile       = 2
	fxPermissionDenied = 3
	fxFailure          = 4
	fxBadMessage       = 5
	fxNoConnection     = 6
	fxConnectionLost   = 7
	fxOpUnsupported    = 8
)

// Open flags, section 6.3.
const (
	fxfRead   = 0x01
	fxfWrite  = 0x02
	fxfAppend = 0x04
	fxfCreat  = 0x08
	fxfTrunc  = 0x10
	fxfExcl   = 0x20
)

// Attribute flags, section 5.
const (
	attrSize        = 0x00000001
	attrUIDGID      = 0x00000002
	attrPermissions = 0x00000004
	attrACModTime   = 0x00000008
	attrExtended    = 0x80000000
	attrKnown       = attrSize | attrUIDGID | attrPermissions | attrACModTime | attrExtended
)

// POSIX file type bits carried in the permissions field.
const (
	sIFMT  = 0o170000
	sIFDIR = 0o040000
	sIFREG = 0o100000
)

const (
	// ProtocolVersion is the only version served.
	ProtocolVersion = 3
	// MaxPacket bounds the length field of an incoming packet (the
	// bytes after the length itself), as OpenSSH's SFTP_MAX_MSG_LENGTH.
	// It is announced by limits@openssh.com.
	MaxPacket = 256 << 10
	// MaxData is the largest READ answered and WRITE accepted, leaving
	// room for the packet header inside MaxPacket.
	MaxData = 255 << 10
	// MaxHandles is the number of handles a session may hold open.
	MaxHandles = 64
	// maxHandleLen is the limit section 6 puts on handle strings.
	maxHandleLen = 256
)

var (
	errShort    = errors.New("sftp: truncated packet")
	errTooLong  = errors.New("sftp: packet longer than the maximum")
	errTooShort = errors.New("sftp: packet without a type")
)

// reader decodes the SSH wire types of a packet body. Errors are sticky
// so a request decoder reads every field and checks once.
type reader struct {
	b   []byte
	bad bool
}

func (r *reader) u32() uint32 {
	if len(r.b) < 4 {
		r.bad = true
		r.b = nil
		return 0
	}
	v := binary.BigEndian.Uint32(r.b)
	r.b = r.b[4:]
	return v
}

func (r *reader) u64() uint64 {
	if len(r.b) < 8 {
		r.bad = true
		r.b = nil
		return 0
	}
	v := binary.BigEndian.Uint64(r.b)
	r.b = r.b[8:]
	return v
}

// bytes returns a string field without copying. Its length is checked
// against what is left in the packet, so it never allocates.
func (r *reader) bytes() []byte {
	n := r.u32()
	if r.bad || uint64(n) > uint64(len(r.b)) {
		r.bad = true
		r.b = nil
		return nil
	}
	v := r.b[:n:n]
	r.b = r.b[n:]
	return v
}

func (r *reader) str() string { return string(r.bytes()) }

// attrs is the ATTRS compound type of section 5.
type attrs struct {
	flags    uint32
	size     uint64
	uid, gid uint32
	perm     uint32
	atime    uint32
	mtime    uint32
}

func (r *reader) attrs() attrs {
	var a attrs
	a.flags = r.u32()
	if a.flags&^attrKnown != 0 {
		// Section 5: unsupported bits are a protocol error.
		r.bad = true
		return a
	}
	if a.flags&attrSize != 0 {
		a.size = r.u64()
	}
	if a.flags&attrUIDGID != 0 {
		a.uid = r.u32()
		a.gid = r.u32()
	}
	if a.flags&attrPermissions != 0 {
		a.perm = r.u32()
	}
	if a.flags&attrACModTime != 0 {
		a.atime = r.u32()
		a.mtime = r.u32()
	}
	if a.flags&attrExtended != 0 {
		// Every pair costs at least 8 bytes, so the packet length bounds
		// the loop whatever the count says.
		n := r.u32()
		for i := uint32(0); i < n && !r.bad; i++ {
			r.bytes()
			r.bytes()
		}
	}
	return a
}

// writer builds one outgoing packet, length prefix included.
type writer struct{ b []byte }

func (w *writer) start(typ byte) {
	w.b = append(w.b[:0], 0, 0, 0, 0, typ)
}

func (w *writer) u8(v byte)      { w.b = append(w.b, v) }
func (w *writer) u32(v uint32)   { w.b = binary.BigEndian.AppendUint32(w.b, v) }
func (w *writer) u64(v uint64)   { w.b = binary.BigEndian.AppendUint64(w.b, v) }
func (w *writer) str(s string)   { w.u32(uint32(len(s))); w.b = append(w.b, s...) }
func (w *writer) bytes(b []byte) { w.u32(uint32(len(b))); w.b = append(w.b, b...) }

func (w *writer) attrs(a attrs) {
	w.u32(a.flags)
	if a.flags&attrSize != 0 {
		w.u64(a.size)
	}
	if a.flags&attrUIDGID != 0 {
		w.u32(a.uid)
		w.u32(a.gid)
	}
	if a.flags&attrPermissions != 0 {
		w.u32(a.perm)
	}
	if a.flags&attrACModTime != 0 {
		w.u32(a.atime)
		w.u32(a.mtime)
	}
	if a.flags&attrExtended != 0 {
		// Extended pairs are never kept, so none are written back.
		w.u32(0)
	}
}

// finish fills in the length prefix and returns the packet.
func (w *writer) finish() []byte {
	binary.BigEndian.PutUint32(w.b, uint32(len(w.b)-4))
	return w.b
}

// readPacket reads one packet into buf (grown as needed, never beyond
// MaxPacket) and returns its type and body. io.EOF means the peer closed
// cleanly between packets.
func readPacket(r io.Reader, buf []byte) (byte, []byte, []byte, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		if err == io.ErrUnexpectedEOF {
			err = errShort
		}
		return 0, nil, buf, err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n < 1 {
		return 0, nil, buf, errTooShort
	}
	if n > MaxPacket {
		return 0, nil, buf, errTooLong
	}
	if uint32(cap(buf)) < n {
		buf = make([]byte, n)
	}
	buf = buf[:n]
	if _, err := io.ReadFull(r, buf); err != nil {
		return 0, nil, buf, errShort
	}
	return buf[0], buf[1:], buf, nil
}
