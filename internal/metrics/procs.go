package metrics

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// clockTick is the kernel's USER_HZ. shortcut: hardcoded 100 (getconf CLK_TCK on the
// Fedora dev machine; not checked elsewhere), read it with sysconf if a target differs.
const clockTick = 100

// Proc is one row of the process table. Rates are -1 when /proc/<pid>/io is not readable.
type Proc struct {
	PID      int     `json:"pid"`
	PPID     int     `json:"ppid"`
	Name     string  `json:"name"`
	Cmd      string  `json:"cmd"` // only filled for processes of the server's own user
	User     string  `json:"user"`
	UID      int     `json:"uid"`
	State    string  `json:"state"`
	Threads  int     `json:"threads"`
	Nice     int     `json:"nice"`
	CPU      float64 `json:"cpu"` // percent of one core, like top in Irix mode (man top)
	RSS      uint64  `json:"rss"`
	Shared   uint64  `json:"shared"`
	ReadBps  float64 `json:"readBps"`
	WriteBps float64 `json:"writeBps"`
	Start    int64   `json:"start"` // unix seconds
	Own      bool    `json:"own"`   // owned by the user the server runs as
}

type stat struct {
	state                    string
	ppid, nice, threads      int
	utime, stime, startTicks uint64
}

// parseStat reads /proc/<pid>/stat. The name sits in parentheses and may contain
// spaces and ")", so the split happens after the LAST ")".
func parseStat(b []byte) (name string, s stat, err error) {
	open, end := bytes.IndexByte(b, '('), bytes.LastIndexByte(b, ')')
	if open < 0 || end < open {
		return "", s, errors.New("stat: no (name)")
	}
	f := strings.Fields(string(b[end+1:]))
	if len(f) < 20 {
		return "", s, fmt.Errorf("stat: %d fields after name, need 20", len(f))
	}
	n := func(i int) (int, error) { return strconv.Atoi(f[i]) }
	u := func(i int) (uint64, error) { return strconv.ParseUint(f[i], 10, 64) }
	s.state = f[0]
	var e [6]error
	s.ppid, e[0] = n(1)
	s.utime, e[1] = u(11)
	s.stime, e[2] = u(12)
	s.nice, e[3] = n(16)
	s.threads, e[4] = n(17)
	s.startTicks, e[5] = u(19)
	return string(b[open+1 : end]), s, errors.Join(e[:]...)
}

type sample struct {
	ticks      uint64
	rd, wr     uint64
	rdOK       bool
	at         time.Time
	startTicks uint64 // detects PID reuse
}

// Procs samples a /proc-like tree. root is injectable so tests can use fixtures.
type Procs struct {
	root   string
	ownUID int
	pageSz uint64
	mu     sync.Mutex
	prev   map[int]sample
	snap   []Proc
	users  map[int]string
	boot   int64
}

func NewProcs(root string, ownUID int) *Procs {
	return &Procs{root: root, ownUID: ownUID, pageSz: uint64(os.Getpagesize()), prev: map[int]sample{}, users: map[int]string{}}
}

func (p *Procs) userName(uid int) string {
	if n, ok := p.users[uid]; ok {
		return n
	}
	n := strconv.Itoa(uid)
	if u, err := user.LookupId(n); err == nil {
		n = u.Username
	}
	p.users[uid] = n
	return n
}

func (p *Procs) bootTime() int64 {
	if p.boot != 0 {
		return p.boot
	}
	b, _ := os.ReadFile(filepath.Join(p.root, "stat"))
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(l, "btime "); ok {
			p.boot, _ = strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		}
	}
	return p.boot
}

func readIO(dir string) (rd, wr uint64, ok bool) {
	b, err := os.ReadFile(filepath.Join(dir, "io"))
	if err != nil {
		return 0, 0, false
	}
	for _, l := range strings.Split(string(b), "\n") {
		if v, found := strings.CutPrefix(l, "read_bytes: "); found {
			rd, _ = strconv.ParseUint(v, 10, 64)
		} else if v, found := strings.CutPrefix(l, "write_bytes: "); found {
			wr, _ = strconv.ParseUint(v, 10, 64)
		}
	}
	return rd, wr, true
}

// Sample reads every process once. A process that vanishes mid-read is skipped, not an error.
func (p *Procs) Sample(now time.Time) {
	ents, _ := os.ReadDir(p.root)
	p.mu.Lock()
	defer p.mu.Unlock()
	next := make(map[int]sample, len(p.prev))
	out := make([]Proc, 0, len(ents))
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || !e.IsDir() {
			continue
		}
		dir := filepath.Join(p.root, e.Name())
		raw, err := os.ReadFile(filepath.Join(dir, "stat"))
		if err != nil {
			continue
		}
		name, st, err := parseStat(raw)
		if err != nil {
			continue
		}
		fi, err := os.Stat(dir)
		if err != nil {
			continue
		}
		uid := -1
		if sys, ok := fi.Sys().(*syscall.Stat_t); ok {
			uid = int(sys.Uid)
		}
		pr := Proc{PID: pid, PPID: st.ppid, Name: name, User: p.userName(uid), UID: uid, State: st.state,
			Threads: st.threads, Nice: st.nice, ReadBps: -1, WriteBps: -1, Own: uid == p.ownUID,
			Start: p.bootTime() + int64(st.startTicks/clockTick)}
		if sm, err := os.ReadFile(filepath.Join(dir, "statm")); err == nil {
			if f := strings.Fields(string(sm)); len(f) >= 3 {
				rss, _ := strconv.ParseUint(f[1], 10, 64)
				sh, _ := strconv.ParseUint(f[2], 10, 64)
				pr.RSS, pr.Shared = rss*p.pageSz, sh*p.pageSz
			}
		}
		if pr.Own {
			if c, err := os.ReadFile(filepath.Join(dir, "cmdline")); err == nil {
				pr.Cmd = strings.TrimSpace(strings.ReplaceAll(string(c), "\x00", " "))
			}
		}
		cur := sample{ticks: st.utime + st.stime, at: now, startTicks: st.startTicks}
		cur.rd, cur.wr, cur.rdOK = readIO(dir)
		if old, ok := p.prev[pid]; ok && old.startTicks == cur.startTicks {
			if dt := now.Sub(old.at).Seconds(); dt > 0 {
				pr.CPU = float64(cur.ticks-old.ticks) / clockTick / dt * 100
				if cur.rdOK && old.rdOK {
					pr.ReadBps, pr.WriteBps = float64(cur.rd-old.rd)/dt, float64(cur.wr-old.wr)/dt
				}
			}
		}
		next[pid] = cur
		out = append(out, pr)
	}
	p.prev, p.snap = next, out
}

// Snapshot returns a copy of the last sample.
func (p *Procs) Snapshot() []Proc {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]Proc(nil), p.snap...)
}

// Run samples every interval until ctx ends. The first sample happens at once, so the table is never empty.
func (p *Procs) Run(ctx context.Context, every time.Duration) {
	p.Sample(time.Now())
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			p.Sample(now)
		}
	}
}
