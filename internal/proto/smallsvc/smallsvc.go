// Package smallsvc implements the "small services" of the early Internet,
// over TCP. They need no session or backend, and are handy terminal
// tests: echo checks byte transparency, chargen stresses wrapping and
// scrolling.
//
//	RFC 862  Echo Protocol
//	RFC 863  Discard Protocol
//	RFC 864  Character Generator Protocol
//	RFC 867  Daytime Protocol
//	RFC 868  Time Protocol
package smallsvc

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"time"

	"github.com/nebuloss/pipelette/internal/pattern"
	"github.com/nebuloss/pipelette/internal/plugin"
)

func init() {
	reg := func(name, title string, port int, summary string, spec plugin.Spec, h func(ctx context.Context, c net.Conn) error) {
		plugin.Protocols.Register(plugin.Info{
			Name: name, Summary: summary, Specs: []plugin.Spec{spec}, Maturity: plugin.Stable,
			Server: &plugin.ServerMeta{Title: title, Group: plugin.ServeService, Port: port},
		}, func(opts json.RawMessage, env plugin.Env) (plugin.Handler, error) {
			if err := plugin.DecodeOptions(opts, &struct{}{}); err != nil {
				return nil, err
			}
			return plugin.HandlerFunc(h), nil
		})
	}
	reg("echo", "Echo", 7007, "sends back everything received", plugin.Spec{ID: "RFC 862", Title: "Echo Protocol"}, Echo)
	reg("discard", "Discard", 9009, "throws away everything received", plugin.Spec{ID: "RFC 863", Title: "Discard Protocol"}, Discard)
	reg("chargen", "Character generator", 1919, "endless lines of rotating printable characters", plugin.Spec{ID: "RFC 864", Title: "Character Generator Protocol"}, Chargen)
	reg("daytime", "Daytime", 1313, "the date and time as text, then close", plugin.Spec{ID: "RFC 867", Title: "Daytime Protocol"}, Daytime)
	reg("time", "Time", 3737, "seconds since 1900 as 32 bits, then close", plugin.Spec{ID: "RFC 868", Title: "Time Protocol"}, Time)
}

// Echo returns data until the client closes (RFC 862).
func Echo(_ context.Context, c net.Conn) error {
	_, err := io.Copy(c, c)
	return err
}

// Discard reads and drops (RFC 863).
func Discard(_ context.Context, c net.Conn) error {
	_, err := io.Copy(io.Discard, c)
	return err
}

// Chargen sends the RFC 864 pattern until the client closes; what the
// client sends is read and ignored.
func Chargen(_ context.Context, c net.Conn) error {
	go io.Copy(io.Discard, c)
	// 95 lines make a full cycle of the pattern.
	buf := make([]byte, 0, 95*(pattern.ChargenWidth+2))
	for i := 0; i < 95; i++ {
		buf = pattern.ChargenLine(buf, i)
	}
	for {
		if _, err := c.Write(buf); err != nil {
			return nil
		}
	}
}

// DaytimeFormat is the syntax RFC 867 suggests ("Weekday, Month Day,
// Year Time-Zone").
const DaytimeFormat = "Monday, January 2, 2006 15:04:05-MST"

// Daytime sends the date and time and closes (RFC 867).
func Daytime(_ context.Context, c net.Conn) error {
	_, err := io.WriteString(c, time.Now().Format(DaytimeFormat)+"\r\n")
	return err
}

// epoch1900 is the RFC 868 epoch offset: seconds from 1900-01-01 to
// 1970-01-01.
const epoch1900 = 2208988800

// TimeValue is the RFC 868 value for t. It wraps in 2036, as the RFC's
// 32-bit field does.
func TimeValue(t time.Time) uint32 { return uint32(t.Unix() + epoch1900) }

// Time sends the 32-bit time and closes (RFC 868).
func Time(_ context.Context, c net.Conn) error {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], TimeValue(time.Now()))
	_, err := c.Write(b[:])
	return err
}
