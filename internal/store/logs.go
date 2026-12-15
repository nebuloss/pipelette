package store

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/nebuloss/pipelette/internal/logring"
)

// KeepLogs is how many log records the database keeps: as many as the
// in-memory ring.
const KeepLogs = 5000

// AddLogs stores records in one transaction and drops the oldest beyond
// KeepLogs.
func (s *Store) AddLogs(ctx context.Context, recs []logring.Record) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, r := range recs {
		attrs := ""
		if len(r.Attrs) > 0 {
			b, _ := json.Marshal(r.Attrs)
			attrs = string(b)
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO logs (seq, at, level, msg, attrs) VALUES (?, ?, ?, ?, ?)`,
			int64(r.Seq), r.Time.UnixNano(), r.Level, r.Msg, attrs); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM logs WHERE seq <= (SELECT seq FROM logs ORDER BY seq DESC LIMIT 1 OFFSET ?)`, KeepLogs); err != nil {
		return err
	}
	return tx.Commit()
}

// Logs returns the latest stored records, oldest first.
func (s *Store) Logs(ctx context.Context, limit int) ([]logring.Record, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT seq, at, level, msg, attrs FROM (SELECT * FROM logs ORDER BY seq DESC LIMIT ?) ORDER BY seq`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []logring.Record
	for rows.Next() {
		var r logring.Record
		var seq, at int64
		var attrs string
		if err := rows.Scan(&seq, &at, &r.Level, &r.Msg, &attrs); err != nil {
			return nil, err
		}
		r.Seq, r.Time = uint64(seq), time.Unix(0, at)
		if attrs != "" {
			_ = json.Unmarshal([]byte(attrs), &r.Attrs)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// LogWriter stores the records it is given, in batches, from a goroutine
// of its own: logging never waits on the disk. When the disk falls behind
// by more than its queue, records are dropped rather than block. stop
// stores what is queued and ends it.
func (s *Store) LogWriter() (write func(logring.Record), stop func()) {
	q := make(chan logring.Record, 4096)
	done := make(chan struct{})
	go func() {
		defer close(done)
		var batch []logring.Record
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		flush := func() {
			if len(batch) > 0 {
				// An error is not logged: that would be a record about
				// storing records. The in-memory ring still has them.
				_ = s.AddLogs(context.Background(), batch)
				batch = batch[:0]
			}
		}
		for {
			select {
			case r, ok := <-q:
				if !ok {
					flush()
					return
				}
				batch = append(batch, r)
				if len(batch) >= 500 {
					flush()
				}
			case <-tick.C:
				flush()
			}
		}
	}()
	var mu sync.Mutex
	closed := false
	write = func(r logring.Record) {
		mu.Lock()
		defer mu.Unlock()
		if closed {
			return
		}
		select {
		case q <- r:
		default:
		}
	}
	stop = func() {
		mu.Lock()
		if closed {
			mu.Unlock()
			return
		}
		closed = true
		close(q)
		mu.Unlock()
		<-done
	}
	return write, stop
}
