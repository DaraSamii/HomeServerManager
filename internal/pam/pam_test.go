package pam

import "testing"

// The success path needs a real password, so it is tested end to end in a user namespace (see PLAN.md, M1 login).
// These only check that wrong input is refused and libpam is reachable. Never use a real user name here: a PAM stack
// with pam_faillock would count the failure against that account.
func TestCheckRefuses(t *testing.T) {
	for _, c := range []struct{ user, pw string }{
		{"hsm-no-such-user", "x"},
		{"hsm-no-such-user", ""},
		{"", "x"},
		{"hsm-no-such-user", "a\x00b"},
	} {
		err := Check("password-auth", c.user, c.pw, "127.0.0.1")
		if err == nil {
			t.Errorf("%q/%q accepted", c.user, c.pw)
		}
		t.Logf("%q: %v", c.user, err)
	}
}
