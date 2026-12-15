// Package tcp is the plain TCP transport (RFC 9293).
package tcp

import (
	"context"
	_ "embed"
	"encoding/json"
	"net"
	"time"

	"github.com/nebuloss/pipelette/internal/plugin"
)

// Options are the listener's "transport_options".
type Options struct {
	// KeepAlive is the TCP keep-alive period in seconds; 0 keeps Go's
	// default (15 s), a negative value turns keep-alives off.
	KeepAlive int `json:"keepalive,omitempty"`
}

// optionsJSON describes the options for the admin UI.
//
//go:embed res/options.json
var optionsJSON []byte

func init() {
	plugin.Transports.Register(plugin.Info{
		Name:     "tcp",
		Summary:  "plain TCP",
		Specs:    []plugin.Spec{{ID: "RFC 9293", Title: "Transmission Control Protocol"}},
		Maturity: plugin.Stable,
		Options:  plugin.MustFields(optionsJSON),
	}, Listen)
}

// Listen opens a TCP listener on addr.
func Listen(ctx context.Context, addr string, raw json.RawMessage, _ plugin.TransportEnv) (net.Listener, error) {
	var o Options
	if err := plugin.DecodeOptions(raw, &o); err != nil {
		return nil, err
	}
	lc := net.ListenConfig{KeepAlive: time.Duration(o.KeepAlive) * time.Second}
	return lc.Listen(ctx, "tcp", addr)
}
