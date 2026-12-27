package metrics

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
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

// SysReader reads the numbers that need no earlier sample. The CPU percent comes from Collector, which samples at a fixed pace.
type SysReader struct{ root string }

func NewSysReader(root string) *SysReader { return &SysReader{root: root} }

// Read returns the summary without the CPU percent.
func (s *SysReader) Read(procs int) Summary {
	sum := Summary{Procs: procs, Cores: runtime.NumCPU()}

	if b, err := os.ReadFile(filepath.Join(s.root, "stat")); err == nil {
		// Count cpuN lines: runtime.NumCPU only sees the CPUs this process may run on.
		n := 0
		for _, l := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(l, "cpu") && !strings.HasPrefix(l, "cpu ") {
				n++
			}
		}
		if n > 0 {
			sum.Cores = n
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
