package progress

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every text the sources use is in res/text, and every text there is
// used.
func TestTexts(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var srcs []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		srcs = append(srcs, string(b))
	}
	// Keys built at run time.
	var extra []string
	for _, it := range menuItems {
		extra = append(extra, "menu."+it.action)
	}
	for _, k := range []string{"message", "question", "information", "error", "warning"} {
		extra = append(extra, "alert.title."+k)
	}
	for _, a := range alertTests {
		extra = append(extra, "alerts.text."+a.kind)
		extra = append(extra, a.buttons...)
	}
	for _, m := range messageTests {
		extra = append(extra, m.key)
	}
	for entry := range keyData.Terms {
		extra = append(extra, "keys.putty."+entry)
	}
	extra = append(extra, "button.ok", "button.yes", "button.no")
	missing, unused := cat.Check(srcs, extra...)
	if len(missing) > 0 {
		t.Errorf("texts used but not in res/text: %v", missing)
	}
	if len(unused) > 0 {
		t.Errorf("texts in res/text never used: %v", unused)
	}
}

// The forms and the stock load, and every product code is unique.
func TestData(t *testing.T) {
	for _, id := range []string{"lot", "order"} {
		if forms[id] == nil {
			t.Errorf("no form %s", id)
		}
	}
	seen := map[string]bool{}
	for _, p := range stock {
		if seen[p.Code] {
			t.Errorf("product %s twice", p.Code)
		}
		seen[p.Code] = true
		if _, err := parseDMY(p.DLC); err != nil {
			t.Errorf("product %s: DLC %q: %v", p.Code, p.DLC, err)
		}
	}
	if len(stock) < 30 {
		t.Errorf("only %d products: the browse should need several pages", len(stock))
	}
}

func parseDMY(s string) (value, error) {
	f, _ := parseFormat("99/99/9999", kDate)
	return f.parse(s, numFmt{group: '.', point: ',', dateOrder: "dmy"})
}
