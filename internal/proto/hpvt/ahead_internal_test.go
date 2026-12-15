package hpvt

import (
	"encoding/binary"
	"net"
	"testing"

	"github.com/nebuloss/pipelette/internal/proto/hpvt/vtwire"
)

// A client sending read completions nobody waits for (ids it was never
// given, while the backend reads nothing) cannot grow the keys typed
// ahead without bound.
func TestTypeAheadBounded(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	c := newConn(a, nil)
	body := make([]byte, 6+vtwire.MaxWriteData)
	binary.BigEndian.PutUint16(body[0:], vtwire.StatusSuccess)
	binary.BigEndian.PutUint16(body[4:], uint16(len(body)-6))
	for i := range 2 * maxAhead / vtwire.MaxWriteData {
		c.completed(vtwire.Msg{Class: vtwire.ClsIOResp, Type: vtwire.TypRead, ID: uint16(1000 + i%5000), Body: body})
	}
	if n := len(c.reads.ahead); n > maxAhead {
		t.Errorf("%d bytes typed ahead, more than %d", n, maxAhead)
	}
}
