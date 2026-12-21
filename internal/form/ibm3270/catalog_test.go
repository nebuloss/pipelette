package ibm3270

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every message of res/text is used, and every one used exists.
func TestCatalog(t *testing.T) {
	var srcs []string
	files, _ := filepath.Glob("*.go")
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
	missing, unused := cat.Check(srcs)
	if len(missing)+len(unused) > 0 {
		t.Errorf("missing %v, unused %v", missing, unused)
	}
}
