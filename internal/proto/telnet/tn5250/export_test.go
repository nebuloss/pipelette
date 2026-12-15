package tn5250

import "testing"

func TestPanelsRender(t *testing.T) {
	for _, sz := range [][2]int{{24, 80}, {27, 132}} {
		for name, p := range set.Panels {
			if _, _, err := render(p, sz[0], sz[1], map[string]string{"USER": "a_b+c%"}); err != nil {
				t.Errorf("%s at %dx%d: %v", name, sz[0], sz[1], err)
			}
		}
	}
}
