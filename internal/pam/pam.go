// Package pam checks a Linux user's password with libpam: pam_start, pam_authenticate, pam_acct_mgmt, pam_end.
// The PAM service file (/etc/pam.d/<service>) decides how the check is done; install.sh writes one that includes the
// distribution's normal password stack.
package pam

/*
#cgo LDFLAGS: -lpam
#include <security/pam_appl.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

// conv answers every hidden prompt ("Password: ") with the password in data and ignores info and error messages.
// A visible prompt means the stack wants more than a password (a one-time code, a new password), so it fails.
static int conv(int n, const struct pam_message **msg, struct pam_response **resp, void *data) {
	if (n <= 0 || n > PAM_MAX_NUM_MSG) return PAM_CONV_ERR;
	struct pam_response *r = calloc(n, sizeof *r);
	if (!r) return PAM_BUF_ERR;
	for (int i = 0; i < n; i++) {
		switch (msg[i]->msg_style) {
		case PAM_PROMPT_ECHO_OFF:
			if (!(r[i].resp = strdup((const char *)data))) goto fail;
			break;
		case PAM_ERROR_MSG:
		case PAM_TEXT_INFO:
			break;
		default:
			goto fail;
		}
	}
	*resp = r; // PAM frees the replies
	return PAM_SUCCESS;
fail:
	for (int i = 0; i < n; i++) {
		if (r[i].resp) {
			memset(r[i].resp, 0, strlen(r[i].resp));
			free(r[i].resp);
		}
	}
	free(r);
	return PAM_CONV_ERR;
}

static int hsm_check(const char *service, const char *user, char *pw, const char *rhost, char *err, size_t errlen) {
	struct pam_conv c = { conv, pw };
	pam_handle_t *h = NULL;
	int rc = pam_start(service, user, &c, &h);
	if (rc != PAM_SUCCESS) {
		snprintf(err, errlen, "pam_start failed (%d)", rc);
		return rc;
	}
	if (*rhost) rc = pam_set_item(h, PAM_RHOST, rhost);
	if (rc == PAM_SUCCESS) rc = pam_authenticate(h, PAM_DISALLOW_NULL_AUTHTOK);
	if (rc == PAM_SUCCESS) rc = pam_acct_mgmt(h, PAM_DISALLOW_NULL_AUTHTOK); // expired or locked accounts
	if (rc != PAM_SUCCESS) snprintf(err, errlen, "%s", pam_strerror(h, rc));
	pam_end(h, rc);
	return rc;
}
*/
import "C"

import (
	"errors"
	"strings"
	"sync"
	"unsafe"
)

// mu runs one check at a time: modules such as pam_unix read /etc/shadow with getspnam, which is not thread-safe.
// shortcut: a wrong password holds the lock for the fail delay (2 s on Fedora), so others wait; fine for a few users.
var mu sync.Mutex

// Check returns nil if password is right for user and the account may log in now. rhost is the client address, for
// PAM modules that log or limit by it. The error text comes from PAM and is meant for the server log, not the client.
func Check(service, user, password, rhost string) error {
	if user == "" || password == "" || strings.ContainsRune(password, 0) || strings.ContainsRune(user, 0) || strings.ContainsRune(rhost, 0) {
		return errors.New("empty user or password, or a NUL byte")
	}
	cs, cu, cr, cp := C.CString(service), C.CString(user), C.CString(rhost), C.CString(password)
	defer C.free(unsafe.Pointer(cs))
	defer C.free(unsafe.Pointer(cu))
	defer C.free(unsafe.Pointer(cr))
	defer func() { // the Go string cannot be wiped, but this copy can
		C.memset(unsafe.Pointer(cp), 0, C.size_t(len(password)))
		C.free(unsafe.Pointer(cp))
	}()
	var buf [256]C.char
	mu.Lock()
	rc := C.hsm_check(cs, cu, cp, cr, &buf[0], C.size_t(len(buf)))
	mu.Unlock()
	if rc != C.PAM_SUCCESS {
		return errors.New(C.GoString(&buf[0]))
	}
	return nil
}
