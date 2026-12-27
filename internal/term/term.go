// Package term runs shells on pseudo-terminals. Sessions outlive the browser tab, like tmux, until the shell exits
// or the user closes them, so a page reload re-attaches and replays recent output.
package term

import (
	"cmp"
	"crypto/rand"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	maxSessions = 8
	// shortcut: replay keeps the last 256 KiB as raw bytes and may cut an escape sequence in half, which can garble
	// the first line after a re-attach; keep a parsed screen (like tmux) if that bothers anyone.
	replayCap = 256 << 10
)

// Info describes a session for the tab list.
type Info struct {
	ID      string `json:"id"`
	Cwd     string `json:"cwd"`
	Started int64  `json:"started"` // unix ms
	PID     int    `json:"pid"`
}

// Session is one shell on one PTY.
type Session struct {
	Info
	pty *os.File
	cmd *exec.Cmd

	mu   sync.Mutex
	buf  []byte
	subs map[chan []byte]bool
	done bool
}

// Manager owns all sessions.
type Manager struct {
	Shell string
	mu    sync.Mutex
	all   map[string]*Session
}

func NewManager(shell string) *Manager {
	if shell == "" {
		shell = "/bin/bash"
	}
	return &Manager{Shell: shell, all: map[string]*Session{}}
}

func ioctl(f *os.File, req uintptr, arg unsafe.Pointer) error {
	rc, err := f.SyscallConn()
	if err != nil {
		return err
	}
	var e syscall.Errno
	// Control keeps the descriptor non-blocking, so Close still interrupts a pending Read.
	if err := rc.Control(func(fd uintptr) { _, _, e = syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(arg)) }); err != nil {
		return err
	}
	if e != 0 {
		return e
	}
	return nil
}

// openPTY opens a master/slave pair through /dev/ptmx (unlockpt + ptsname done by hand).
func openPTY() (*os.File, *os.File, error) {
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, err
	}
	var unlock int32
	var n uint32
	if err := ioctl(m, syscall.TIOCSPTLCK, unsafe.Pointer(&unlock)); err != nil {
		m.Close()
		return nil, nil, err
	}
	if err := ioctl(m, syscall.TIOCGPTN, unsafe.Pointer(&n)); err != nil {
		m.Close()
		return nil, nil, err
	}
	s, err := os.OpenFile("/dev/pts/"+strconv.Itoa(int(n)), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		m.Close()
		return nil, nil, err
	}
	return m, s, nil
}

// Start runs a login shell in dir.
func (m *Manager) Start(dir string, cols, rows int) (*Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.all) >= maxSessions {
		return nil, errors.New("too many terminals open; close one first")
	}
	pty, tty, err := openPTY()
	if err != nil {
		return nil, err
	}
	defer tty.Close() // the child holds its own copy
	cmd := exec.Command(m.Shell, "-l")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TERM=xterm-256color", "COLORTERM=truecolor")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, tty, tty
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	s := &Session{pty: pty, cmd: cmd, subs: map[chan []byte]bool{}}
	s.Resize(cols, rows)
	if err := cmd.Start(); err != nil {
		pty.Close()
		return nil, err
	}
	s.Info = Info{ID: rand.Text()[:12], Cwd: dir, Started: time.Now().UnixMilli(), PID: cmd.Process.Pid}
	m.all[s.ID] = s
	go s.pump(func() {
		m.mu.Lock()
		delete(m.all, s.ID)
		m.mu.Unlock()
	})
	return s, nil
}

// pump copies PTY output to the replay buffer and every subscriber until the shell side closes.
func (s *Session) pump(gone func()) {
	b := make([]byte, 32<<10)
	for {
		n, err := s.pty.Read(b)
		if n > 0 {
			chunk := append([]byte(nil), b[:n]...)
			s.mu.Lock()
			s.buf = append(s.buf, chunk...)
			if len(s.buf) > replayCap {
				s.buf = append(s.buf[:0:0], s.buf[len(s.buf)-replayCap:]...)
			}
			for ch := range s.subs {
				select {
				case ch <- chunk:
				default: // a stalled browser: drop it; EventSource reconnects and gets the replay
					delete(s.subs, ch)
					close(ch)
				}
			}
			s.mu.Unlock()
		}
		if err != nil {
			break
		}
	}
	s.cmd.Wait()
	s.pty.Close()
	s.mu.Lock()
	s.done = true
	for ch := range s.subs {
		close(ch)
	}
	s.subs = nil
	s.mu.Unlock()
	gone()
}

// Subscribe returns the replay buffer and a channel of new output; the channel closes when the shell exits.
func (s *Session) Subscribe() ([]byte, chan []byte, func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := make(chan []byte, 256)
	if s.done {
		close(ch)
		return nil, ch, func() {}
	}
	s.subs[ch] = true
	return append([]byte(nil), s.buf...), ch, func() {
		s.mu.Lock()
		if s.subs[ch] {
			delete(s.subs, ch)
			close(ch)
		}
		s.mu.Unlock()
	}
}

// Exited reports whether the shell has ended.
func (s *Session) Exited() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.done
}

func (s *Session) Write(p []byte) error {
	_, err := s.pty.Write(p)
	return err
}

// Resize sets the window size; the kernel sends SIGWINCH to the shell.
func (s *Session) Resize(cols, rows int) error {
	if cols < 2 || rows < 2 || cols > 1000 || rows > 1000 {
		return errors.New("bad size")
	}
	ws := [4]uint16{uint16(rows), uint16(cols), 0, 0}
	return ioctl(s.pty, syscall.TIOCSWINSZ, unsafe.Pointer(&ws))
}

func (m *Manager) Get(id string) *Session {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.all[id]
}

func (m *Manager) List() []Info {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Info{}
	for _, s := range m.all {
		out = append(out, s.Info)
	}
	slices.SortFunc(out, func(a, b Info) int { return cmp.Compare(a.Started, b.Started) }) // a map has no order
	return out
}

// Close hangs up the session's process group, as closing a terminal window does.
func (m *Manager) Close(id string) bool {
	s := m.Get(id)
	if s == nil {
		return false
	}
	syscall.Kill(-s.PID, syscall.SIGHUP)
	go func() { // a shell that ignores SIGHUP is killed after 2 s
		time.Sleep(2 * time.Second)
		if m.Get(id) == s { // still running, so the group id cannot have been reused
			syscall.Kill(-s.PID, syscall.SIGKILL)
		}
	}()
	return true
}

// CloseAll hangs up every session (server shutdown).
func (m *Manager) CloseAll() {
	for _, i := range m.List() {
		m.Close(i.ID)
	}
}
