package logring

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestTee(t *testing.T) {
	var out bytes.Buffer
	r := New(4)
	log := slog.New(Tee(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelInfo}), r))
	l := log.With("listener", "a")
	l.Debug("negotiated", "option", "naws")
	l.Info("login", "user", "zoe")
	log.With("listener", "b").Warn("refused")
	log.WithGroup("g").Info("grouped", "k", 1)
	if strings.Contains(out.String(), "negotiated") || !strings.Contains(out.String(), "login") {
		t.Errorf("out: %q", out.String())
	}
	all := r.Records(Filter{Min: slog.LevelDebug})
	if len(all) != 4 || all[0].Msg != "grouped" || all[0].Attrs["g.k"] != "1" || all[3].Msg != "negotiated" {
		t.Errorf("ring kept %+v", all)
	}
	a := r.Records(Filter{Min: slog.LevelDebug, Attr: "listener", Value: "a"})
	if len(a) != 2 || a[0].Attrs["user"] != "zoe" {
		t.Errorf("listener a: %+v", a)
	}
	if w := r.Records(Filter{Min: slog.LevelWarn}); len(w) != 1 || w[0].Msg != "refused" {
		t.Errorf("warn: %+v", w)
	}
	if n := r.Records(Filter{After: all[1].Seq}); len(n) != 1 || n[0].Msg != "grouped" {
		t.Errorf("after: %+v", n)
	}
	// Full, it keeps the newest.
	log.Info("fifth")
	if all := r.Records(Filter{Min: slog.LevelDebug}); len(all) != 4 || all[0].Msg != "fifth" || all[3].Msg != "login" {
		t.Errorf("full: %+v", all)
	}
}

// Restore puts the last run's records first and numbers this run's after
// them; the sink is told every new record.
func TestRestoreAndSink(t *testing.T) {
	r := New(4)
	l := slog.New(Tee(slog.DiscardHandler, r))
	l.Info("early")
	old := []Record{{Seq: 10, Msg: "a"}, {Seq: 11, Msg: "b"}, {Seq: 12, Msg: "c"}}
	cur := r.Restore(old)
	if len(cur) != 1 || cur[0].Seq != 13 || cur[0].Msg != "early" {
		t.Fatalf("renumbered %+v", cur)
	}
	var got []Record
	r.SetSink(func(rec Record) { got = append(got, rec) })
	l.Info("late")
	if len(got) != 1 || got[0].Seq != 14 {
		t.Fatalf("sink %+v", got)
	}
	all := r.Records(Filter{Min: slog.LevelDebug})
	var msgs []string
	for _, rec := range all {
		msgs = append(msgs, rec.Msg)
	}
	// Four kept, newest first: the oldest one restored is gone.
	if strings.Join(msgs, ",") != "late,early,c,b" {
		t.Errorf("records %v", msgs)
	}
	if after := r.Records(Filter{Min: slog.LevelDebug, After: 12}); len(after) != 2 {
		t.Errorf("after 12: %+v", after)
	}
}
