package admin

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"testing"
)

// The description names every route, and no route that is not there.
func TestOpenAPICoversRoutes(t *testing.T) {
	var doc struct {
		OpenAPI string                                `json:"openapi"`
		Paths   map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal([]byte(openAPI), &doc); err != nil {
		t.Fatalf("openapi.json: %v", err)
	}
	if doc.OpenAPI != "3.1.0" {
		t.Errorf("openapi %q", doc.OpenAPI)
	}
	described := map[string]bool{}
	for path, ops := range doc.Paths {
		for method := range ops {
			described[strings.ToUpper(method)+" "+path] = true
		}
	}
	a := &Admin{mux: http.NewServeMux()}
	a.routes()
	var missing []string
	for _, p := range a.patterns {
		if !described[p] {
			missing = append(missing, p)
		}
		delete(described, p)
	}
	sort.Strings(missing)
	for _, p := range missing {
		t.Errorf("route not described in apidoc/openapi.json: %s", p)
	}
	for p := range described {
		t.Errorf("described but no such route: %s", p)
	}
}
