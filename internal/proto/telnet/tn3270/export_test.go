package tn3270

import "sort"

// PanelNames lists the panels, for tests.
func PanelNames() []string {
	var n []string
	for k := range panels {
		n = append(n, k)
	}
	sort.Strings(n)
	return n
}

// RenderPanel renders a panel by name, for tests.
func RenderPanel(name string, sc Screen, vars map[string]string) ([]byte, error) {
	b, _, err := panels[name].Render(sc, vars)
	return b, err
}
