// Package tunnel is what the proxy protocols (SOCKS, HTTP CONNECT) share:
// the bytes copied both ways between the client and the pipelette server
// it asked for, which the server reaches inside the process.
package tunnel

import (
	"context"
	"io"
	"net"
	"sync"
)

// Pipe copies client to target and back until either side ends or ctx
// is done, then closes target. early are bytes the client sent after its
// request, already read; they go to target first.
func Pipe(ctx context.Context, client net.Conn, early []byte, target net.Conn) {
	defer target.Close()
	stop := context.AfterFunc(ctx, func() { client.Close(); target.Close() })
	defer stop()
	var once sync.Once
	end := func() {
		once.Do(func() {
			// Either side ending ends the tunnel: unblock the other copy.
			client.Close()
			target.Close()
		})
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		if len(early) > 0 {
			if _, err := target.Write(early); err != nil {
				end()
				return
			}
		}
		io.Copy(target, client)
		end()
	}()
	io.Copy(client, target)
	end()
	wg.Wait()
}
