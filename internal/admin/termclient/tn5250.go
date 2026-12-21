package termclient

import (
	"context"
	"errors"
	"net"

	"github.com/nebuloss/pipelette/internal/ibm/ebcdic"
)

// run5250 is the 5250 display.
func run5250(ctx context.Context, conn net.Conn, t Term, termType string, page *ebcdic.Page) error {
	return errors.New("5250 display: not written yet")
}
