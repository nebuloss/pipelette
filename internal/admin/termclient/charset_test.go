package termclient_test

import (
	"context"
	"net"
	"sync/atomic"
	"testing"

	"github.com/nebuloss/pipelette/internal/admin/termclient"
	"github.com/nebuloss/pipelette/internal/auth"
	"github.com/nebuloss/pipelette/internal/charset"
	"github.com/nebuloss/pipelette/internal/model"
	"github.com/nebuloss/pipelette/internal/plugintest"
)

// The browser is UTF-8 whatever the server sends: the terminal follows
// the session's character set (auth.SignedInAddr.OnCharset) and
// translates both ways, on every protocol it drives.
func TestCharsetFollowed(t *testing.T) {
	for _, proto := range matrixProtos {
		t.Run(proto, func(t *testing.T) {
			t.Parallel()
			l := model.Listener{Name: proto, Proto: proto, Addr: "127.0.0.1:0", Backend: "shell", Charset: "iso-8859-15"}
			if proto == "telnet" {
				l.Options = []byte(`{"negotiation_timeout_ms":100}`)
			}
			if proto == "hpvt" {
				l.Term = "hp2392"
			}
			srv := plugintest.NewServer(t, t.TempDir())
			plugintest.SetUsers(t, srv, l.Name, proto, plugintest.Users(t))
			if _, err := srv.Open(l); err != nil {
				t.Fatal(err)
			}
			var cs atomic.Pointer[charset.Set]
			remote := &auth.SignedInAddr{Addr: &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 50001}, Term: termclient.TermType,
				Terminal: "charset", OnCharset: func(s *charset.Set) { cs.Store(s) }}
			conn, err := srv.Connect(l.Name, remote)
			if err != nil {
				t.Fatal(err)
			}
			b := &browser{t: t, in: make(chan []byte, 64), resize: make(chan termclient.Size, 4), done: make(chan error, 1)}
			ctx, cancel := context.WithCancel(context.Background())
			t.Cleanup(cancel)
			go func() {
				b.done <- termclient.Run(ctx, proto, conn, termclient.Term{
					Input: b.in, Resize: b.resize, Output: b.output, Size: termclient.Size{Cols: 80, Rows: 24},
					TermType: termclient.TermType, Charset: cs.Load,
				})
			}()
			signIn(b, proto)
			b.expect(user(proto) + "@pipelette:/$ ")
			b.send("echo œuvre 25 €\r")
			b.expect("œuvre 25 €")
			b.send("info\r")
			b.expect("ISO-8859-15 (Latin-9, Western Europe with the euro)")
			if got := cs.Load(); got == nil || got.ID != "iso-8859-15" {
				t.Errorf("followed %v", got)
			}
		})
	}
}
