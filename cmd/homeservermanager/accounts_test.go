package main

import (
	"strings"
	"testing"
)

const passwdFile = `root:x:0:0:root:/root:/bin/bash
nobody:x:65534:65534:Kernel Overflow User:/:/usr/sbin/nologin
alice:x:1000:1000::/home/alice:/bin/zsh
bob:x:1001:100::/home/bob:
alice:x:1005:1005::/elsewhere:/bin/sh
broken line
svc:x:999:999::/var/svc:/bin/sh
nohome:x:1002:1002:::/bin/sh
`

func TestAccounts(t *testing.T) {
	got, err := accounts(strings.NewReader(passwdFile), []string{"alice", "bob"})
	if err != nil {
		t.Fatal(err)
	}
	if a := got["alice"]; a != (account{"alice", 1000, 1000, "/home/alice", "/bin/zsh"}) {
		t.Errorf("alice: %+v", a)
	}
	if b := got["bob"]; b.gid != 100 || b.shell != "/bin/sh" {
		t.Errorf("bob: %+v", b)
	}
	for _, names := range [][]string{{"root"}, {"nobody"}, {"svc"}, {"carol"}, {"nohome"}, {"Alice"}, {"../x"}, {}, {"alice", "x:y"}} {
		if _, err := accounts(strings.NewReader(passwdFile), names); err == nil {
			t.Errorf("%q accepted", names)
		}
	}
}
