package kermit

import (
	"errors"
	"fmt"
	"strconv"
	"time"
)

// Sink stores the files received.
type Sink interface {
	// Create is called for each file header with the name the other
	// Kermit sent. It refuses the file with an error, or returns the
	// name the file will be stored under.
	Create(name string) (string, error)
	// Room is the largest file that may still be stored.
	Room() int64
	// Store saves a file received whole; mod is its modification time,
	// zero when the other Kermit did not send one.
	Store(name string, data []byte, mod time.Time) error
}

// receiver is the receiving side's state (manual, 5.2 and chapter 8,
// states R, RF, RDATA).
type receiver struct {
	*link
	seq     int    // the packet expected
	lastAck []byte // the last ACK sent, for a repeated packet
	tries   int
}

// Receive receives files from the other Kermit, which must be sending.
func Receive(p Port, cfg Config, sink Sink) Result {
	r := &receiver{link: newLink(p, &cfg)}
	var res Result
	res.Err = r.run(sink, &res)
	r.finish(r.seq, res.Err)
	r.logEnd("receive", res)
	return res
}

// incoming is the file being received.
type incoming struct {
	name    string // as sent
	path    string // as stored
	data    []byte
	mod     time.Time
	err     error // refused or stopped: discarded at Z
	started bool
}

func (r *receiver) run(sink Sink, res *Result) error {
	p, err := r.next(1)
	if err != nil {
		return err
	}
	if p.typ != 'S' {
		return fmt.Errorf("%w: expected a Send-Init, got a %q packet", ErrProtocol, p.typ)
	}
	them := parseInit(p.data)
	me := reply(r.cfg, them)
	if err := r.ack(me.encode(), 1); err != nil {
		return err
	}
	r.agree(negotiate(me, them))
	r.log.Info("Started a Kermit transfer", "direction", "receive",
		"block_check", r.a.check, "long_packets", r.a.long, "attributes", r.a.attrs,
		"8bit_prefix", r.a.recv.qbin != 0, "repeat", r.a.recv.rept != 0)
	var cur *incoming
	end := func(f *incoming, err error) {
		res.Files = append(res.Files, File{Name: f.name, Size: int64(len(f.data)), Err: err})
	}
	for {
		p, err := r.next(r.a.check)
		if err != nil {
			if cur != nil {
				end(cur, err)
			}
			return err
		}
		switch p.typ {
		case 'F':
			if cur != nil {
				return fmt.Errorf("%w: a file header inside a file", ErrProtocol)
			}
			name, err := r.a.recv.decode(nil, p.data)
			if err != nil {
				return fmt.Errorf("%w: %v", ErrProtocol, err)
			}
			path, err := sink.Create(string(name))
			if err != nil {
				return err
			}
			cur = &incoming{name: string(name), path: path}
			err = r.ack(nil, r.a.check)
		case 'A':
			if cur == nil || cur.started {
				return fmt.Errorf("%w: attributes outside a file header", ErrProtocol)
			}
			size, mod := parseAttributes(p.data)
			cur.mod = mod
			if size > sink.Room() {
				// Refused for its length (manual, attribute "1").
				cur.err = fmt.Errorf("%d bytes: %w", size, errNoRoom)
				err = r.ack([]byte("N1"), r.a.check)
			} else {
				err = r.ack(nil, r.a.check)
			}
		case 'D':
			if cur == nil {
				return fmt.Errorf("%w: data outside a file", ErrProtocol)
			}
			cur.started = true
			if cur.err == nil {
				cur.data, err = r.a.recv.decode(cur.data, p.data)
				if err != nil {
					return fmt.Errorf("%w: %v", ErrProtocol, err)
				}
				if int64(len(cur.data)) > sink.Room() {
					cur.err = errNoRoom
					cur.data = nil
				}
			}
			if cur.err != nil {
				err = r.ack([]byte("X"), r.a.check) // stop sending this file
			} else {
				err = r.ack(nil, r.a.check)
			}
		case 'Z':
			if cur == nil {
				return fmt.Errorf("%w: end of file outside a file", ErrProtocol)
			}
			f := cur
			cur = nil
			if f.err == nil && string(p.data) == "D" {
				f.err = errDiscarded
			}
			if f.err == nil {
				if serr := sink.Store(f.path, f.data, f.mod); serr != nil {
					end(f, serr)
					return serr
				}
				r.log.Info("Received a file with Kermit", "name", f.name, "path", f.path, "size", len(f.data))
			} else {
				r.log.Info("Kermit skipped a file", "name", f.name, "reason", f.err)
			}
			end(f, f.err)
			err = r.ack(nil, r.a.check)
		case 'B':
			if cur != nil {
				return fmt.Errorf("%w: end of transfer inside a file", ErrProtocol)
			}
			return r.ack(nil, r.a.check)
		default:
			return fmt.Errorf("%w: unexpected %q packet", ErrProtocol, p.typ)
		}
		if err != nil {
			return err
		}
	}
}

var (
	errNoRoom    = errors.New("no room for the file (quota)")
	errDiscarded = errors.New("discarded by the other Kermit")
)

// next waits for the packet expected: a timeout or a damaged packet
// sends a NAK for it; the previous packet again (its ACK was lost) gets
// the same ACK again; an E packet ends the transfer.
func (r *receiver) next(check int) (packet, error) {
	for {
		if r.tries > r.cfg.retries() {
			return packet{}, ErrTimeout
		}
		p, err := r.read(time.Now().Add(r.wait), check)
		switch {
		case errors.Is(err, errTimeout), errors.Is(err, errBadPacket):
			r.tries++
			r.log.Debug("Kermit sent a NAK", "seq", r.seq, "try", r.tries, "reason", err)
			if err := r.send(r.seq, 'N', nil, check); err != nil {
				return packet{}, err
			}
			continue
		case err != nil:
			return packet{}, err
		}
		switch {
		case p.typ == 'E':
			return packet{}, &RemoteError{Msg: r.remoteMsg(p.data)}
		case p.seq == r.seq:
			r.tries = 0
			return p, nil
		case r.lastAck != nil && p.seq == (r.seq+63)%64:
			r.tries++
			if _, err := r.port.Write(r.lastAck); err != nil {
				return packet{}, err
			}
		default:
			r.tries++
			if err := r.send(r.seq, 'N', nil, check); err != nil {
				return packet{}, err
			}
		}
	}
}

// ack acknowledges the packet expected and moves to the next.
func (r *receiver) ack(data []byte, check int) error {
	if err := r.send(r.seq, 'Y', data, check); err != nil {
		return err
	}
	r.lastAck = append(r.lastAck[:0], r.out...)
	r.seq = (r.seq + 1) % 64
	return nil
}

// parseAttributes reads the length ("1", or "!" in K) and the date ("#")
// of an A packet; size is -1 when not given.
func parseAttributes(d []byte) (size int64, mod time.Time) {
	size = -1
	kb := int64(-1)
	for i := 0; i+1 < len(d); {
		tag, n := d[i], unchar(d[i+1])
		i += 2
		if n < 0 || i+n > len(d) {
			break
		}
		v := string(d[i : i+n])
		i += n
		switch tag {
		case '1':
			if x, err := strconv.ParseInt(v, 10, 64); err == nil && x >= 0 {
				size = x
			}
		case '!':
			if x, err := strconv.ParseInt(v, 10, 64); err == nil && x >= 0 {
				kb = x
			}
		case '#':
			for _, layout := range []string{"20060102 15:04:05", "060102 15:04:05", "20060102 15:04", "20060102"} {
				if t, err := time.ParseInLocation(layout, v, time.Local); err == nil {
					mod = t
					break
				}
			}
		}
	}
	if size < 0 && kb >= 0 {
		size = kb * 1024 // an upper bound is enough to refuse early
		if size > 0 {
			size -= 1023
		}
	}
	return size, mod
}
