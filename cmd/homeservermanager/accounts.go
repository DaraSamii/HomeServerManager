package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// account is one Linux user who may sign in.
type account struct {
	name        string
	uid, gid    int
	home, shell string
}

var validName = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)

// accounts looks up each name in an /etc/passwd-format file and refuses system accounts (UID below 1000), nobody
// (65534) and names that are not plain lower-case user names.
// shortcut: local accounts only (/etc/passwd); use os/user (NSS) if LDAP or SSSD users must sign in.
func accounts(passwd io.Reader, names []string) (map[string]account, error) {
	all := map[string]account{}
	sc := bufio.NewScanner(passwd)
	for sc.Scan() {
		f := strings.Split(sc.Text(), ":")
		if len(f) != 7 {
			continue
		}
		uid, err1 := strconv.Atoi(f[2])
		gid, err2 := strconv.Atoi(f[3])
		if err1 != nil || err2 != nil {
			continue
		}
		if _, dup := all[f[0]]; !dup { // the first entry wins, as getpwnam does
			all[f[0]] = account{f[0], uid, gid, f[5], f[6]}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	out := map[string]account{}
	for _, n := range names {
		a, ok := all[n]
		switch {
		case !validName.MatchString(n):
			return nil, fmt.Errorf("%q is not a valid user name", n)
		case !ok:
			return nil, fmt.Errorf("user %s does not exist", n)
		case a.uid < 1000 || a.uid == 65534:
			return nil, fmt.Errorf("user %s has UID %d; only normal users (UID 1000 or more) may sign in", n, a.uid)
		case a.home == "" || a.home == "/":
			return nil, fmt.Errorf("user %s has no home folder", n)
		}
		if a.shell == "" {
			a.shell = "/bin/sh"
		}
		out[n] = a
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no users given")
	}
	return out, nil
}

// loadAccounts reads /etc/passwd.
func loadAccounts(names []string) (map[string]account, error) {
	f, err := os.Open("/etc/passwd")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return accounts(f, names)
}
