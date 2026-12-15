package metrics

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

// Summary is the header strip of the Processes tab.
type Summary struct {
	CPU      float64    `json:"cpu"` // percent of all cores, 0-100
	MemUsed  uint64     `json:"memUsed"`
	MemTotal uint64     `json:"memTotal"`
	Load     [3]float64 `json:"load"`
	Procs    int        `json:"procs"`
	Cores    int        `json:"cores"`
}

// SysReader computes the system-wide CPU percent from /proc/stat deltas.
type SysReader struct {
	root      string
	mu        sync.Mutex
	busy, tot uint64
	have      bool
}

func NewSysReader(root string) *SysReader { return &SysReader{root: root} }

// Read returns the summary; CPU is 0 on the first call (no previous sample).
func (s *SysReader) Read(procs int) Summary {
	s.mu.Lock()
	defer s.mu.Unlock()
	sum := Summary{Procs: procs, Cores: runtime.NumCPU()}

	if b, err := os.ReadFile(filepath.Join(s.root, "stat")); err == nil {
		line, rest, _ := strings.Cut(string(b), "\n")
		// Count cpuN lines: runtime.NumCPU only sees the CPUs this process may run on.
		n := 0
		for _, l := range strings.Split(rest, "\n") {
			if strings.HasPrefix(l, "cpu") {
				n++
			}
		}
		if n > 0 {
			sum.Cores = n
		}
		f := strings.Fields(line)
		if len(f) > 5 && f[0] == "cpu" {
			var tot, idle uint64
			for i, v := range f[1:] {
				n, _ := strconv.ParseUint(v, 10, 64)
				if i >= 8 { // guest columns left out on the understanding that user/nice already count them; not checked in the kernel source
					break
				}
				tot += n
				if i == 3 || i == 4 { // idle, iowait
					idle += n
				}
			}
			busy := tot - idle
			if s.have && tot > s.tot {
				sum.CPU = float64(busy-s.busy) / float64(tot-s.tot) * 100
			}
			s.busy, s.tot, s.have = busy, tot, true
		}
	}

	if b, err := os.ReadFile(filepath.Join(s.root, "meminfo")); err == nil {
		var avail uint64
		for _, l := range strings.Split(string(b), "\n") {
			f := strings.Fields(l)
			if len(f) < 2 {
				continue
			}
			kb, _ := strconv.ParseUint(f[1], 10, 64)
			switch f[0] {
			case "MemTotal:":
				sum.MemTotal = kb * 1024
			case "MemAvailable:":
				avail = kb * 1024
			}
		}
		if sum.MemTotal >= avail {
			sum.MemUsed = sum.MemTotal - avail
		}
	}

	if b, err := os.ReadFile(filepath.Join(s.root, "loadavg")); err == nil {
		f := strings.Fields(string(b))
		for i := 0; i < 3 && i < len(f); i++ {
			sum.Load[i], _ = strconv.ParseFloat(f[i], 64)
		}
	}
	return sum
}
