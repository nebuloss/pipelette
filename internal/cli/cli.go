// Package cli is the skeleton of a command interpreter, shared by the
// emulated shells (docs/ARCHITECTURE.md, "Shared helper libraries"): a
// command table with abbreviations, argument splitting, help texts from a
// message catalog, and a history of the lines typed.
//
// It knows nothing of who uses it: the POSIX shell matches names exactly
// and splits words as sh does; the MPE interpreter folds case and splits
// parameters on blanks, commas and semicolons.
package cli

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/nebuloss/pipelette/internal/catalog"
)

// Errors of Lookup.
var (
	ErrUnknown   = errors.New("cli: unknown command")
	ErrAmbiguous = errors.New("cli: ambiguous abbreviation")
)

// Table is a command table. Its zero value is empty, case sensitive.
type Table[C any] struct {
	// Fold matches names without regard to case; names are kept as
	// added.
	Fold bool
	cmds []entry[C]
}

type entry[C any] struct {
	name string
	min  int // the shortest abbreviation; 0: the whole name only
	cmd  C
}

// Add adds a command. min is the shortest abbreviation it accepts (0:
// none). A name added twice replaces the first.
func (t *Table[C]) Add(name string, min int, cmd C) {
	for i, e := range t.cmds {
		if e.name == name {
			t.cmds[i] = entry[C]{name, min, cmd}
			return
		}
	}
	t.cmds = append(t.cmds, entry[C]{name, min, cmd})
}

func (t *Table[C]) norm(s string) string {
	if t.Fold {
		return strings.ToUpper(s)
	}
	return s
}

// Lookup finds the command word names: its whole name, else the one
// command it abbreviates (at least that command's min characters).
func (t *Table[C]) Lookup(word string) (string, C, error) {
	var zero C
	w := t.norm(word)
	if w == "" {
		return "", zero, ErrUnknown
	}
	var found []entry[C]
	for _, e := range t.cmds {
		n := t.norm(e.name)
		if n == w {
			return e.name, e.cmd, nil
		}
		if e.min > 0 && len(w) >= e.min && strings.HasPrefix(n, w) {
			found = append(found, e)
		}
	}
	switch len(found) {
	case 0:
		return "", zero, fmt.Errorf("%w: %s", ErrUnknown, word)
	case 1:
		return found[0].name, found[0].cmd, nil
	}
	return "", zero, fmt.Errorf("%w: %s", ErrAmbiguous, word)
}

// Names returns the command names, sorted.
func (t *Table[C]) Names() []string {
	out := make([]string, len(t.cmds))
	for i, e := range t.cmds {
		out[i] = e.name
	}
	sort.Strings(out)
	return out
}

// Complete returns the names that start with prefix, sorted.
func (t *Table[C]) Complete(prefix string) []string {
	p := t.norm(prefix)
	var out []string
	for _, n := range t.Names() {
		if strings.HasPrefix(t.norm(n), p) {
			out = append(out, n)
		}
	}
	return out
}

// Help is a command's help text from a catalog: the messages
// prefix+name+".summary" and prefix+name+".usage", name in lower case.
// A missing message is empty.
type Help struct{ Summary, Usage string }

// HelpOf reads a command's help from cat.
func HelpOf(cat *catalog.Catalog, prefix, name string) Help {
	k := prefix + strings.ToLower(name)
	var h Help
	if cat.Has(k + ".summary") {
		h.Summary = cat.Msg(k + ".summary")
	}
	if cat.Has(k + ".usage") {
		h.Usage = cat.Msg(k + ".usage")
	}
	return h
}

// HelpKeys are the catalog keys HelpOf reads for names: what a
// catalog.Check must count as used.
func HelpKeys(prefix string, names ...string) []string {
	var out []string
	for _, n := range names {
		k := prefix + strings.ToLower(n)
		out = append(out, k+".summary", k+".usage")
	}
	return out
}

// History is the lines typed, oldest first. Its zero value keeps
// DefaultHistory lines.
type History struct {
	// Max is how many lines are kept; 0: DefaultHistory.
	Max   int
	lines []string
}

// DefaultHistory is the size of a History that does not say.
const DefaultHistory = 200

// Add remembers line, unless it is blank or repeats the last one.
func (h *History) Add(line string) {
	if strings.TrimSpace(line) == "" || (len(h.lines) > 0 && h.lines[len(h.lines)-1] == line) {
		return
	}
	h.lines = append(h.lines, line)
	max := h.Max
	if max <= 0 {
		max = DefaultHistory
	}
	if len(h.lines) > max {
		h.lines = h.lines[len(h.lines)-max:]
	}
}

// Len is the number of lines kept.
func (h *History) Len() int { return len(h.lines) }

// At returns line i, 0 the oldest.
func (h *History) At(i int) string { return h.lines[i] }

// Lines returns a copy of the lines, oldest first.
func (h *History) Lines() []string { return append([]string(nil), h.lines...) }
