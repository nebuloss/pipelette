package term

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

type da1Table struct {
	Class      map[string]string `json:"class"`
	Attributes map[string]string `json:"attributes"`
}

var da1 = func() da1Table {
	raw, err := resources.ReadFile("res/data/da1.json")
	if err != nil {
		panic("term: " + err.Error())
	}
	var t da1Table
	if err := json.Unmarshal(raw, &t); err != nil {
		panic("term: data/da1.json: " + err.Error())
	}
	return t
}()

var da1RE = regexp.MustCompile(`^\x1b\[\?([0-9;]*)c$`)

// DescribeDA1 explains a Primary Device Attributes reply (CSI ? Ps c):
// the conformance class, then each extension. It returns nil when the
// reply is not a DA1 reply.
func DescribeDA1(reply string) []string {
	m := da1RE.FindStringSubmatch(reply)
	if m == nil {
		return nil
	}
	params := strings.Split(m[1], ";")
	var out []string
	class := params[0]
	if d, ok := da1.Class[class]; ok {
		out = append(out, fmt.Sprintf("%s: %s", class, d))
	} else {
		out = append(out, fmt.Sprintf("%s: unknown class", class))
	}
	if class == "1" {
		// A VT100's second parameter is an option bit field, not a list.
		return out
	}
	for _, p := range params[1:] {
		if d, ok := da1.Attributes[p]; ok {
			out = append(out, fmt.Sprintf("%s: %s", p, d))
		} else if p != "" {
			out = append(out, fmt.Sprintf("%s: unknown extension", p))
		}
	}
	return out
}

// Identify returns the profiles whose identification matches reply.
func Identify(reply string) []string {
	var out []string
	for _, n := range Profiles.Names() {
		p, _, _ := Profiles.Lookup(n)
		if id := p.Identity(); id.Reply != nil && id.Reply.MatchString(reply) {
			out = append(out, n)
		}
	}
	return out
}
