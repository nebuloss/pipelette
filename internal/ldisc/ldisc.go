// Package ldisc is an emulated line discipline: what a Unix kernel's tty
// driver does between a terminal and a program, written in Go so that no
// real PTY is needed.
//
// It follows the POSIX General Terminal Interface (IEEE Std 1003.1,
// Base Definitions chapter 11, termios) for the flags and special
// characters listed in modes.go, with Linux's behaviour where POSIX leaves
// a choice (ECHOCTL, ECHOKE, IUTF8 erase, _POSIX_VDISABLE = 0).
// CONFORMANCE.md lists what is implemented.
//
// Data flows two ways:
//
//	client --Input--> [input processing, echo, line editing] --Read--> backend
//	backend --Write--> [output processing (OPOST)] --------> out (the protocol)
//
// Echo is written to out through the same output processing, as a tty does.
package ldisc

import (
	"errors"
	"io"
	"os"
	"sync"
	"time"
	"unicode/utf8"
)

// Signal is a signal the line discipline generates from a special
// character (ISIG).
type Signal string

const (
	SIGINT  Signal = "INT"
	SIGQUIT Signal = "QUIT"
	SIGTSTP Signal = "TSTP"
)

// ErrInterrupted is returned once by Read after a signal character, as a
// blocked read(2) returns EINTR.
var ErrInterrupted = errors.New("ldisc: interrupted")

const (
	// MaxLine is the longest canonical line (Linux N_TTY_BUF_SIZE - 1);
	// further characters are dropped until a line terminator.
	MaxLine = 4095
	// MaxQueued bounds input waiting to be read; beyond it input is
	// dropped and counted, like a tty's buffer overrun.
	MaxQueued = 1 << 20
)

type chunk struct {
	data  []byte
	eof   bool
	canon bool
}

// Discipline is one terminal's line discipline. It is safe for one
// reader, any number of writers and one input feeder at a time.
type Discipline struct {
	mu         sync.Mutex
	cond       *sync.Cond
	modes      Modes
	serverEcho bool
	line       []byte
	queue      []chunk
	queued     int
	interrupt  bool
	lnext      bool
	stopped    bool
	discard    bool
	closed     bool
	inputDone  bool
	overruns   int
	onSignal   func(Signal)
	onIdle     func()
	waiting    bool
	deadline   time.Time   // SetReadDeadline; zero: none
	timer      *time.Timer // wakes a Read waiting past the deadline

	outMu    sync.Mutex
	out      io.Writer
	col      int
	rawInput bool // SetRawInput: bytes go to Read untouched
	utf8Text bool // SetUTF8Text: erase whole UTF-8 characters, whatever IUTF8
}

// New returns a discipline writing to out with modes m. onSignal, if not
// nil, is called (without locks held) for each signal character.
func New(out io.Writer, m Modes, onSignal func(Signal)) *Discipline {
	l := &Discipline{modes: m, serverEcho: true, out: out, onSignal: onSignal}
	l.cond = sync.NewCond(&l.mu)
	return l
}

// Modes returns the current modes.
func (l *Discipline) Modes() Modes {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.modes
}

// SetModes changes the modes, like tcsetattr(TCSANOW). A partial line
// becomes readable when canonical mode is turned off.
func (l *Discipline) SetModes(m Modes) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.modes.Has(ICANON) && !m.Has(ICANON) && len(l.line) > 0 {
		l.enqueue(l.line, false)
		l.line = nil
	}
	l.modes = m
	if !m.Has(IXON) {
		l.stopped = false
	}
	l.cond.Broadcast()
}

// SetServerEcho says whether the server side may echo at all. Telnet
// turns it off when the client keeps echo (RFC 857); raw TCP clients echo
// locally. ECHO in the modes is only honoured when this is on.
func (l *Discipline) SetServerEcho(on bool) {
	l.mu.Lock()
	l.serverEcho = on
	l.mu.Unlock()
}

// ServerEcho reports the value set by SetServerEcho.
func (l *Discipline) ServerEcho() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.serverEcho
}

// Overruns counts input bytes dropped because nobody read them.
func (l *Discipline) Overruns() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.overruns
}

// Close wakes readers and writers; Read returns io.EOF once the queue is
// drained, Write returns io.ErrClosedPipe.
func (l *Discipline) Close() {
	l.mu.Lock()
	l.closed = true
	l.stopped = false
	l.cond.Broadcast()
	l.mu.Unlock()
}

// CloseInput marks the end of the client's input (an SSH channel EOF):
// once the queue is drained Read returns io.EOF, but output still works.
func (l *Discipline) CloseInput() {
	l.mu.Lock()
	l.inputDone = true
	l.cond.Broadcast()
	l.mu.Unlock()
}

// InputClosed reports whether CloseInput was called.
func (l *Discipline) InputClosed() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.inputDone
}

// Input processes bytes received from the client.
//
// The echo goes out before a reader can see the input, as a tty's does:
// the output lock is taken first, so a program that reads the line and
// writes (a prompt) writes after the line's echo.
func (l *Discipline) Input(p []byte) {
	l.outMu.Lock()
	l.mu.Lock()
	var echo []byte
	var sigs []Signal
	for _, c := range p {
		echo, sigs = l.input(c, echo, sigs)
	}
	m := l.modes
	l.cond.Broadcast()
	l.mu.Unlock()
	if len(echo) > 0 {
		_ = l.emitLocked(m, echo)
	}
	l.outMu.Unlock()
	if l.onSignal != nil {
		for _, s := range sigs {
			l.onSignal(s)
		}
	}
}

func (l *Discipline) echoing() bool { return l.serverEcho && l.modes.Has(ECHO) }

// SetRawInput hands every byte received to Read as it is — no echo, no
// line editing, no signal, no translation — without changing the modes:
// a program that edits its own line (the shell, as readline does) reads
// raw while stty and the protocol go on changing the modes it will run
// in afterwards.
//
// A partial line typed before (type-ahead while a command ran, already
// echoed) becomes readable, as when canonical mode is turned off
// (SetModes): the program gets it first, nothing typed is lost.
func (l *Discipline) SetRawInput(on bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if on && !l.rawInput && len(l.line) > 0 {
		l.enqueue(l.line, false)
		l.line = nil
		l.cond.Broadcast()
	}
	l.rawInput = on
}

// SetUTF8Text says the text it carries is UTF-8 whatever IUTF8 says:
// the session translates a single-byte character set on the wire into
// UTF-8 (package charset), so one character typed is one UTF-8
// character here, and ERASE removes it whole, as a tty without IUTF8
// removes one byte of a single-byte set.
func (l *Discipline) SetUTF8Text(on bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.utf8Text = on
}

// input handles one byte with l.mu held, appending what must be echoed.
func (l *Discipline) input(c byte, echo []byte, sigs []Signal) ([]byte, []Signal) {
	m := &l.modes
	if l.rawInput {
		l.enqueue([]byte{c}, false)
		return echo, sigs
	}
	if l.lnext {
		l.lnext = false
		if l.echoing() {
			echo = append(echo, '\b')
			echo = l.echoChar(echo, c)
		}
		l.addToLine(c)
		return echo, sigs
	}
	if m.Has(ISTRIP) {
		c &= 0x7f
	}
	switch {
	case c == '\r' && m.Has(IGNCR):
		return echo, sigs
	case c == '\r' && m.Has(ICRNL):
		c = '\n'
	case c == '\n' && m.Has(INLCR):
		c = '\r'
	}
	is := func(i CC) bool { return m.CC[i] != Disabled && c == m.CC[i] }

	if m.Has(IXON) {
		if is(VSTOP) {
			l.stopped = true
			return echo, sigs
		}
		if is(VSTART) {
			l.stopped = false
			return echo, sigs
		}
		if m.Has(IXANY) {
			l.stopped = false
		}
	}
	if m.Has(ISIG) {
		var sig Signal
		switch {
		case is(VINTR):
			sig = SIGINT
		case is(VQUIT):
			sig = SIGQUIT
		case is(VSUSP):
			sig = SIGTSTP
		}
		if sig != "" {
			if !m.Has(NOFLSH) {
				l.line = nil
				l.queue = nil
				l.queued = 0
			}
			if l.echoing() {
				echo = l.echoChar(echo, c)
			}
			l.interrupt = true
			return echo, append(sigs, sig)
		}
	}
	if m.Has(IEXTEN) && is(VDISCARD) {
		l.discard = !l.discard
		return echo, sigs
	}
	if !m.Has(ICANON) {
		if l.echoing() {
			echo = l.echoChar(echo, c)
		}
		l.enqueue([]byte{c}, false)
		return echo, sigs
	}

	switch {
	case m.Has(IEXTEN) && is(VLNEXT):
		l.lnext = true
		if l.echoing() {
			echo = append(echo, '^')
		}
	case is(VERASE):
		echo = l.eraseChar(echo, c, false)
	case m.Has(IEXTEN) && is(VWERASE):
		echo = l.eraseWord(echo, c)
	case is(VKILL):
		echo = l.killLine(echo, c)
	case m.Has(IEXTEN) && is(VREPRINT):
		if l.echoing() {
			echo = l.echoChar(echo, c)
			echo = append(echo, '\n')
			for _, b := range l.line {
				echo = l.echoChar(echo, b)
			}
		}
	case is(VEOF):
		if len(l.line) > 0 {
			l.enqueue(l.line, false)
		} else {
			l.enqueue(nil, true)
		}
		l.line = nil
	case c == '\n' || is(VEOL) || is(VEOL2):
		l.line = append(l.line, c)
		if l.echoing() || (c == '\n' && l.serverEcho && m.Has(ECHONL)) {
			echo = l.echoChar(echo, c)
		}
		l.enqueue(l.line, false)
		l.line = nil
	default:
		if len(l.line) >= MaxLine {
			return echo, sigs
		}
		l.line = append(l.line, c)
		if l.echoing() {
			echo = l.echoChar(echo, c)
		}
	}
	return echo, sigs
}

func (l *Discipline) addToLine(c byte) {
	if !l.modes.Has(ICANON) {
		l.enqueue([]byte{c}, false)
		return
	}
	if len(l.line) < MaxLine {
		l.line = append(l.line, c)
	}
}

func isCtl(c byte) bool { return (c < 0x20 && c != '\t' && c != '\n') || c == 0x7f }

// echoChar appends the echo of c (ECHOCTL caret notation for controls).
func (l *Discipline) echoChar(echo []byte, c byte) []byte {
	if l.modes.Has(ECHOCTL) && isCtl(c) {
		return append(echo, '^', c^0x40)
	}
	return append(echo, c)
}

// width is how many columns the echo of the last character took.
func (l *Discipline) width(char []byte) int {
	if len(char) == 1 && isCtl(char[0]) && l.modes.Has(ECHOCTL) {
		return 2
	}
	return 1
}

// lastChar is the length of the last character of the line (a whole
// UTF-8 sequence with IUTF8).
func (l *Discipline) lastChar() int {
	n := len(l.line)
	if n == 0 {
		return 0
	}
	if !l.modes.Has(IUTF8) && !l.utf8Text {
		return 1
	}
	_, size := utf8.DecodeLastRune(l.line)
	return size
}

func (l *Discipline) eraseChar(echo []byte, erase byte, quiet bool) []byte {
	k := l.lastChar()
	if k == 0 {
		return echo
	}
	char := l.line[len(l.line)-k:]
	if l.echoing() {
		switch {
		case l.modes.Has(ECHOE):
			for range l.width(char) {
				echo = append(echo, '\b', ' ', '\b')
			}
		case !quiet:
			echo = l.echoChar(echo, erase)
		}
	}
	l.line = l.line[:len(l.line)-k]
	return echo
}

func (l *Discipline) eraseWord(echo []byte, werase byte) []byte {
	if !l.modes.Has(ECHOE) && l.echoing() && len(l.line) > 0 {
		echo = l.echoChar(echo, werase)
	}
	space := func() bool { c := l.line[len(l.line)-1]; return c == ' ' || c == '\t' }
	for len(l.line) > 0 && space() {
		echo = l.eraseChar(echo, werase, true)
	}
	for len(l.line) > 0 && !space() {
		echo = l.eraseChar(echo, werase, true)
	}
	return echo
}

func (l *Discipline) killLine(echo []byte, kill byte) []byte {
	if l.echoing() {
		if l.modes.Has(ECHOKE) && l.modes.Has(ECHOE) {
			for len(l.line) > 0 {
				echo = l.eraseChar(echo, kill, true)
			}
		} else {
			echo = l.echoChar(echo, kill)
			if l.modes.Has(ECHOK) {
				echo = append(echo, '\n')
			}
		}
	}
	l.line = nil
	return echo
}

func (l *Discipline) enqueue(data []byte, eof bool) {
	if eof {
		l.queue = append(l.queue, chunk{eof: true})
		return
	}
	if len(data) == 0 {
		return
	}
	if l.queued+len(data) > MaxQueued {
		l.overruns += len(data)
		return
	}
	l.queued += len(data)
	// In non-canonical mode bytes join the last chunk; in canonical mode
	// every line is a chunk, so one Read never returns two lines.
	if !l.modes.Has(ICANON) && len(l.queue) > 0 {
		last := &l.queue[len(l.queue)-1]
		if !last.eof && !last.canon {
			last.data = append(last.data, data...)
			return
		}
	}
	l.queue = append(l.queue, chunk{data: append([]byte(nil), data...), canon: l.modes.Has(ICANON)})
}

// Read returns processed input. In canonical mode it returns at most one
// line per call. After the EOF character on an empty line it returns
// (0, io.EOF) once and then keeps working; after Close it returns io.EOF
// for good. After a signal character it returns ErrInterrupted once.
func (l *Discipline) Read(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	idled := false
	for {
		if l.interrupt {
			l.interrupt = false
			return 0, ErrInterrupted
		}
		if len(l.queue) > 0 {
			break
		}
		if l.closed || l.inputDone {
			return 0, io.EOF
		}
		if !l.deadline.IsZero() && !time.Now().Before(l.deadline) {
			return 0, os.ErrDeadlineExceeded
		}
		if !l.waiting {
			l.waiting = true
			// Deferred after the unlock, so it runs first, locked.
			defer func() { l.waiting = false }()
		}
		if f := l.onIdle; f != nil && !idled {
			// The hook may write to the client or change modes: call
			// it unlocked, then look at the queue again.
			idled = true
			l.mu.Unlock()
			f()
			l.mu.Lock()
			continue
		}
		l.cond.Wait()
	}
	h := &l.queue[0]
	if h.eof {
		l.queue = l.queue[1:]
		return 0, io.EOF
	}
	n := copy(p, h.data)
	h.data = h.data[n:]
	l.queued -= n
	if len(h.data) == 0 {
		l.queue = l.queue[1:]
	}
	return n, nil
}

// Drain removes and returns the input not read yet: what is queued and
// the line being edited. A program that stops reading the stream to read
// otherwise (a protocol's own records) takes the keys typed ahead with
// it.
func (l *Discipline) Drain() []byte {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []byte
	for _, c := range l.queue {
		out = append(out, c.data...)
	}
	out = append(out, l.line...)
	l.queue, l.queued, l.line = nil, 0, nil
	return out
}

// SetReadDeadline makes Read return os.ErrDeadlineExceeded, as a
// net.Conn's does, when nothing is queued at t or after it: what
// VMIN = 0 / VTIME, or select(2) with a timeout, give a program that
// must not wait for ever (a file transfer protocol's timeouts). The zero
// time removes the deadline.
func (l *Discipline) SetReadDeadline(t time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.timer != nil {
		l.timer.Stop()
		l.timer = nil
	}
	l.deadline = t
	if !t.IsZero() {
		l.timer = time.AfterFunc(time.Until(t), func() {
			l.mu.Lock()
			l.cond.Broadcast()
			l.mu.Unlock()
		})
	}
	l.cond.Broadcast()
}

// Write sends program output to the client through output processing.
// It blocks while output is stopped (IXON).
func (l *Discipline) Write(p []byte) (int, error) {
	l.mu.Lock()
	for l.stopped && !l.closed {
		l.cond.Wait()
	}
	if l.closed {
		l.mu.Unlock()
		return 0, io.ErrClosedPipe
	}
	discard, m := l.discard, l.modes
	l.mu.Unlock()
	if discard {
		return len(p), nil
	}
	if err := l.emit(m, p); err != nil {
		return 0, err
	}
	return len(p), nil
}

// emit applies output processing and writes to out.
func (l *Discipline) emit(m Modes, p []byte) error {
	l.outMu.Lock()
	defer l.outMu.Unlock()
	return l.emitLocked(m, p)
}

// emitLocked is emit with outMu held. Lock order: outMu before mu.
func (l *Discipline) emitLocked(m Modes, p []byte) error {
	if !m.Has(OPOST) {
		_, err := l.out.Write(p)
		return err
	}
	buf := make([]byte, 0, len(p)+len(p)/8)
	for _, c := range p {
		switch c {
		case '\n':
			if m.Has(ONLCR) {
				buf = append(buf, '\r', '\n')
				l.col = 0
				continue
			}
			if m.Has(ONLRET) {
				l.col = 0
			}
		case '\r':
			if m.Has(ONOCR) && l.col == 0 {
				continue
			}
			if m.Has(OCRNL) {
				c = '\n'
				if m.Has(ONLRET) {
					l.col = 0
				}
			} else {
				l.col = 0
			}
		case '\b':
			if l.col > 0 {
				l.col--
			}
		default:
			if c >= 0x20 && c != 0x7f && (c < 0x80 || c >= 0xc0) {
				l.col++
			}
		}
		buf = append(buf, c)
	}
	_, err := l.out.Write(buf)
	return err
}
