package store

import (
	"context"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/model"
)

// A connection keeps the proxy it came through and the server a proxy's
// tunnel reached.
func TestConnectionProxyIDs(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)
	p, err := s.CreateListener(ctx, model.Listener{Name: "socks", Proto: "socks", Addr: ":1080", Transport: "tcp", Term: "vt100"})
	if err != nil {
		t.Fatal(err)
	}
	tn, err := s.CreateListener(ctx, model.Listener{Name: "telnet", Proto: "telnet", Addr: ":2323", Transport: "tcp", Term: "vt100"})
	if err != nil {
		t.Fatal(err)
	}
	at := time.UnixMilli(time.Now().UnixMilli())
	for _, c := range []Connection{
		{Listener: p.ID, Started: at, Ended: at, Remote: "192.0.2.1:5000", Via: "network", Outcome: "closed", ReachedID: tn.ID},
		{Listener: tn.ID, Started: at, Ended: at, Remote: "192.0.2.1:5000", Via: "proxy", Outcome: "closed", ProxyID: p.ID},
		{Listener: tn.ID, Started: at, Ended: at, Remote: "192.0.2.2:5001", Via: "network", Outcome: "closed"},
	} {
		if err := s.AddConnection(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Connections(ctx, p.ID, 10)
	if err != nil || len(got) != 1 || got[0].ReachedID != tn.ID || got[0].ProxyID != 0 {
		t.Fatalf("proxy's: %+v, %v", got, err)
	}
	got, err = s.Connections(ctx, tn.ID, 10)
	if err != nil || len(got) != 2 {
		t.Fatalf("telnet's: %+v, %v", got, err)
	}
	// Newest first.
	if got[0].ProxyID != 0 || got[1].ProxyID != p.ID || got[1].Via != "proxy" || got[1].ReachedID != 0 {
		t.Errorf("telnet's: %+v", got)
	}
}
