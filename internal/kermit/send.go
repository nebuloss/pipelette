package kermit

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"time"
)

// Source is a file to send.
type Source struct {
	Name    string // the name sent in the F packet
	Size    int64
	ModTime time.Time
	// ReadAt reads the content, as io.ReaderAt does.
	ReadAt func(p []byte, off int64) (int, error)
}

// sender is the sending side's state (manual, 5.1 and the state table
// of chapter 8, states S, SF, SA, SD, SZ, SB).
type sender struct {
	*link
	seq int
}

// Send sends files to the other Kermit, which must be receiving.
func Send(p Port, cfg Config, files []Source) Result {
	s := &sender{link: newLink(p, &cfg)}
	var res Result
	res.Err = s.run(files, &res)
	s.finish(s.seq, res.Err)
	s.logEnd("send", res)
	return res
}

func (s *sender) run(files []Source, res *Result) error {
	for end := time.Now().Add(s.cfg.Delay); time.Now().Before(end); {
		if f := s.cfg.Interrupted; f != nil && f() {
			return ErrInterrupted
		}
		time.Sleep(min(50*time.Millisecond, time.Until(end)))
	}
	me := ours(s.cfg)
	ack, err := s.exchange('S', me.encode(), 1)
	if err != nil {
		return err
	}
	them := parseInit(ack.data)
	s.agree(negotiate(me, them))
	s.log.Info("Started a Kermit transfer", "direction", "send", "files", len(files),
		"block_check", s.a.check, "long_packets", s.a.long, "attributes", s.a.attrs,
		"packet_data", s.a.dataRoom(), "8bit_prefix", s.a.send.qbin != 0, "repeat", s.a.send.rept != 0)
	for _, f := range files {
		r := File{Name: f.Name}
		stop, err := s.file(f, &r)
		if err != nil {
			r.Err = err
			res.Files = append(res.Files, r)
			return err
		}
		res.Files = append(res.Files, r)
		if r.Err == nil {
			s.log.Info("Sent a file with Kermit", "name", f.Name, "size", r.Size)
		} else {
			s.log.Info("Kermit skipped a file", "name", f.Name, "reason", r.Err)
		}
		if stop {
			break
		}
	}
	_, err = s.exchange('B', nil, s.a.check)
	return err
}

var (
	errRefused     = errors.New("refused by the other Kermit")
	errFileStopped = errors.New("stopped by the other Kermit")
)

// file sends one file: F, A, D..., Z. stop is true when the receiver
// asked to stop the whole batch.
func (s *sender) file(f Source, r *File) (stop bool, err error) {
	name, _ := s.a.send.encode(nil, []byte(f.Name), s.a.dataRoom())
	if _, err := s.exchange('F', name, s.a.check); err != nil {
		return false, err
	}
	if s.a.attrs {
		ack, err := s.exchange('A', attributes(f), s.a.check)
		if err != nil {
			return false, err
		}
		if len(ack.data) > 0 && ack.data[0] == 'N' {
			r.Err = errRefused
			_, err := s.exchange('Z', []byte("D"), s.a.check)
			return false, err
		}
	}
	buf := make([]byte, 0, 64<<10)
	var off int64
	eof := false
	room := s.a.dataRoom()
	var data []byte
	for {
		if !eof && len(buf) < 8<<10 {
			at := len(buf)
			buf = buf[:cap(buf)]
			n, rerr := f.ReadAt(buf[at:], off)
			buf = buf[:at+n]
			off += int64(n)
			switch {
			case rerr == io.EOF || (rerr == nil && n == 0):
				eof = true
			case rerr != nil:
				return false, fmt.Errorf("%s: %w", f.Name, rerr)
			}
		}
		if len(buf) == 0 {
			break
		}
		var used int
		data, used = s.a.send.encode(data[:0], buf, room)
		if used == 0 {
			return false, fmt.Errorf("%w: packets too short to carry data", ErrProtocol)
		}
		ack, err := s.exchange('D', data, s.a.check)
		if err != nil {
			return false, err
		}
		r.Size += int64(used)
		buf = append(buf[:0], buf[used:]...)
		if len(ack.data) > 0 && (ack.data[0] == 'X' || ack.data[0] == 'Z') {
			r.Err = errFileStopped
			_, err := s.exchange('Z', []byte("D"), s.a.check)
			return ack.data[0] == 'Z', err
		}
	}
	_, err = s.exchange('Z', nil, s.a.check)
	return false, err
}

// attributes makes the A packet's data (not prefix-encoded): type binary
// ("B8"), length in bytes and in K, modification date.
func attributes(f Source) []byte {
	var d []byte
	add := func(tag byte, v string) {
		d = append(d, tag, tochar(len(v)))
		d = append(d, v...)
	}
	add('"', "B8")
	add('1', strconv.FormatInt(f.Size, 10))
	add('!', strconv.FormatInt((f.Size+1023)/1024, 10))
	if !f.ModTime.IsZero() {
		add('#', f.ModTime.Local().Format("20060102 15:04:05"))
	}
	return d
}

// exchange sends a packet and waits for its acknowledgement, sending it
// again on a NAK, a damaged answer or a timeout. A NAK for the next
// packet is an ACK for this one (manual, 6.2), except for the S packet,
// whose ACK carries the other side's parameters.
func (s *sender) exchange(typ byte, data []byte, check int) (packet, error) {
	seq := s.seq
	for try := 0; ; try++ {
		if try > s.cfg.retries() {
			return packet{}, ErrTimeout
		}
		if try > 0 {
			s.log.Debug("Kermit sent a packet again", "type", string(typ), "seq", seq, "try", try)
		}
		if err := s.send(seq, typ, data, check); err != nil {
			return packet{}, err
		}
		deadline := time.Now().Add(s.wait)
	wait:
		for {
			p, err := s.read(deadline, check)
			switch {
			case errors.Is(err, errTimeout), errors.Is(err, errBadPacket):
				break wait
			case err != nil:
				return packet{}, err
			}
			switch p.typ {
			case 'Y':
				if p.seq == seq {
					s.seq = (seq + 1) % 64
					return p, nil
				}
				// An old ACK: keep waiting.
			case 'N':
				if typ != 'S' && p.seq == (seq+1)%64 {
					s.seq = (seq + 1) % 64
					return packet{seq: seq, typ: 'Y'}, nil
				}
				break wait
			case 'E':
				return packet{}, &RemoteError{Msg: s.remoteMsg(p.data)}
			default:
				if typ == 'S' {
					// The other side is not receiving (it sends too, or
					// is a server): say so.
					return packet{}, fmt.Errorf("%w: got a %q packet instead of an ACK", ErrProtocol, p.typ)
				}
			}
		}
	}
}

// remoteMsg decodes an E packet's message.
func (l *link) remoteMsg(d []byte) string {
	if m, err := l.a.recv.decode(nil, d); err == nil {
		return string(m)
	}
	return string(d)
}

// logEnd logs how a transfer ended.
func (l *link) logEnd(dir string, res Result) {
	var re *RemoteError
	switch {
	case res.Err == nil:
		l.log.Info("Finished a Kermit transfer", "direction", dir, "files", res.OK(), "bytes", res.Bytes())
	case errors.Is(res.Err, ErrTimeout):
		l.log.Info("A Kermit transfer timed out", "direction", dir, "files", res.OK())
	case errors.Is(res.Err, ErrCancelled), errors.Is(res.Err, ErrInterrupted):
		l.log.Info("A Kermit transfer was cancelled", "direction", dir, "reason", res.Err, "files", res.OK())
	case errors.As(res.Err, &re):
		l.log.Info("The other Kermit reported an error", "direction", dir, "msg", re.Msg, "files", res.OK())
	default:
		l.log.Info("A Kermit transfer failed", "direction", dir, "err", res.Err, "files", res.OK())
	}
}
