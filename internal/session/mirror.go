package session

import "sync"

// mirrorKeep is how much of a session's output it keeps for a watcher
// that arrives later.
const mirrorKeep = 64 << 10

// mirror copies what a session sends to its client (the terminal's bytes,
// before the protocol's framing) to the admin UI's watchers: the latest
// output kept, then each write as it goes.
type mirror struct {
	out interface{ Write([]byte) (int, error) }

	mu       sync.Mutex
	buf      []byte
	watchers map[chan []byte]struct{}
	closed   bool
}

func (m *mirror) Write(p []byte) (int, error) {
	n, err := m.out.Write(p)
	if n > 0 {
		m.observe(p[:n])
	}
	return n, err
}

// observe copies to the watchers what reached the client another way
// (a protocol's driver writing records).
func (m *mirror) observe(p []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.buf = append(m.buf, p...)
	if len(m.buf) > mirrorKeep {
		m.buf = append([]byte(nil), m.buf[len(m.buf)-mirrorKeep:]...)
	}
	for w := range m.watchers {
		select {
		case w <- append([]byte(nil), p...):
		default: // too slow: let go, it may watch again
			delete(m.watchers, w)
			close(w)
		}
	}
}

func (m *mirror) close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	for w := range m.watchers {
		delete(m.watchers, w)
		close(w)
	}
}

// Watch returns what the session sent its client lately, then a channel
// of what it sends, closed when the session ends or the watcher falls
// behind; stop lets go of it. On an ended session the channel is nil.
func (s *Session) Watch() (past []byte, live <-chan []byte, stop func()) {
	m := s.mirror
	m.mu.Lock()
	defer m.mu.Unlock()
	past = append([]byte(nil), m.buf...)
	if m.closed {
		return past, nil, func() {}
	}
	w := make(chan []byte, 256)
	if m.watchers == nil {
		m.watchers = map[chan []byte]struct{}{}
	}
	m.watchers[w] = struct{}{}
	return past, w, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if _, ok := m.watchers[w]; ok {
			delete(m.watchers, w)
			close(w)
		}
	}
}
