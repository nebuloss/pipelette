package ibm3270

import (
	"fmt"

	"github.com/nebuloss/pipelette/internal/backend/forms"
	"github.com/nebuloss/pipelette/internal/form"
)

// PanelNames lists the panels a 3270 shows (the forms application's),
// for tests.
func PanelNames() []string { return forms.Panels.Names("3270") }

// RenderPanel renders a panel by name, for tests.
func RenderPanel(name string, sc Screen, vars map[string]string) ([]byte, error) {
	p, ok := forms.Panels.Panel("3270", name)
	if !ok {
		return nil, fmt.Errorf("no panel %s", name)
	}
	s, err := form.Lay(p, form.Caps{Family: "3270", Rows: sc.Rows, Cols: sc.Cols}, vars, "")
	if err != nil {
		return nil, err
	}
	b, _ := render(s, sc, nil)
	return b, nil
}

// Transfer is an IND$FILE command, for tests.
type Transfer struct {
	Get, ASCII, CRLF bool
	Name             string
}

// ParseIndFile parses an IND$FILE command, for tests.
func ParseIndFile(cmd string) (Transfer, bool, error) {
	t, ok, err := parseIndFile(cmd)
	return Transfer{Get: t.get, ASCII: t.ascii, CRLF: t.crlf, Name: t.name}, ok, err
}
