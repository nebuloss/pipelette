package admin

import (
	_ "embed"
	"net/http"
	"strings"

	"github.com/nebuloss/pipelette/internal/version"
)

// The API's description, for agents to find it by themselves: OpenAPI at
// /api and /api/openapi.json, a short guide at /llms.txt. Both are files
// (resources are files); {version} is filled in.
var (
	//go:embed res/apidoc/openapi.json
	openAPI string
	//go:embed res/apidoc/llms.txt
	llmsGuide string
)

func (a *Admin) apiDoc(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Link", `</llms.txt>; rel="describedby"; type="text/plain"`)
	_, err := w.Write([]byte(strings.ReplaceAll(openAPI, "{version}", version.Version)))
	return err
}

func (a *Admin) llmsTxt(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write([]byte(strings.ReplaceAll(llmsGuide, "{version}", version.Version)))
}
