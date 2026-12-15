// Package logring keeps pipelette's latest log records in memory, for the
// admin UI's Logs pages: a slog handler that records every record, debug
// included, beside the handler that writes the log out at its own level.
package logring

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
)

// Record is one log record as the API shows it.
type Record struct {
	Seq   uint64            `json:"seq"`
	Time  time.Time         `json:"time"`
	Level string            `json:"level"`
	Msg   string            `json:"msg"`
	Attrs map[string]string `json:"attrs,omitempty"`
}

// Ring holds the latest records.
type Ring struct {
	mu   sync.Mutex
	buf  []Record
	next int
	full bool
	seq  uint64
	sink func(Record) // SetSink: told every new record
}

// SetSink has f told every record added from now on, with its sequence
// number: the state database keeps them across restarts. f must not block.
func (r *Ring) SetSink(f func(Record)) {
	r.mu.Lock()
	r.sink = f
	r.mu.Unlock()
}

// Restore puts back old records (oldest first, from the last run) before
// those logged since this run started, which are numbered after them. It
// returns the latter, renumbered, for the caller to keep too.
func (r *Ring) Restore(old []Record) []Record {
	r.mu.Lock()
	defer r.mu.Unlock()
	cur := r.ordered()
	var last uint64
	if len(old) > 0 {
		last = old[len(old)-1].Seq
	}
	for i := range cur {
		last++
		cur[i].Seq = last
	}
	all := append(append([]Record(nil), old...), cur...)
	if len(all) > len(r.buf) {
		all = all[len(all)-len(r.buf):]
	}
	clear(r.buf)
	copy(r.buf, all)
	r.next = len(all) % len(r.buf)
	r.full = len(all) == len(r.buf)
	r.seq = last
	return cur
}

// ordered is every record held, oldest first.
func (r *Ring) ordered() []Record {
	if !r.full {
		return append([]Record(nil), r.buf[:r.next]...)
	}
	return append(append([]Record(nil), r.buf[r.next:]...), r.buf[:r.next]...)
}

// New keeps the latest n records.
func New(n int) *Ring { return &Ring{buf: make([]Record, n)} }

func (r *Ring) add(rec Record) {
	r.mu.Lock()
	r.seq++
	rec.Seq = r.seq
	r.buf[r.next] = rec
	r.next = (r.next + 1) % len(r.buf)
	if r.next == 0 {
		r.full = true
	}
	sink := r.sink
	r.mu.Unlock()
	if sink != nil {
		sink(rec)
	}
}

// Filter selects records.
type Filter struct {
	// Min is the lowest level kept.
	Min slog.Level
	// Attr and Value: only records whose attribute Attr is Value.
	Attr, Value string
	// After: only records after this sequence number.
	After uint64
	// Limit bounds the answer to the newest ones; 0 means all.
	Limit int
}

// Records returns the matching records, newest first.
func (r *Ring) Records(f Filter) []Record {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []Record{}
	n := r.next
	if r.full {
		n = len(r.buf)
	}
	for i := 0; i < n; i++ {
		rec := r.buf[(r.next-1-i+len(r.buf))%len(r.buf)]
		if rec.Seq <= f.After {
			break
		}
		var lv slog.Level
		_ = lv.UnmarshalText([]byte(rec.Level))
		if lv < f.Min || (f.Attr != "" && rec.Attrs[f.Attr] != f.Value) {
			continue
		}
		out = append(out, rec)
		if f.Limit > 0 && len(out) >= f.Limit {
			break
		}
	}
	return out
}

// Tee returns a handler that writes through out and records everything,
// debug included, in r.
func Tee(out slog.Handler, r *Ring) slog.Handler { return &tee{out: out, ring: r} }

type tee struct {
	out    slog.Handler
	ring   *Ring
	attrs  []slog.Attr // from WithAttrs, prefixed by their group
	prefix string
}

func (t *tee) Enabled(context.Context, slog.Level) bool { return true }

func (t *tee) Handle(ctx context.Context, rec slog.Record) error {
	attrs := map[string]string{}
	for _, a := range t.attrs {
		flatten(attrs, "", a)
	}
	rec.Attrs(func(a slog.Attr) bool {
		flatten(attrs, t.prefix, a)
		return true
	})
	if len(attrs) == 0 {
		attrs = nil
	}
	t.ring.add(Record{Time: rec.Time, Level: rec.Level.String(), Msg: rec.Message, Attrs: attrs})
	if t.out.Enabled(ctx, rec.Level) {
		return t.out.Handle(ctx, rec)
	}
	return nil
}

func flatten(m map[string]string, prefix string, a slog.Attr) {
	v := a.Value.Resolve()
	if v.Kind() == slog.KindGroup {
		p := prefix
		if a.Key != "" {
			p += a.Key + "."
		}
		for _, g := range v.Group() {
			flatten(m, p, g)
		}
		return
	}
	if a.Key == "" {
		return
	}
	s := v.String()
	if v.Kind() == slog.KindAny {
		s = fmt.Sprint(v.Any())
	}
	m[prefix+a.Key] = s
}

func (t *tee) WithAttrs(as []slog.Attr) slog.Handler {
	n := *t
	n.out = t.out.WithAttrs(as)
	n.attrs = append([]slog.Attr(nil), t.attrs...)
	for _, a := range as {
		if t.prefix != "" {
			a.Key = t.prefix + a.Key
		}
		n.attrs = append(n.attrs, a)
	}
	return &n
}

func (t *tee) WithGroup(name string) slog.Handler {
	if name == "" {
		return t
	}
	n := *t
	n.out = t.out.WithGroup(name)
	n.prefix = strings.TrimPrefix(t.prefix+name+".", ".")
	return &n
}
