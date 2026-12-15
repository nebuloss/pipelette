package ssh

import (
	"testing"

	"github.com/nebuloss/pipelette/internal/session"
)

// The connection forgets a channel's session when the channel ends.
func TestDropSession(t *testing.T) {
	c := &conn{}
	a, b := session.New(session.Params{}), session.New(session.Params{})
	c.sessions = []*session.Session{a, b}
	c.dropSession(a)
	c.dropSession(nil)
	if len(c.sessions) != 1 || c.sessions[0] != b {
		t.Errorf("sessions after drop: %v", c.sessions)
	}
}
