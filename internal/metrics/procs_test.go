package metrics

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func line(pid int, name string, utime, stime, start uint64) string {
	return strconv.Itoa(pid) + " (" + name + ") S 1 1 1 0 -1 4194560 100 0 0 0 " +
		strconv.FormatUint(utime, 10) + " " + strconv.FormatUint(stime, 10) +
		" 0 0 20 5 3 0 " + strconv.FormatUint(start, 10) + " 1000 50 18446744073709551615"
}

func TestParseStat(t *testing.T) {
	name, s, err := parseStat([]byte(line(42, "we ) ird (x", 150, 50, 700)))
	if err != nil {
		t.Fatal(err)
	}
	if name != "we ) ird (x" || s.state != "S" || s.ppid != 1 || s.utime != 150 || s.stime != 50 ||
		s.nice != 5 || s.threads != 3 || s.startTicks != 700 {
		t.Fatalf("got %q %+v", name, s)
	}
	if _, _, err := parseStat([]byte("1 (x) S 1")); err == nil {
		t.Fatal("short line must fail")
	}
}

func fixture(t *testing.T, root string, pid int, utime uint64, rd uint64) {
	t.Helper()
	d := filepath.Join(root, strconv.Itoa(pid))
	os.MkdirAll(d, 0o755)
	os.WriteFile(filepath.Join(d, "stat"), []byte(line(pid, "fake", utime, 0, 700)), 0o644)
	os.WriteFile(filepath.Join(d, "statm"), []byte("10 4 2 0 0 0 0"), 0o644)
	os.WriteFile(filepath.Join(d, "io"), []byte("read_bytes: "+strconv.FormatUint(rd, 10)+"\nwrite_bytes: 0\n"), 0o644)
	os.WriteFile(filepath.Join(d, "cmdline"), []byte("fake\x00--arg\x00"), 0o644)
}

func TestSampleDeltas(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "stat"), []byte("cpu 1 2 3 4 5 6 7 8\nbtime 1000\n"), 0o644)
	p := NewProcs(root, os.Getuid())
	t0 := time.Now()

	fixture(t, root, 500, 100, 0)
	p.Sample(t0)
	fixture(t, root, 500, 150, 2048) // 50 ticks = 0.5 s CPU over 2 s => 25 %
	p.Sample(t0.Add(2 * time.Second))

	got := p.Snapshot()
	if len(got) != 1 {
		t.Fatalf("want 1 proc, got %d", len(got))
	}
	pr := got[0]
	if pr.CPU < 24.9 || pr.CPU > 25.1 {
		t.Errorf("cpu = %v, want 25", pr.CPU)
	}
	if pr.ReadBps != 1024 {
		t.Errorf("readBps = %v, want 1024", pr.ReadBps)
	}
	if pr.RSS != 4*uint64(os.Getpagesize()) || pr.Cmd != "fake --arg" || !pr.Own || pr.Start != 1007 {
		t.Errorf("bad fields: %+v", pr)
	}
}

func TestGuards(t *testing.T) {
	p := NewProcs("/proc", os.Getuid())
	for _, pid := range []int{0, 1, os.Getpid()} {
		if err := p.Signal(pid, "TERM"); !errors.Is(err, ErrRefused) {
			t.Errorf("pid %d: want ErrRefused, got %v", pid, err)
		}
	}
	// a process of another uid: pid 1 is protected, so use a fixture dir owned by us but claim another uid
	other := NewProcs("/proc", os.Getuid()+1)
	if err := other.Signal(os.Getppid(), "TERM"); !errors.Is(err, ErrRefused) {
		t.Errorf("foreign uid: want ErrRefused, got %v", err)
	}
	if err := p.Signal(os.Getppid(), "NOPE"); err == nil {
		t.Error("unknown signal must fail")
	}
	if err := p.Renice(os.Getppid(), 20); err == nil {
		t.Error("nice 20 must fail")
	}
}

func TestSignalAndReniceRealProcess(t *testing.T) {
	cmd := exec.Command("sleep", "60")
	if err := cmd.Start(); err != nil {
		t.Skip(err)
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	defer cmd.Process.Kill()

	p := NewProcs("/proc", os.Getuid())
	state := func() string {
		p.Sample(time.Now())
		for _, pr := range p.Snapshot() {
			if pr.PID == cmd.Process.Pid {
				return pr.State
			}
		}
		return ""
	}
	waitState := func(want string) {
		t.Helper()
		for i := 0; i < 50; i++ {
			if state() == want {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("state never became %s", want)
	}

	if err := p.Signal(cmd.Process.Pid, "STOP"); err != nil {
		t.Fatal(err)
	}
	waitState("T")
	if err := p.Signal(cmd.Process.Pid, "CONT"); err != nil {
		t.Fatal(err)
	}
	waitState("S")
	if err := p.Renice(cmd.Process.Pid, 7); err != nil {
		t.Fatal(err)
	}
	p.Sample(time.Now())
	for _, pr := range p.Snapshot() {
		if pr.PID == cmd.Process.Pid && pr.Nice != 7 {
			t.Errorf("nice = %d, want 7", pr.Nice)
		}
	}
	if err := p.Signal(cmd.Process.Pid, "TERM"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("process did not exit after TERM")
	}
}

func TestSysReader(t *testing.T) {
	root := t.TempDir()
	w := func(s string) { os.WriteFile(filepath.Join(root, "stat"), []byte(s), 0o644) }
	os.WriteFile(filepath.Join(root, "meminfo"), []byte("MemTotal: 1000 kB\nMemAvailable: 400 kB\n"), 0o644)
	os.WriteFile(filepath.Join(root, "loadavg"), []byte("0.5 1.5 2.5 1/100 99\n"), 0o644)
	r := NewSysReader(root)
	w("cpu 100 0 100 800 0 0 0 0 0 0\n")
	r.Read(10)
	w("cpu 150 0 150 900 0 0 0 0 0 0\ncpu0 1 0 0 0\ncpu1 1 0 0 0\ncpu2 1 0 0 0\nintr 5\n") // +100 busy, +100 idle => 50 %
	s := r.Read(10)
	if s.CPU < 49.9 || s.CPU > 50.1 || s.MemUsed != 600*1024 || s.Load[2] != 2.5 || s.Cores != 3 {
		t.Errorf("bad summary %+v", s)
	}
}
