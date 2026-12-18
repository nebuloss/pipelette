package session

import (
	"io"
	"sync"
	"sync/atomic"

	"github.com/nebuloss/pipelette/internal/charset"
)

// translator is where the session's bytes meet the wire: everything
// above it (the line discipline, every backend, the admin UI's watchers)
// is UTF-8; below it the client gets and sends the host's character set.
//
//	backend --Write--> ldisc --> mirror --> translator.Write (UTF-8 -> set) --> Output
//	client --Input--> translator.decode (set -> UTF-8) --> ldisc --> Read
//
// A program that needs the wire's own bytes (a file transfer, a hex
// dump) turns it off for one direction (SetWireInput, SetWireOutput).
type translator struct {
	set     atomic.Pointer[charset.Set]
	wireIn  atomic.Bool
	wireOut atomic.Bool
	// missing counts characters sent as '?', undefined bytes received.
	missing   atomic.Int64
	undefined atomic.Int64

	mu  sync.Mutex
	enc charset.Encoder
	out io.Writer
	buf []byte
}

func (t *translator) Write(p []byte) (int, error) {
	cs := t.set.Load()
	if t.wireOut.Load() || cs.UTF8() {
		t.mu.Lock()
		defer t.mu.Unlock()
		if rest := t.enc.Flush(); len(rest) > 0 {
			if _, err := t.out.Write(rest); err != nil {
				return 0, err
			}
		}
		return t.out.Write(p)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	var n int
	t.buf, n = t.enc.Append(cs, t.buf[:0], p)
	if n > 0 {
		t.missing.Add(int64(n))
	}
	if len(t.buf) > 0 {
		if _, err := t.out.Write(t.buf); err != nil {
			return 0, err
		}
	}
	if cap(t.buf) > 64<<10 {
		t.buf = nil
	}
	return len(p), nil
}

// decode turns what the client sent into UTF-8.
func (t *translator) decode(p []byte) []byte {
	cs := t.set.Load()
	if t.wireIn.Load() || cs.UTF8() {
		return p
	}
	out, bad := cs.Decode(make([]byte, 0, len(p)+len(p)/2), p)
	if bad > 0 {
		t.undefined.Add(int64(bad))
	}
	return out
}

// Charset is the character set the host sends and reads: UTF-8 unless
// the server or the account says otherwise.
func (s *Session) Charset() *charset.Set { return s.tr.set.Load() }

// SetCharset changes the character set, from the next byte on.
func (s *Session) SetCharset(cs *charset.Set) {
	if cs == nil {
		cs = charset.UTF8Set()
	}
	old := s.tr.set.Swap(cs)
	s.ld.SetUTF8Text(!cs.UTF8())
	if old != cs {
		if old != nil {
			s.log.Info("Set the character set", "charset", cs.ID)
		}
		if s.p.OnCharset != nil {
			s.p.OnCharset(cs)
		}
	}
}

// SetWireInput hands the client's bytes to Read untranslated while on
// (a hex dump, a file transfer): what the wire carries, whatever the
// character set.
func (s *Session) SetWireInput(on bool) { s.tr.wireIn.Store(on) }

// SetWireOutput sends what is written untranslated while on (a file
// transfer's packets).
func (s *Session) SetWireOutput(on bool) { s.tr.wireOut.Store(on) }

// CharsetCounts are the characters sent as '?' because the set lacks
// them, and the bytes received that the set leaves undefined.
func (s *Session) CharsetCounts() (missing, undefined int64) {
	return s.tr.missing.Load(), s.tr.undefined.Load()
}
