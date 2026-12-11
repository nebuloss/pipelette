package telnet

import "testing"

// The tables of RFC 1143 section 7, row by row.
func TestQMethodTables(t *testing.T) {
	type row struct {
		name      string
		from      qside
		op        string // "yes" (WILL/DO received), "no" (WONT/DONT), "askyes", "askno"
		agree     bool
		want      qside
		send      reply
		wantError bool
	}
	no, yes := qside{state: QNo}, qside{state: QYes}
	wantNo, wantNoOpp := qside{state: QWantNo}, qside{state: QWantNo, queue: true}
	wantYes, wantYesOpp := qside{state: QWantYes}, qside{state: QWantYes, queue: true}
	rows := []row{
		// Upon receipt of WILL.
		{"WILL NO agree", no, "yes", true, yes, sendYes, false},
		{"WILL NO refuse", no, "yes", false, no, sendNo, false},
		{"WILL YES", yes, "yes", true, yes, sendNone, false},
		{"WILL WANTNO EMPTY", wantNo, "yes", true, no, sendNone, true},
		{"WILL WANTNO OPPOSITE", wantNoOpp, "yes", true, yes, sendNone, true},
		{"WILL WANTYES EMPTY", wantYes, "yes", true, yes, sendNone, false},
		{"WILL WANTYES OPPOSITE", wantYesOpp, "yes", true, wantNo, sendNo, false},
		// Upon receipt of WONT.
		{"WONT NO", no, "no", false, no, sendNone, false},
		{"WONT YES", yes, "no", false, no, sendNo, false},
		{"WONT WANTNO EMPTY", wantNo, "no", false, no, sendNone, false},
		{"WONT WANTNO OPPOSITE", wantNoOpp, "no", false, wantYes, sendYes, false},
		{"WONT WANTYES EMPTY", wantYes, "no", false, no, sendNone, false},
		{"WONT WANTYES OPPOSITE", wantYesOpp, "no", false, no, sendNone, false},
		// We decide to ask him to enable.
		{"enable NO", no, "askyes", false, wantYes, sendYes, false},
		{"enable YES", yes, "askyes", false, yes, sendNone, true},
		{"enable WANTNO EMPTY", wantNo, "askyes", false, wantNoOpp, sendNone, false},
		{"enable WANTNO OPPOSITE", wantNoOpp, "askyes", false, wantNoOpp, sendNone, true},
		{"enable WANTYES EMPTY", wantYes, "askyes", false, wantYes, sendNone, true},
		{"enable WANTYES OPPOSITE", wantYesOpp, "askyes", false, wantYes, sendNone, false},
		// We decide to ask him to disable.
		{"disable NO", no, "askno", false, no, sendNone, true},
		{"disable YES", yes, "askno", false, wantNo, sendNo, false},
		{"disable WANTNO EMPTY", wantNo, "askno", false, wantNo, sendNone, true},
		{"disable WANTNO OPPOSITE", wantNoOpp, "askno", false, wantNo, sendNone, false},
		{"disable WANTYES EMPTY", wantYes, "askno", false, wantYesOpp, sendNone, false},
		{"disable WANTYES OPPOSITE", wantYesOpp, "askno", false, wantYesOpp, sendNone, true},
	}
	for _, r := range rows {
		q := r.from
		var send reply
		var err string
		switch r.op {
		case "yes":
			send, err = q.recvYes(r.agree)
		case "no":
			send, err = q.recvNo()
		case "askyes":
			send, err = q.askYes()
		case "askno":
			send, err = q.askNo()
		}
		if q != r.want || send != r.send || (err != "") != r.wantError {
			t.Errorf("%s: got %+v send %d err %q; want %+v send %d error %v", r.name, q, send, err, r.want, r.send, r.wantError)
		}
	}
}

// Two Q-method implementations talking to each other always settle,
// whatever sequence of requests each side makes: the property RFC 1143
// is about. Each side's requests are replayed against a peer, with
// messages in flight, and the number of messages must stay bounded.
func TestQMethodNoLoop(t *testing.T) {
	type msg struct {
		yes bool
		to  int
	}
	for seq := 0; seq < 1<<8; seq++ {
		// a[0] is side A's view of "A performs", a[1] side B's view.
		var views [2]qside
		var queue []msg
		push := func(from int, r reply) {
			if r != sendNone {
				queue = append(queue, msg{yes: r == sendYes, to: 1 - from})
			}
		}
		for i := range 8 {
			// Bit i: which side asks, and the request alternates.
			from := (seq >> i) & 1
			var r reply
			if i%2 == 0 {
				r, _ = views[from].askYes()
			} else {
				r, _ = views[from].askNo()
			}
			push(from, r)
			// Deliver one message in flight, sometimes.
			if i%3 == 2 && len(queue) > 0 {
				m := queue[0]
				queue = queue[1:]
				var r reply
				if m.yes {
					r, _ = views[m.to].recvYes(true)
				} else {
					r, _ = views[m.to].recvNo()
				}
				push(m.to, r)
			}
		}
		for n := 0; len(queue) > 0; n++ {
			if n > 64 {
				t.Fatalf("sequence %08b: negotiation does not end", seq)
			}
			m := queue[0]
			queue = queue[1:]
			var r reply
			if m.yes {
				r, _ = views[m.to].recvYes(true)
			} else {
				r, _ = views[m.to].recvNo()
			}
			push(m.to, r)
		}
		for i, v := range views {
			if v.state == QWantNo || v.state == QWantYes {
				t.Errorf("sequence %08b: side %d left in %v", seq, i, v.state)
			}
		}
		if views[0].state != views[1].state {
			t.Errorf("sequence %08b: sides disagree: %v / %v", seq, views[0].state, views[1].state)
		}
	}
}
