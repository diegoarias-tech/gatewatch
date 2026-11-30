package files

import (
	"fmt"
	"testing"
)

func TestLoginAccounts(t *testing.T) {
	passwd := `root:x:0:0:root:/root:/bin/bash
daemon:x:1:1:daemon:/usr/sbin:/usr/sbin/nologin
sync:x:4:65534:sync:/bin:/bin/sync
deploy:x:1000:1000::/home/deploy/:/bin/zsh
svc:x:999:999::/var/lib/svc:/bin/false
broken line
nohome:x:1001:1001:::/bin/sh
`
	got := fmt.Sprint(loginAccounts([]byte(passwd)))
	if want := "[{root /root} {deploy /home/deploy}]"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
