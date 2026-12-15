// Package catalog reads message catalogs: the user-visible texts of a
// package, kept in its res/text/ (docs/ARCHITECTURE.md).
//
// A catalog file has one message per line, "key: text", where {name} is
// replaced by an argument; '#' starts a comment line, and a line that
// starts with a space or a tab continues the message before it, joined
// with "\n" ("\\n" in a text is a newline too). Keys are lower case
// letters, digits, '-' and '.'.
package catalog

import (
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strings"
	"sync"
)

var keyRE = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*$`)

// Catalog is a parsed catalog. Its zero value has no message.
type Catalog struct {
	msgs map[string]string
	mu   sync.Mutex
	used map[string]bool
}

// Parse reads a catalog; name is used in errors.
func Parse(name string, text string) (*Catalog, error) {
	c := &Catalog{msgs: map[string]string{}, used: map[string]bool{}}
	last := ""
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		switch {
		case strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#"):
			last = ""
			continue
		case line[0] == ' ' || line[0] == '\t':
			if last == "" {
				return nil, fmt.Errorf("%s:%d: continuation without a message", name, i+1)
			}
			c.msgs[last] += "\n" + strings.TrimSpace(line)
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		k = strings.TrimSpace(k)
		if !ok || !keyRE.MatchString(k) {
			return nil, fmt.Errorf("%s:%d: want \"key: text\"", name, i+1)
		}
		if _, dup := c.msgs[k]; dup {
			return nil, fmt.Errorf("%s:%d: %s defined twice", name, i+1, k)
		}
		c.msgs[k] = strings.ReplaceAll(strings.TrimSpace(v), `\n`, "\n")
		last = k
	}
	return c, nil
}

// Load reads and merges catalog files of fsys matched by pattern
// (fs.Glob), in name order; a key defined in two files is an error.
func Load(fsys fs.FS, pattern string) (*Catalog, error) {
	names, err := fs.Glob(fsys, pattern)
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("catalog: no file matches %s", pattern)
	}
	sort.Strings(names)
	all := &Catalog{msgs: map[string]string{}, used: map[string]bool{}}
	for _, n := range names {
		b, err := fs.ReadFile(fsys, n)
		if err != nil {
			return nil, err
		}
		c, err := Parse(n, string(b))
		if err != nil {
			return nil, err
		}
		for k, v := range c.msgs {
			if _, dup := all.msgs[k]; dup {
				return nil, fmt.Errorf("%s: %s already defined in another file", n, k)
			}
			all.msgs[k] = v
		}
	}
	return all, nil
}

// MustLoad is Load for package initialisation.
func MustLoad(fsys fs.FS, pattern string) *Catalog {
	c, err := Load(fsys, pattern)
	if err != nil {
		panic(err)
	}
	return c
}

// Msg returns the message key with its arguments, given as name, value
// pairs. An unknown key returns the key itself, so a missing text shows
// instead of vanishing; Check finds it in tests.
func (c *Catalog) Msg(key string, args ...string) string {
	if c == nil || c.msgs == nil {
		return key
	}
	c.mu.Lock()
	c.used[key] = true
	c.mu.Unlock()
	m, ok := c.msgs[key]
	if !ok {
		return key
	}
	for i := 0; i+1 < len(args); i += 2 {
		m = strings.ReplaceAll(m, "{"+args[i]+"}", args[i+1])
	}
	return m
}

// Has tells whether key is defined.
func (c *Catalog) Has(key string) bool {
	_, ok := c.msgs[key]
	return ok
}

// Keys returns the defined keys, sorted.
func (c *Catalog) Keys() []string {
	ks := make([]string, 0, len(c.msgs))
	for k := range c.msgs {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

var callRE = regexp.MustCompile(`\b(?:msg|Msg|M)\(\s*"([a-z0-9][a-z0-9.-]*)"`)

// Check compares a catalog with the keys used in Go sources: keys named
// in a msg("key"...), Msg("key"...) or M("key"...) call of srcs, plus
// extra (keys built at run time). It returns the keys used but not
// defined, and the keys defined but never used.
func (c *Catalog) Check(srcs []string, extra ...string) (missing, unused []string) {
	used := map[string]bool{}
	for _, k := range extra {
		used[k] = true
	}
	for _, s := range srcs {
		for _, m := range callRE.FindAllStringSubmatch(s, -1) {
			used[m[1]] = true
		}
	}
	for k := range used {
		if !c.Has(k) {
			missing = append(missing, k)
		}
	}
	for k := range c.msgs {
		if !used[k] {
			unused = append(unused, k)
		}
	}
	sort.Strings(missing)
	sort.Strings(unused)
	return missing, unused
}
