package mpe

import (
	"fmt"
	"strings"
)

// CheckUser validates the name of a host account: an MPE user name, the
// user of the account PIPELINE (so MANAGER, not MANAGER.SYS). It returns
// it upper case, as it is stored.
func CheckUser(name string) (string, error) {
	n := strings.ToUpper(strings.TrimSpace(name))
	if CheckName(n) != nil {
		if strings.Contains(n, ".") {
			return "", fmt.Errorf("%q: an MPE user name alone, of the account %s: one to eight letters and digits, a letter first", name, Account)
		}
		return "", fmt.Errorf("%q is not an MPE user name: one to eight letters and digits, a letter first", name)
	}
	return n, nil
}
