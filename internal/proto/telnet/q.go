package telnet

// The Q method of RFC 1143 (section 7), which makes negotiation loops
// impossible whatever the client sends. Each option has, for each side,
// a state NO / YES / WANTNO / WANTYES and a queue bit (EMPTY / OPPOSITE)
// meaningful in the WANT states. An option is enabled exactly when its
// state is YES.

// QState is the state of one side of an option.
type QState uint8

const (
	QNo QState = iota
	QYes
	QWantNo
	QWantYes
)

func (s QState) String() string {
	return [...]string{"no", "yes", "wantno", "wantyes"}[s]
}

// qside is one side of one option: state and queue bit (true means
// OPPOSITE).
type qside struct {
	state QState
	queue bool
}

// reply is what the state machine asks to send: nothing, the positive
// verb of the side (DO for him, WILL for us) or the negative one.
type reply int8

const (
	sendNone reply = iota
	sendYes
	sendNo
)

// recvYes handles WILL (side him) or DO (side us). agree says whether we
// accept the option being enabled.
func (q *qside) recvYes(agree bool) (reply, string) {
	switch q.state {
	case QNo:
		if agree {
			q.state = QYes
			return sendYes, ""
		}
		return sendNo, ""
	case QYes:
		return sendNone, ""
	case QWantNo:
		if !q.queue {
			q.state = QNo
			return sendNone, "DONT answered by WILL"
		}
		// RFC 1143: "debatable"; do not answer a noncompliant peer,
		// and empty the queue.
		q.state, q.queue = QYes, false
		return sendNone, "DONT answered by WILL"
	default: // QWantYes
		if !q.queue {
			q.state = QYes
			return sendNone, ""
		}
		q.state, q.queue = QWantNo, false
		return sendNo, ""
	}
}

// recvNo handles WONT (side him) or DONT (side us).
func (q *qside) recvNo() (reply, string) {
	switch q.state {
	case QNo:
		return sendNone, ""
	case QYes:
		q.state = QNo
		return sendNo, ""
	case QWantNo:
		if !q.queue {
			q.state = QNo
			return sendNone, ""
		}
		q.state, q.queue = QWantYes, false
		return sendYes, ""
	default: // QWantYes
		// With or without a queued request: refused into NO, nothing
		// to send (RFC 1143 notes * and **).
		q.state, q.queue = QNo, false
		return sendNone, ""
	}
}

// askYes is our decision to enable the option.
func (q *qside) askYes() (reply, string) {
	switch q.state {
	case QNo:
		q.state = QWantYes
		return sendYes, ""
	case QYes:
		return sendNone, "already enabled"
	case QWantNo:
		if !q.queue {
			q.queue = true
			return sendNone, ""
		}
		return sendNone, "already queued an enable request"
	default: // QWantYes
		if q.queue {
			q.queue = false
			return sendNone, ""
		}
		return sendNone, "already negotiating for enable"
	}
}

// askNo is our decision to disable the option.
func (q *qside) askNo() (reply, string) {
	switch q.state {
	case QNo:
		return sendNone, "already disabled"
	case QYes:
		q.state = QWantNo
		return sendNo, ""
	case QWantNo:
		if q.queue {
			q.queue = false
			return sendNone, ""
		}
		return sendNone, "already negotiating for disable"
	default: // QWantYes
		if !q.queue {
			q.queue = true
			return sendNone, ""
		}
		return sendNone, "already queued a disable request"
	}
}
