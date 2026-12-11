package telnet

import (
	"io"
	"sync"
)

// writer is the session's Output: it applies the NVT output rules of
// RFC 854 to data, and serialises data with the commands the negotiation
// sends, so neither ever splits the other.
type writer struct {
	mu     sync.Mutex
	w      io.Writer
	binary bool // we transmit in binary (RFC 856): only IAC doubling
	// cr: the last data byte sent was a CR in NVT mode. RFC 854 wants
	// CR LF or CR NUL; whether the CR is a new line is only known from
	// the next byte, so the CR goes out at once (the client moves the
	// cursor without waiting) and the NUL, if needed, with what follows.
	cr  bool
	buf []byte
}

// Write sends data from the line discipline.
func (w *writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	b := w.buf[:0]
	for _, c := range p {
		if w.cr {
			w.cr = false
			if c != '\n' {
				b = append(b, 0)
			}
		}
		switch {
		case c == IAC:
			b = append(b, IAC, IAC)
		case c == '\r' && !w.binary:
			b = append(b, c)
			w.cr = true
		default:
			// A bare LF stays a bare LF: it is the NVT's "line feed,
			// same column", and the line discipline's ONLCR has
			// already turned the program's new lines into CR LF.
			b = append(b, c)
		}
	}
	w.buf = b[:0]
	if _, err := w.w.Write(b); err != nil {
		return 0, err
	}
	return len(p), nil
}

// command sends protocol bytes as they are (the caller doubles IAC in
// subnegotiation data).
func (w *writer) command(b []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cr {
		// A command between CR and its LF could confuse a client's NVT
		// state machine: settle the CR as CR NUL first.
		w.cr = false
		b = append([]byte{0}, b...)
	}
	_, err := w.w.Write(b)
	return err
}

// setBinary switches the output mode. RFC 854 3c: the change takes
// effect at this point of the stream.
func (w *writer) setBinary(on bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if on && w.cr {
		w.cr = false
		_, _ = w.w.Write([]byte{0})
	}
	w.binary = on
}
