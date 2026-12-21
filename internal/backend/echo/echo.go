// Package echo is the echo backend: everything the client sends comes
// back, either unchanged or as a hex dump that shows the exact bytes a
// key produces.
package echo

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/nebuloss/pipelette/internal/charset"
	"github.com/nebuloss/pipelette/internal/ldisc"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/session"
)

// hexIntro is shown when the hex dump starts.
//
//go:embed res/text/hex-intro.txt
var hexIntro string

// Options are "backend_options".
type Options struct {
	// Hex shows a hex dump of each read instead of echoing the bytes.
	Hex bool `json:"hex,omitempty"`
}

// optionsJSON describes the options for the admin UI.
//
//go:embed res/options.json
var optionsJSON []byte

func init() {
	plugin.Backends.Register(plugin.Info{
		Name:      "echo",
		Summary:   "echoes input unchanged, or as a hex dump",
		Reference: "built-in test tool",
		Maturity:  plugin.Stable,
		Options:   plugin.MustFields(optionsJSON),
		Landing: &plugin.Landing{
			Title:  "Echo",
			Phrase: "echo",
			Group:  plugin.GroupDiagnostic,
			Device: plugin.DeviceStream,
		},
	}, func(raw json.RawMessage) (plugin.Backend, error) {
		var o Options
		if err := plugin.DecodeOptions(raw, &o); err != nil {
			return nil, err
		}
		return Backend{o}, nil
	})
}

// Backend is the echo backend.
type Backend struct{ o Options }

// Run puts the line discipline in raw mode and echoes until the session
// ends. In hex mode, three ^D in a row end it; the dump shows the bytes
// on the wire, whatever the session's character set, and what each
// character beyond ASCII is in that set.
func (b Backend) Run(ctx context.Context, s *session.Session) error {
	ld := s.LD()
	saved := ld.Modes()
	defer ld.SetModes(saved)
	raw := ldisc.MakeRaw(saved)
	if b.o.Hex {
		// Keep output processing so dump lines end properly.
		raw.Set(ldisc.OPOST|ldisc.ONLCR, true)
		s.SetWireInput(true)
		defer s.SetWireInput(false)
	}
	ld.SetModes(raw)
	if b.o.Hex {
		// The intro once the input is the wire's and raw: a client that
		// types as soon as it reads it must not have its first bytes
		// decoded through the character set (or edited) first.
		fmt.Fprint(s, hexIntro)
	}
	buf := make([]byte, 4096)
	eofs := 0
	for {
		n, err := s.Read(buf)
		if err != nil {
			return nil
		}
		if !b.o.Hex {
			if _, err := s.Write(buf[:n]); err != nil {
				return nil
			}
			continue
		}
		fmt.Fprint(s, Dump(buf[:n]))
		for _, l := range charset.Describe(buf[:n], s.Charset()) {
			fmt.Fprintf(s, "  %s\n", l)
		}
		for _, c := range buf[:n] {
			if c == 0x04 {
				eofs++
			} else {
				eofs = 0
			}
		}
		if eofs >= 3 {
			return nil
		}
		if ctx.Err() != nil {
			return nil
		}
	}
}

// Dump formats bytes as hex and caret notation, 16 bytes per line.
func Dump(p []byte) string {
	var sb strings.Builder
	for len(p) > 0 {
		row := p[:min(16, len(p))]
		p = p[len(row):]
		var hex, txt strings.Builder
		for _, c := range row {
			fmt.Fprintf(&hex, "%02x ", c)
			if c == 0 {
				txt.WriteString("^@")
			} else {
				txt.WriteString(ldisc.CaretNotation(c))
			}
			txt.WriteByte(' ')
		}
		fmt.Fprintf(&sb, "%-48s %s\n", hex.String(), strings.TrimRight(txt.String(), " "))
	}
	return sb.String()
}
