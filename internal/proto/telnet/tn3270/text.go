package tn3270

import (
	"embed"

	"github.com/nebuloss/pipelette/internal/catalog"
)

// The wire's messages (TN3270 or TN3270E, the printer's test page); the
// display's are form/ibm3270's.
//
//go:embed res/text
var textFS embed.FS

var cat = catalog.MustLoad(textFS, "res/text/*.txt")

func msg(key string, args ...string) string { return cat.Msg(key, args...) }
