package termclient

import (
	"context"
	"errors"
	"net"

	"github.com/nebuloss/pipelette/internal/ibm/ebcdic"
)

// run3270 is the 3270 display.
func run3270(ctx context.Context, conn net.Conn, t Term, termType string, page *ebcdic.Page) error {
	return errors.New("3270 display: not written yet")
}
