package mpe

import (
	"fmt"
	"sort"
	"strings"

	"github.com/nebuloss/pipelette/internal/vfs"
)

// Defaults: the account a name without one belongs to, and the home
// group of a user that names none (every MPE account has a PUB group).
const (
	DefaultAccount = "PIPELINE"
	DefaultGroup   = "PUB"
)

// CheckName checks an MPE name (user, account, group, session, password
// as HELLO takes them): one to eight letters and digits, a letter first.
// The errors are HELLO's.
func CheckName(n string) error {
	switch {
	case n == "" || !isAlpha(n[0]):
		return Err(1434)
	case len(n) > 8:
		return Err(1435)
	}
	for i := 0; i < len(n); i++ {
		if !isAlpha(n[i]) && !isDigit(n[i]) {
			return Err(1424)
		}
	}
	return nil
}

func isAlpha(c byte) bool { return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') }
func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// ParseName reads a logon identity USER.ACCOUNT, in any case, and
// returns its two names in upper case.
func ParseName(name string) (user, account string, err error) {
	u, a, ok := strings.Cut(strings.ToUpper(strings.TrimSpace(name)), ".")
	if !ok || CheckName(u) != nil || CheckName(a) != nil {
		return "", "", fmt.Errorf("%q is not USER.ACCOUNT: a user name and an account name, each one to eight letters and digits, a letter first", name)
	}
	return u, a, nil
}

// UserName makes an MPE user name of any name: its letters and digits,
// upper case, eight at most, a letter first; USER when none is left.
func UserName(name string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(name) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9' && b.Len() > 0) {
			b.WriteRune(r)
		}
	}
	u := b.String()
	if len(u) > 8 {
		u = u[:8]
	}
	if u == "" {
		u = "USER"
	}
	return u
}

// FileName is the MPE name of a file or directory name: the letters and
// digits before its first ".", upper case, eight at most ("lines.txt"
// is LINES); "" for a name that gives none.
func FileName(n string) string {
	stem, _, _ := strings.Cut(n, ".")
	var b strings.Builder
	for i := 0; i < len(stem); i++ {
		c := stem[i]
		if isAlpha(c) || (isDigit(c) && b.Len() > 0) {
			b.WriteByte(c)
		} else if !isDigit(c) && c != '-' && c != '_' {
			return "" // not a plain name (spaces, quotes, non-ASCII)
		}
	}
	s := strings.ToUpper(b.String())
	if len(s) > 8 {
		s = s[:8]
	}
	return s
}

// Group is a group of the session's account and its directory in the
// session's files.
type Group struct{ Name, Dir string }

// Groups lists the groups of the session's account over its files: the
// user's home group is the root directory, every top-level directory
// with an MPE name another group, by name after the home group.
func Groups(fs *vfs.FS, home string) []Group {
	out := []Group{{home, "/"}}
	if fs == nil {
		return out
	}
	seen := map[string]bool{home: true}
	list, _ := fs.List("/")
	var more []Group
	for _, e := range list {
		if !e.IsDir() {
			continue
		}
		if n := FileName(e.Name()); n != "" && !seen[n] {
			seen[n] = true
			more = append(more, Group{n, "/" + e.Name()})
		}
	}
	sort.Slice(more, func(i, j int) bool { return more[i].Name < more[j].Name })
	return append(out, more...)
}

// GroupDir is the directory of group g.
func GroupDir(fs *vfs.FS, home, g string) (string, bool) {
	for _, gr := range Groups(fs, home) {
		if gr.Name == strings.ToUpper(g) {
			return gr.Dir, true
		}
	}
	return "", false
}
