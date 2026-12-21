package admin_test

import (
	"testing"

	"github.com/nebuloss/pipelette/internal/admin/termclient"
)

// The block modes list their displays in the catalog, and the admin
// terminal can be every one of them.
func TestCatalogBlockDisplays(t *testing.T) {
	c, _ := setup(t)
	c.login()
	var kinds []struct {
		Kind       string `json:"kind"`
		Extensions []struct {
			Name     string `json:"name"`
			Displays []struct {
				Term       string `json:"term"`
				Title      string `json:"title"`
				Rows, Cols int
			} `json:"displays"`
		} `json:"extensions"`
	}
	c.do("GET", "/api/catalog", nil, &kinds)
	want := map[string]string{"tn3270": "3270", "tn5250": "5250"}
	for _, k := range kinds {
		if k.Kind != "telnet block mode" {
			continue
		}
		for _, e := range k.Extensions {
			if len(e.Displays) == 0 {
				t.Errorf("%s: no displays", e.Name)
			}
			for _, d := range e.Displays {
				if got := termclient.IBMFamily(d.Term); got != want[e.Name] || d.Rows < 24 || d.Cols < 80 {
					t.Errorf("%s: display %+v: the admin terminal sees family %q", e.Name, d, got)
				}
			}
			delete(want, e.Name)
		}
	}
	if len(want) != 0 {
		t.Errorf("block modes missing from the catalog: %v", want)
	}
}
