package admin_test

import (
	"testing"

	"github.com/nebuloss/pipelette/internal/admin/termclient"
)

// The catalog lists the IBM displays among the terminal types, with
// their class, family and screens, and the admin terminal can be every
// one of them.
func TestCatalogBlockDisplays(t *testing.T) {
	c, _ := setup(t)
	c.login()
	var kinds []struct {
		Kind       string `json:"kind"`
		Extensions []struct {
			Name     string `json:"name"`
			Terminal *struct {
				Class string `json:"class"`
				Block *struct {
					Family     string `json:"family"`
					Term       string `json:"term"`
					Rows, Cols int
				} `json:"block"`
			} `json:"terminal"`
		} `json:"extensions"`
	}
	c.do("GET", "/api/catalog", nil, &kinds)
	families := map[string]int{}
	modes := map[string]bool{}
	for _, k := range kinds {
		switch k.Kind {
		case "telnet block mode":
			for _, e := range k.Extensions {
				modes[e.Name] = true
			}
		case "terminal":
			for _, e := range k.Extensions {
				if e.Terminal == nil {
					t.Errorf("%s: no class", e.Name)
					continue
				}
				if e.Terminal.Class != "block" {
					continue
				}
				b := e.Terminal.Block
				if b == nil || b.Rows < 24 || b.Cols < 80 {
					t.Errorf("%s: block facts %+v", e.Name, b)
					continue
				}
				// A display: it opens on telnet's records, not on a
				// stream alone.
				if termclient.Check("telnet", b.Term) != nil || termclient.Check("raw", b.Term) == nil {
					t.Errorf("%s: the admin terminal does not take %s as a %s display", e.Name, b.Term, b.Family)
				}
				families[b.Family]++
			}
		}
	}
	if families["3270"] == 0 || families["5250"] == 0 {
		t.Errorf("block displays by family: %v", families)
	}
	if !modes["tn3270"] || !modes["tn5250"] {
		t.Errorf("block modes in the catalog: %v", modes)
	}
}
