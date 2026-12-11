package shell

import (
	"strings"
	"testing"
)

// FuzzSplit: no panic, and words never contain unquoted blanks.
func FuzzSplit(f *testing.F) {
	for _, s := range []string{`a 'b c' "d\"e" f\ g`, `'`, `\`, `""`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		words, err := Split(s)
		if err != nil {
			return
		}
		if !strings.ContainsAny(s, `'"\`) {
			for _, w := range words {
				if strings.ContainsAny(w, " \t\r\n") {
					t.Fatalf("blank inside an unquoted word: %q from %q", w, s)
				}
			}
		}
	})
}
