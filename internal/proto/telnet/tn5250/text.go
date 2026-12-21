package tn5250

import (
	"embed"

	"github.com/nebuloss/pipelette/internal/catalog"
)

// The wire's messages (automatic sign-on); the display's are
// form/ibm5250's.
//
//go:embed res/text
var textFS embed.FS

var cat = catalog.MustLoad(textFS, "res/text/*.txt")

func msg(key string, args ...string) string { return cat.Msg(key, args...) }

func orNone(s string) string {
	if s == "" {
		return msg("none")
	}
	return s
}
