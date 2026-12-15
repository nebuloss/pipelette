package ldisc

// Hooks for protocols that carry terminal functions as commands rather
// than as characters (telnet IP, EC, EL, AO, ABORT, SUSP, EOF; RFC 854 and
// RFC 1184). A real telnetd writes the matching special character into
// the pty, so the tty does what typing it would do; Special does the same
// here, and also works when the character is disabled, since the client
// asked for the function, not for a byte.

// Special performs the function of the special character f as if the
// client had typed it:
//
//   - VINTR, VQUIT, VSUSP raise their signal when ISIG is set (flushing
//     unless NOFLSH, echoing the character when it is defined, and making
//     the next Read return ErrInterrupted);
//   - VERASE, VKILL, VEOF edit the line in canonical mode;
//   - otherwise, or when the function does not apply in the current
//     modes, the character assigned to f, if any, is input as data, as
//     telnetd writing it to the pty would do. A disabled character then
//     does nothing.
func (l *Discipline) Special(f CC) {
	if f < 0 || f >= NCC {
		return
	}
	// The echo before a reader sees the input, as in Input.
	l.outMu.Lock()
	l.mu.Lock()
	m := l.modes
	c := m.CC[f]
	var echo []byte
	var sigs []Signal
	// Raw input (SetRawInput): the program editing its own line gets the
	// function as its character, or the usual one when none is set.
	if l.rawInput {
		if c == Disabled {
			c = Sane().CC[f]
		}
		if c != Disabled {
			l.enqueue([]byte{c}, false)
		}
		l.cond.Broadcast()
		l.mu.Unlock()
		l.outMu.Unlock()
		return
	}
	switch {
	case m.Has(ISIG) && (f == VINTR || f == VQUIT || f == VSUSP):
		sig := map[CC]Signal{VINTR: SIGINT, VQUIT: SIGQUIT, VSUSP: SIGTSTP}[f]
		if !m.Has(NOFLSH) {
			l.line = nil
			l.queue = nil
			l.queued = 0
		}
		if c != Disabled && l.echoing() {
			echo = l.echoChar(echo, c)
		}
		l.lnext = false
		l.interrupt = true
		sigs = append(sigs, sig)
	case m.Has(ICANON) && f == VERASE:
		l.lnext = false
		echo = l.eraseChar(echo, c, c == Disabled)
	case m.Has(ICANON) && f == VKILL:
		l.lnext = false
		echo = l.killLine(echo, c)
	case m.Has(ICANON) && f == VEOF:
		l.lnext = false
		if len(l.line) > 0 {
			l.enqueue(l.line, false)
		} else {
			l.enqueue(nil, true)
		}
		l.line = nil
	case c != Disabled:
		echo, sigs = l.input(c, echo, sigs)
	}
	m = l.modes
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

// SetDiscard turns output discarding on or off: the state VDISCARD
// toggles (FLUSHO). Telnet AO uses it to drop a program's output until
// the program waits for input again (RFC 854).
func (l *Discipline) SetDiscard(on bool) {
	l.mu.Lock()
	l.discard = on
	l.mu.Unlock()
}

// Discarding reports whether output is being discarded.
func (l *Discipline) Discarding() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.discard
}

// OnIdle sets a function called, without locks held, each time a Read
// is about to wait because no input is queued: the moment the program
// "waits for input". Telnet sends GA and EOR then (RFC 854, RFC 885),
// and checks whether the program changed modes that must be told to the
// client (LINEMODE, TOGGLE-FLOW-CONTROL). It is called at most once per
// Read. nil removes it.
func (l *Discipline) OnIdle(f func()) {
	l.mu.Lock()
	l.onIdle = f
	l.mu.Unlock()
}

// Waiting reports whether a Read is waiting for input: the program has
// nothing more to say until the client types. Telnet AO only discards
// output of a program that is still producing it.
func (l *Discipline) Waiting() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.waiting
}
