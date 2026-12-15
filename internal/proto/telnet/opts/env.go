package opts

import (
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"github.com/nebuloss/pipelette/internal/proto/telnet"
)

// The variable list shared by ENVIRON (RFC 1408) and NEW-ENVIRON
// (RFC 1572): IS or INFO, then "type name [VALUE value]" items, with ESC
// quoting a type byte inside a name or value.

// Type codes as RFC 1572 (and the text of RFC 1408) define them.
const (
	envVar     byte = 0
	envValue   byte = 1
	envEsc     byte = 2
	envUserVar byte = 3
)

// maxEnvVars bounds what one client can put in the environment.
const maxEnvVars = 64

// envItem is one variable of an IS or INFO list.
type envItem struct {
	User    bool // USERVAR rather than VAR
	Name    string
	Value   string
	Defined bool // a VALUE followed the name (RFC 1572: else undefined)
}

// envToken is one type byte and the text after it.
type envToken struct {
	kind byte
	text []byte
}

// envTokens splits a list (after IS/INFO) into tokens, undoing ESC. A
// leading text without a type is dropped.
func envTokens(b []byte) []envToken {
	var out []envToken
	for i := 0; i < len(b); i++ {
		c := b[i]
		switch c {
		case envVar, envValue, envUserVar:
			out = append(out, envToken{kind: c})
			continue
		case envEsc:
			if i+1 < len(b) {
				i++
				c = b[i]
			}
		}
		if len(out) > 0 {
			t := &out[len(out)-1]
			t.text = append(t.text, c)
		}
	}
	return out
}

// envParse reads a list with the given codes for VAR and VALUE (they are
// swapped for RFC 1408 clients using the BSD values, see envReversed).
func envParse(b []byte, varCode, valueCode byte) []envItem {
	var items []envItem
	for _, t := range envTokens(b) {
		switch t.kind {
		case varCode, envUserVar:
			items = append(items, envItem{User: t.kind == envUserVar, Name: string(t.text)})
		case valueCode:
			if len(items) > 0 && !items[len(items)-1].Defined {
				it := &items[len(items)-1]
				it.Value, it.Defined = string(t.text), true
			}
		}
	}
	return items
}

// wellKnown are RFC 1572's well known variables.
var wellKnown = map[string]bool{"USER": true, "JOB": true, "ACCT": true, "PRINTER": true, "SYSTEMTYPE": true, "DISPLAY": true}

// envReversed applies the server heuristics of RFC 1571 section 3 to an
// ENVIRON list (after IS/INFO): true when the client uses VAR = 1 and
// VALUE = 0 (the BSD values, reversed from RFC 1408's text).
func envReversed(b []byte) bool {
	toks := envTokens(b)
	if len(toks) == 0 {
		return false
	}
	switch toks[0].kind {
	case envVar:
		return false
	case envValue:
		return true
	}
	// Starts with USERVAR: look for two consecutive VARs or VALUEs, or
	// an empty one.
	for i, t := range toks {
		if i > 0 && toks[i-1].kind == t.kind {
			switch t.kind {
			case envVar:
				return false
			case envValue:
				return true
			}
		}
		if len(t.text) == 0 {
			switch t.kind {
			case envValue:
				return false
			case envVar:
				return true
			}
		}
	}
	// Count, consecutive USERVARs counting once.
	var nVar, nValue, nUser int
	for i, t := range toks {
		switch t.kind {
		case envVar:
			nVar++
		case envValue:
			nValue++
		case envUserVar:
			if i == 0 || toks[i-1].kind != envUserVar {
				nUser++
			}
		}
	}
	switch {
	case nVar+nUser == nValue:
		return false
	case nValue+nUser == nVar:
		return true
	}
	for _, t := range toks {
		if t.kind == envVar && wellKnown[string(t.text)] {
			return false
		}
	}
	for _, t := range toks {
		if t.kind == envValue && wellKnown[string(t.text)] {
			return true
		}
	}
	return false
}

// envShown is the display form of the variables the session environment
// must not hold as sent (RFC 4777): IBMRSEED is 8 binary bytes, shown in
// hexadecimal; IBMSUBSPW is a password or its substitute, shown as its
// length. The value sent is kept on the connection (Conn.EnvRaw).
func envShown(name, value string) (string, bool) {
	switch name {
	case "IBMRSEED":
		return strings.ToUpper(hex.EncodeToString([]byte(value))), true
	case "IBMSUBSPW":
		if value == "" {
			return "", true
		}
		return fmt.Sprintf("<%d bytes, hidden>", len(value)), true
	}
	return value, false
}

// envApply records the defined variables in the session and a fact
// listing their names; USER pre-fills the login name (see Serve).
func envApply(c *telnet.Conn, fact string, items []envItem) {
	s := c.Session()
	have := len(s.Env())
	var names []string
	for _, it := range items {
		if !it.Defined || it.Name == "" {
			continue
		}
		if _, exists := s.Env()[it.Name]; !exists {
			if have >= maxEnvVars {
				c.Log().Warn("Ignored telnet environment variables past the limit", "dropped", it.Name)
				continue
			}
			have++
		}
		value := it.Value
		if shown, hidden := envShown(it.Name, value); hidden {
			c.SetEnvRaw(it.Name, value)
			value = shown
		}
		s.SetEnv(it.Name, value)
		names = append(names, it.Name)
	}
	all := make([]string, 0, len(s.Env()))
	for k := range s.Env() {
		all = append(all, k)
	}
	sort.Strings(all)
	c.SetFact(fact, strings.Join(all, ","))
	c.Log().Info("Received the telnet environment (NEW-ENVIRON)", "option", fact, "vars", strings.Join(names, ","))
}
