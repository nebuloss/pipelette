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
