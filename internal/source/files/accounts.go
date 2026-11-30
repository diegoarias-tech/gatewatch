package files

import (
	"bufio"
	"bytes"
	"path"
	"strings"
)

// account is a login account and its home directory.
type account struct {
	name, home string
}

// loginAccounts returns every /etc/passwd account with a real login shell.
func loginAccounts(passwd []byte) []account {
	var accounts []account
	sc := bufio.NewScanner(bytes.NewReader(passwd))
	for sc.Scan() {
		f := strings.Split(sc.Text(), ":")
		if len(f) != 7 || f[0] == "" || f[5] == "" || !strings.HasPrefix(f[5], "/") || !loginShell(f[6]) {
			continue
		}
		accounts = append(accounts, account{name: f[0], home: path.Clean(f[5])})
	}
	return accounts
}

func loginShell(shell string) bool {
	switch path.Base(strings.TrimSpace(shell)) {
	case "", ".", "/", "nologin", "false", "sync", "shutdown", "halt":
		return false
	}
	return true
}
