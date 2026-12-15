package tn3270

import "sort"

// PanelNames lists the panels, for tests.
func PanelNames() []string {
	var n []string
	for k := range set.Panels {
		n = append(n, k)
	}
	sort.Strings(n)
	return n
}

// RenderPanel renders a panel by name, for tests.
func RenderPanel(name string, sc Screen, vars map[string]string) ([]byte, error) {
	b, _, err := render(set.Panels[name], sc, vars)
	return b, err
}
