package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"unsafe"

	"github.com/DaraSamii/HomeServerManager/internal/auth"
)

// passwd asks for the instance password on stdin and stores its hash in file. On a terminal the typing is hidden and
// asked twice; from a pipe one line is read, so `echo pw | homeservermanager passwd` works in scripts.
func passwd(file string) error {
	in := bufio.NewReader(os.Stdin)
	restore, tty := echoOff(int(os.Stdin.Fd()))
	defer restore()
	ask := func(prompt string) (string, error) {
		if tty {
			fmt.Fprint(os.Stderr, prompt)
			defer fmt.Fprintln(os.Stderr)
		}
		s, err := in.ReadString('\n')
		if err != nil && s == "" {
			return "", err
		}
		return strings.TrimRight(s, "\r\n"), nil
	}
	pw, err := ask("New password: ")
	if err != nil {
		return err
	}
	if tty {
		again, err := ask("Again: ")
		if err != nil {
			return err
		}
		if again != pw {
			return errors.New("the two passwords differ; nothing changed")
		}
	}
	if err := auth.SetPassword(file, pw); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "password saved in", file)
	return nil
}

// echoOff hides typed characters if fd is a terminal. The returned function turns echo back on; Ctrl-C does that too.
func echoOff(fd int) (restore func(), tty bool) {
	var old syscall.Termios
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), syscall.TCGETS, uintptr(unsafe.Pointer(&old))); e != 0 {
		return func() {}, false
	}
	t := old
	t.Lflag &^= syscall.ECHO
	syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), syscall.TCSETS, uintptr(unsafe.Pointer(&t)))
	set := func() { syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), syscall.TCSETS, uintptr(unsafe.Pointer(&old))) }
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sig
		set()
		fmt.Fprintln(os.Stderr)
		os.Exit(130)
	}()
	return func() { signal.Stop(sig); set() }, true
}
