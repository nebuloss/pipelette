package tn5250

import (
	"testing"

	"github.com/nebuloss/pipelette/internal/backend/forms"
	"github.com/nebuloss/pipelette/internal/form"
)

// Every panel a 5250 shows (the forms application's) renders at both
// screen sizes.
func TestPanelsRender(t *testing.T) {
	for _, sz := range [][2]int{{24, 80}, {27, 132}} {
		for _, name := range forms.Panels.Names("5250") {
			p, _ := forms.Panels.Panel("5250", name)
			s, err := form.Lay(p, form.Caps{Family: "5250", Rows: sz[0], Cols: sz[1], Labels: labels}, map[string]string{"USER": "a_b+c%"}, "")
			if err != nil {
				t.Errorf("%s at %dx%d: %v", name, sz[0], sz[1], err)
				continue
			}
			render(s, sz[0], sz[1])
		}
	}
}
