package metrics

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"syscall"
)

var signals = map[string]syscall.Signal{
	"TERM": syscall.SIGTERM, "KILL": syscall.SIGKILL, "STOP": syscall.SIGSTOP,
	"CONT": syscall.SIGCONT, "HUP": syscall.SIGHUP, "INT": syscall.SIGINT,
}

// ErrRefused marks a request the guards reject (HTTP 403 upstream).
var ErrRefused = errors.New("refused")

// guard allows an action only on a process owned by the server's own user, never pid<=1 or the server itself.
// shortcut: the pid can be reused between this check and the syscall, upgrade to pidfd_open in M1.
func (p *Procs) guard(pid int) error {
	if pid <= 1 || pid == os.Getpid() {
		return fmt.Errorf("%w: pid %d is protected", ErrRefused, pid)
	}
	fi, err := os.Stat(p.root + "/" + strconv.Itoa(pid))
	if err != nil {
		return fmt.Errorf("no such process: %d", pid)
	}
	if sys, ok := fi.Sys().(*syscall.Stat_t); !ok || int(sys.Uid) != p.ownUID {
		return fmt.Errorf("%w: pid %d belongs to another user", ErrRefused, pid)
	}
	return nil
}

// Signal sends one of the allowed signals (TERM, KILL, STOP, CONT, HUP, INT).
func (p *Procs) Signal(pid int, name string) error {
	sig, ok := signals[name]
	if !ok {
		return fmt.Errorf("unknown signal %q", name)
	}
	if err := p.guard(pid); err != nil {
		return err
	}
	return syscall.Kill(pid, sig)
}

// Renice sets the nice value (-20..19); lowering it needs CAP_SYS_NICE or a high enough RLIMIT_NICE (setpriority(2)).
func (p *Procs) Renice(pid, nice int) error {
	if nice < -20 || nice > 19 {
		return fmt.Errorf("nice %d out of range -20..19", nice)
	}
	if err := p.guard(pid); err != nil {
		return err
	}
	return syscall.Setpriority(syscall.PRIO_PROCESS, pid, nice)
}
