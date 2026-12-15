package store

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/logring"
)

// Records written through the writer come back after a reopen, oldest
// first, with their fields; the oldest beyond KeepLogs are dropped.
func TestLogsKeptAcrossReopen(t *testing.T) {
	ctx := context.Background()
	s, file := open(t)
	write, stop := s.LogWriter()
	at := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	for i := 1; i <= 3; i++ {
		write(logring.Record{Seq: uint64(i), Time: at, Level: "INFO", Msg: fmt.Sprint("m", i), Attrs: map[string]string{"listener": "t"}})
	}
	stop()
	s.Close()
	s2, _, err := Open(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	got, err := s2.Logs(ctx, 10)
	if err != nil || len(got) != 3 || got[0].Msg != "m1" || got[2].Seq != 3 || got[1].Attrs["listener"] != "t" || !got[0].Time.Equal(at) {
		t.Fatalf("after reopen: %+v %v", got, err)
	}
	var many []logring.Record
	for i := 4; i <= KeepLogs+10; i++ {
		many = append(many, logring.Record{Seq: uint64(i), Time: at, Level: "DEBUG", Msg: "x"})
	}
	if err := s2.AddLogs(ctx, many); err != nil {
		t.Fatal(err)
	}
	all, _ := s2.Logs(ctx, KeepLogs+100)
	if len(all) != KeepLogs || all[0].Seq != 11 {
		t.Errorf("kept %d, first %d", len(all), all[0].Seq)
	}
}
