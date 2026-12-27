package term

import (
	"strings"
	"testing"
	"time"
)

func TestSession(t *testing.T) {
	m := NewManager("/bin/sh")
	defer m.CloseAll()
	dir := t.TempDir()
	s, err := m.Start(dir, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	_, ch, cancel := s.Subscribe()
	defer cancel()
	if err := s.Write([]byte("stty size; pwd; echo hsm-$((6*7))\n")); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	deadline := time.After(5 * time.Second)
	for !strings.Contains(out.String(), "hsm-42") {
		select {
		case b, ok := <-ch:
			if !ok {
				t.Fatalf("closed early: %q", out.String())
			}
			out.Write(b)
		case <-deadline:
			t.Fatalf("no output: %q", out.String())
		}
	}
	if !strings.Contains(out.String(), "24 80") || !strings.Contains(out.String(), dir) {
		t.Errorf("size or cwd wrong: %q", out.String())
	}
	if s.Resize(0, 10) == nil || s.Resize(100, 30) != nil {
		t.Error("resize bounds")
	}
	if len(m.List()) != 1 {
		t.Fatal("list")
	}

	m.Close(s.ID)
	deadline = time.After(5 * time.Second)
	for !s.Exited() || m.Get(s.ID) != nil {
		select {
		case <-deadline:
			t.Fatal("session did not exit after Close")
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func TestLimit(t *testing.T) {
	m := NewManager("/bin/sh")
	defer m.CloseAll()
	for range maxSessions {
		if _, err := m.Start(t.TempDir(), 80, 24); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.Start(t.TempDir(), 80, 24); err == nil {
		t.Error("session limit not enforced")
	}
}

func TestListOrder(t *testing.T) {
	m := NewManager("/bin/sh")
	for _, n := range []int64{5, 3, 1, 4, 2} {
		m.all[string(rune('a'+n))] = &Session{Info: Info{Started: n}}
	}
	for i, s := range m.List() {
		if s.Started != int64(i+1) {
			t.Fatalf("place %d has the session started at %d", i, s.Started)
		}
	}
}
