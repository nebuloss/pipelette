package server_test

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/plugintest"
)

// lateServing is told when a test-late-reach connection is being served.
var lateServing = make(chan struct{}, 1)

// test-late-reach is a proxy that asks for its tunnel only once its
// listener is stopping, as a SOCKS client whose CONNECT arrives then.
func init() {
	plugin.Protocols.Register(plugin.Info{Name: "test-late-reach", Summary: "test: reaches as its listener stops",
		Reference: "server_test", Maturity: plugin.Experimental,
		Server: &plugin.ServerMeta{Title: "Late reach", Group: plugin.ServeProxy, Port: 1080, Proxy: &plugin.ProxyMeta{ClientType: "SOCKS 5"}}},
		func(_ json.RawMessage, env plugin.Env) (plugin.Handler, error) {
			return plugin.HandlerFunc(func(ctx context.Context, c net.Conn) error {
				lateServing <- struct{}{}
				<-ctx.Done()
				if t, _, err := env.Reach(1, c.LocalAddr(), c.RemoteAddr()); err == nil {
					t.Close()
				}
				return nil
			}), nil
		})
}

// Replacing a listener waits for its connections; one that calls into
// the server as it ends (Reach) must not find it locked by the replace.
func TestReplaceWhileAConnectionReaches(t *testing.T) {
	srv := plugintest.NewServer(t, t.TempDir())
	l := model.Listener{Name: "p", Proto: "test-late-reach", Addr: "127.0.0.1:0"}
	a, err := srv.Open(l)
	if err != nil {
		t.Fatal(err)
	}
	c, err := net.Dial("tcp", a.String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	select {
	case <-lateServing:
	case <-time.After(5 * time.Second):
		t.Fatal("connection not served")
	}
	done := make(chan error, 1)
	go func() {
		_, err := srv.Open(l)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		panic("Open deadlocked with a connection calling Reach as it ends")
	}
	if _, ok := srv.Addr("p"); !ok {
		t.Error("not running after the replace")
	}
}
