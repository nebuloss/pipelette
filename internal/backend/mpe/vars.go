package mpe

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nebuloss/pipelette/internal/cli"
	"github.com/nebuloss/pipelette/internal/version"
)

// The CI's variables (MPE/iX Commands Reference, SETVAR, SHOWVAR,
// DELETEVAR; the predefined ones from "Command Interpreter Access and
// Variables", 32650-90011, table of predefined variables).

type kind int

const (
	kString kind = iota
	kInt
	kBool
)

// value is a variable's value.
type value struct {
	k kind
	s string
	i int
	b bool
}

func strVal(s string) value { return value{k: kString, s: s} }
func intVal(i int) value    { return value{k: kInt, i: i} }
func boolVal(b bool) value  { return value{k: kBool, b: b} }

func (v value) String() string {
	switch v.k {
	case kInt:
		return strconv.Itoa(v.i)
	case kBool:
		if v.b {
			return "TRUE"
		}
		return "FALSE"
	}
	return v.s
}

// predef is a predefined variable: its type, whether SETVAR may change
// it, and its value (read-only ones are computed).
type predef struct {
	k        kind
	writable bool
	get      func(c *ci) value
}

var predefined = map[string]predef{
	"CIERROR":       {k: kInt, writable: true},
	"HPACCOUNT":     {get: func(c *ci) value { return strVal(c.id.Account) }},
	"HPCIERR":       {k: kInt, writable: true},
	"HPCIERRMSG":    {get: func(c *ci) value { return c.vars.cierrMsg }},
	"HPCONNMINS":    {k: kInt, get: func(c *ci) value { return intVal(c.connect()) }},
	"HPCPUSECS":     {k: kInt, get: func(c *ci) value { return intVal(c.cpu()) }},
	"HPDATEF":       {get: func(c *ci) value { return strVal(strings.ToUpper(time.Now().Format("Mon, Jan 2, 2006"))) }},
	"HPGROUP":       {get: func(c *ci) value { return strVal(c.id.Group) }},
	"HPHGROUP":      {get: func(c *ci) value { return strVal(c.b.o.Group) }},
	"HPINBREAK":     {k: kBool, get: func(c *ci) value { return boolVal(c.inBreak) }},
	"HPINTERACTIVE": {k: kBool, get: func(c *ci) value { return boolVal(true) }},
	"HPJOBNAME":     {get: func(c *ci) value { return strVal(c.id.Session) }},
	"HPJOBNUM":      {k: kInt, get: func(c *ci) value { return intVal(int(c.s.ID())) }},
	"HPJOBTYPE":     {get: func(c *ci) value { return strVal("S") }},
	"HPLDEVIN":      {k: kInt, get: func(c *ci) value { return intVal(c.ldev) }},
	"HPLDEVLIST":    {k: kInt, get: func(c *ci) value { return intVal(c.ldev) }},
	"HPPROMPT":      {writable: true},
	"HPREDOSIZE":    {k: kInt, writable: true},
	"HPSYSNAME":     {writable: true},
	"HPTIMEF":       {get: func(c *ci) value { return strVal(time.Now().Format("3:04 PM")) }},
	"HPUSER":        {get: func(c *ci) value { return strVal(c.id.User) }},
	"HPVERSION":     {get: func(c *ci) value { return strVal(release) }},
	"HPUSERVERSION": {get: func(c *ci) value { return strVal(version.Version) }},
}

// vars is a session's variable table.
type vars struct {
	c        *ci
	user     map[string]value // SETVAR's
	set      map[string]value // writable predefined ones, as set
	cierrMsg value
}

func newVars(c *ci) *vars {
	return &vars{c: c, user: map[string]value{}, set: map[string]value{
		"CIERROR":    intVal(0),
		"HPCIERR":    intVal(0),
		"HPPROMPT":   strVal(":"),
		"HPREDOSIZE": intVal(20),
		"HPSYSNAME":  strVal(""),
	}}
}

// get returns a variable's value.
func (v *vars) get(name string) (value, bool) {
	name = strings.ToUpper(name)
	if p, ok := predefined[name]; ok {
		if p.get != nil {
			return p.get(v.c), true
		}
		return v.set[name], true
	}
	val, ok := v.user[name]
	return val, ok
}

func (v *vars) str(name string) string {
	val, _ := v.get(name)
	return val.String()
}

// setError records the last CI error.
func (v *vars) setError(n int, text string) {
	if n == 0 {
		return
	}
	v.set["CIERROR"] = intVal(n)
	v.set["HPCIERR"] = intVal(n)
	v.cierrMsg = strVal(text)
}

// names returns every variable name, predefined ones included if all.
func (v *vars) names(all bool) []string {
	var out []string
	for n := range v.user {
		out = append(out, n)
	}
	if all {
		for n := range predefined {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

func isNameChar(c byte) bool { return isAlpha(c) || isDigit(c) || c == '_' }

// checkVarName checks a variable name: a letter or "_" first, then
// letters, digits and "_", 255 at most.
func checkVarName(n string) error {
	if n == "" || len(n) > 255 || !(isAlpha(n[0]) || n[0] == '_') {
		return ciErr(8110)
	}
	for i := 0; i < len(n); i++ {
		if !isNameChar(n[i]) {
			return ciErr(8110)
		}
	}
	return nil
}

// expand replaces !NAME by the variable's value ("!!" is one "!"), as
// the CI does to every command line before running it.
func (v *vars) expand(line string) (string, error) {
	if !strings.Contains(line, "!") {
		return line, nil
	}
	var b strings.Builder
	for i := 0; i < len(line); i++ {
		c := line[i]
		if c != '!' {
			b.WriteByte(c)
			continue
		}
		if i+1 < len(line) && line[i+1] == '!' {
			b.WriteByte('!')
			i++
			continue
		}
		j := i + 1
		for j < len(line) && isNameChar(line[j]) {
			j++
		}
		if j == i+1 {
			b.WriteByte('!')
			continue
		}
		val, ok := v.get(line[i+1 : j])
		if !ok {
			return "", ciErr(8106)
		}
		b.WriteString(val.String())
		i = j - 1
	}
	return b.String(), nil
}

// eval evaluates SETVAR's expression: a quoted string, an integer
// (decimal, %octal, $hex), TRUE or FALSE, or a variable's name.
func (v *vars) eval(expr string) (value, error) {
	e := strings.TrimSpace(expr)
	switch {
	case e == "":
		return value{}, ciErr(8136)
	case len(e) >= 2 && (e[0] == '"' || e[0] == '\'') && e[len(e)-1] == e[0]:
		q := string(e[0])
		return strVal(strings.ReplaceAll(e[1:len(e)-1], q+q, q)), nil
	case strings.EqualFold(e, "TRUE"):
		return boolVal(true), nil
	case strings.EqualFold(e, "FALSE"):
		return boolVal(false), nil
	}
	if n, ok := parseInt(e); ok {
		return intVal(n), nil
	}
	if checkVarName(e) == nil {
		if val, ok := v.get(e); ok {
			return val, nil
		}
		return value{}, ciErr(8106)
	}
	return value{}, ciErr(8118)
}

func parseInt(s string) (int, bool) {
	base, digits := 10, s
	neg := false
	if strings.HasPrefix(digits, "-") || strings.HasPrefix(digits, "+") {
		neg, digits = digits[0] == '-', digits[1:]
	}
	switch {
	case strings.HasPrefix(digits, "%"):
		base, digits = 8, digits[1:]
	case strings.HasPrefix(digits, "$"):
		base, digits = 16, digits[1:]
	}
	n, err := strconv.ParseInt(digits, base, 32)
	if err != nil {
		return 0, false
	}
	if neg {
		n = -n
	}
	return int(n), true
}

// SETVAR varname {space , ;} expression
func (c *ci) setVar(args string) error {
	name, rest := cli.Command(args, ",;")
	if name == "" {
		return ciErr(8131)
	}
	if err := checkVarName(name); err != nil {
		return err
	}
	rest = strings.TrimSpace(strings.TrimLeft(rest, ",;"))
	val, err := c.vars.eval(rest)
	if err != nil {
		return err
	}
	name = strings.ToUpper(name)
	if p, ok := predefined[name]; ok {
		if !p.writable {
			return ciErr(8115)
		}
		if val.k != p.k {
			return ciErr(map[kind]int{kInt: 8137, kBool: 8138, kString: 8139}[p.k])
		}
		c.vars.set[name] = val
		if name == "HPREDOSIZE" {
			c.hist.Max = max(val.i, 1)
		}
		return nil
	}
	c.vars.user[name] = val
	return nil
}

// SHOWVAR [varid][, varid]...
func (c *ci) showVar(args string) error {
	params, err := cli.Params(args, ",;")
	if err != nil {
		return ciErr(8110)
	}
	if len(params) == 0 {
		for _, n := range c.vars.names(false) {
			if err := c.line(n + " = " + c.vars.str(n)); err != nil {
				return err
			}
		}
		return nil
	}
	for _, p := range params {
		pat := strings.ToUpper(p.Value)
		if !strings.ContainsAny(pat, "@#?") {
			val, ok := c.vars.get(pat)
			if !ok {
				c.out.err(ciWarn(8101))
				continue
			}
			if err := c.line(pat + " = " + val.String()); err != nil {
				return err
			}
			continue
		}
		found := false
		for _, n := range c.vars.names(true) {
			if wildcard(pat, n) {
				found = true
				if err := c.line(n + " = " + c.vars.str(n)); err != nil {
					return err
				}
			}
		}
		if !found {
			c.out.err(ciWarn(8116))
		}
	}
	return nil
}

// DELETEVAR varid[, varid]...
func (c *ci) deleteVar(args string) error {
	params, err := cli.Params(args, ",;")
	if err != nil {
		return ciErr(8110)
	}
	if len(params) == 0 {
		return ciErr(8131)
	}
	for _, p := range params {
		pat := strings.ToUpper(p.Value)
		if !strings.ContainsAny(pat, "@#?") {
			if _, ok := predefined[pat]; ok {
				return ciErr(8117)
			}
			if _, ok := c.vars.user[pat]; !ok {
				c.out.err(ciWarn(8101))
				continue
			}
			delete(c.vars.user, pat)
			continue
		}
		found := false
		for _, n := range c.vars.names(false) {
			if wildcard(pat, n) {
				delete(c.vars.user, n)
				found = true
			}
		}
		if !found {
			c.out.err(ciWarn(8124))
		}
	}
	return nil
}
