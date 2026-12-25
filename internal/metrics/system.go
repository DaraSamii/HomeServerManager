package metrics

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Dash is one dashboard sample. Rates are bytes per second; percentages are 0-100.
type Dash struct {
	Time    int64      `json:"time"`
	Host    Host       `json:"host"`
	CPU     CPU        `json:"cpu"`
	Mem     Mem        `json:"mem"`
	Load    [3]float64 `json:"load"`
	Tasks   [2]int     `json:"tasks"` // running, total (threads), from /proc/loadavg
	Disks   []Disk     `json:"disks"`
	DiskIO  []IO       `json:"diskIO"`
	Net     []IO       `json:"net"`
	Temps   []Temp     `json:"temps"`
	CPUTemp float64    `json:"cpuTemp"` // 0 when no sensor is found
	Battery []Battery  `json:"battery"`
}

type Host struct {
	Name   string  `json:"name"`
	OS     string  `json:"os"`
	Kernel string  `json:"kernel"`
	Uptime float64 `json:"uptime"` // seconds
	Boot   int64   `json:"boot"`   // unix seconds
}

type CPU struct {
	Model   string    `json:"model"`
	MHz     float64   `json:"mhz"`
	User    float64   `json:"user"`   // user + nice
	System  float64   `json:"system"` // system + irq + softirq
	IOWait  float64   `json:"iowait"`
	Steal   float64   `json:"steal"`
	Busy    float64   `json:"busy"`
	PerCore []float64 `json:"perCore"` // busy % per logical CPU
}

type Mem struct {
	Total     uint64 `json:"total"`
	Used      uint64 `json:"used"` // Total - Available
	Available uint64 `json:"available"`
	Cache     uint64 `json:"cache"` // MemAvailable - MemFree: cache the kernel can reclaim, so Used + Cache + Free = Total
	Free      uint64 `json:"free"`
	SwapTotal uint64 `json:"swapTotal"`
	SwapUsed  uint64 `json:"swapUsed"`
}

type Disk struct {
	Mount string `json:"mount"`
	Dev   string `json:"dev"`
	FS    string `json:"fs"`
	Total uint64 `json:"total"`
	Used  uint64 `json:"used"`
	Free  uint64 `json:"free"` // available to unprivileged users
}

// IO is a disk or network interface: In is read or received, Out is written or sent.
type IO struct {
	Name     string  `json:"name"`
	In       float64 `json:"in"`
	Out      float64 `json:"out"`
	InTotal  uint64  `json:"inTotal"`
	OutTotal uint64  `json:"outTotal"`
	Virtual  bool    `json:"virtual,omitempty"` // network only: no backing device in /sys
	WiFi     bool    `json:"wifi,omitempty"`    // network only: a wireless card
}

type Temp struct {
	Chip  string  `json:"chip"`
	Label string  `json:"label"`
	C     float64 `json:"c"`
	Crit  float64 `json:"crit,omitempty"`
	// coretemp "Core N" only: N is a hardware core id with gaps, so name the logical CPUs on that core and their type
	CPUs []int  `json:"cpus,omitempty"`
	Kind string `json:"kind,omitempty"` // P, E or LP-E on Intel hybrid CPUs
}

type Battery struct {
	Name     string  `json:"name"`
	Percent  float64 `json:"percent"`
	Status   string  `json:"status"`
	Watts    float64 `json:"watts,omitempty"`
	Wh       float64 `json:"wh,omitempty"`     // energy now
	FullWh   float64 `json:"fullWh,omitempty"` // energy when full today
	DesignWh float64 `json:"designWh,omitempty"`
	Cycles   int     `json:"cycles,omitempty"`
	AC       bool    `json:"ac"` // any mains adapter online
}

// Point is one history sample for the dashboard line charts.
type Point struct {
	T    int64   `json:"t"`
	CPU  float64 `json:"cpu"`
	Mem  float64 `json:"mem"`  // percent
	Swap float64 `json:"swap"` // percent
	Temp float64 `json:"temp"`
	Rx   float64 `json:"rx"`
	Tx   float64 `json:"tx"`
	Rd   float64 `json:"rd"`
	Wr   float64 `json:"wr"`
}

// shortcut: 1 h of history in memory, lost on restart; PLAN.md asks for 24 h, add downsampled storage then.
const historyLen = 1800

// Collector samples the dashboard data. proc, sys and etc are the roots of /proc, /sys and /etc (fixtures in tests).
type Collector struct {
	proc, sys, etc string

	mu      sync.Mutex
	last    Dash
	hist    []Point
	prevCPU [][8]uint64 // index 0 is the "cpu" total line
	prevIO  map[string][2]uint64
	prevT   time.Time
}

func NewCollector(proc, sys, etc string) *Collector {
	return &Collector{proc: proc, sys: sys, etc: etc, prevIO: map[string][2]uint64{}}
}

// Run samples at once and then every interval until ctx ends.
func (c *Collector) Run(ctx context.Context, every time.Duration) {
	c.Sample(time.Now())
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			c.Sample(now)
		}
	}
}

// Snapshot returns the latest sample.
func (c *Collector) Snapshot() Dash {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.last
}

// History returns the points newer than since (unix ms), so the page only fetches what it lacks.
func (c *Collector) History(since int64) []Point {
	c.mu.Lock()
	defer c.mu.Unlock()
	i := sort.Search(len(c.hist), func(i int) bool { return c.hist[i].T > since })
	// never nil: the page reads JSON null as a failed poll and shows Offline
	return append([]Point{}, c.hist[i:]...)
}

// Sample reads every source once. Rates are 0 on the first call.
func (c *Collector) Sample(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	dt := now.Sub(c.prevT).Seconds()
	if c.prevT.IsZero() || dt <= 0 {
		dt = 0
	}
	d := Dash{Time: now.UnixMilli()}
	d.Host = c.host(now)
	d.CPU = c.cpu()
	d.Mem = c.mem()
	d.Load, d.Tasks = c.loadavg()
	d.Disks = c.disks()
	d.DiskIO = c.diskIO(dt)
	d.Net = c.net(dt)
	d.Temps, d.CPUTemp = c.temps()
	d.Battery = c.battery()
	c.prevT, c.last = now, d

	p := Point{T: d.Time, CPU: d.CPU.Busy, Temp: d.CPUTemp}
	if d.Mem.Total > 0 {
		p.Mem = float64(d.Mem.Used) / float64(d.Mem.Total) * 100
	}
	if d.Mem.SwapTotal > 0 {
		p.Swap = float64(d.Mem.SwapUsed) / float64(d.Mem.SwapTotal) * 100
	}
	for _, n := range d.Net {
		if !n.Virtual {
			p.Rx += n.In
			p.Tx += n.Out
		}
	}
	for _, io := range d.DiskIO {
		p.Rd += io.In
		p.Wr += io.Out
	}
	c.hist = append(c.hist, p)
	if len(c.hist) > historyLen {
		c.hist = append(c.hist[:0:0], c.hist[len(c.hist)-historyLen:]...)
	}
}

func (c *Collector) read(parts ...string) string {
	b, _ := os.ReadFile(filepath.Join(parts...))
	return strings.TrimSpace(string(b))
}

func (c *Collector) host(now time.Time) Host {
	h := Host{Kernel: c.read(c.proc, "sys/kernel/osrelease")}
	h.Name, _ = os.Hostname()
	if f := strings.Fields(c.read(c.proc, "uptime")); len(f) > 0 {
		h.Uptime, _ = strconv.ParseFloat(f[0], 64)
		h.Boot = now.Unix() - int64(h.Uptime)
	}
	for _, l := range strings.Split(c.read(c.etc, "os-release"), "\n") {
		if v, ok := strings.CutPrefix(l, "PRETTY_NAME="); ok {
			h.OS = strings.Trim(v, `"'`)
		}
	}
	return h
}

// cpu reads /proc/stat: user nice system idle iowait irq softirq steal (guest columns left out, assuming user already counts them; not checked in the kernel source).
func (c *Collector) cpu() CPU {
	var out CPU
	var cur [][8]uint64
	for _, l := range strings.Split(c.read(c.proc, "stat"), "\n") {
		f := strings.Fields(l)
		if len(f) < 9 || !strings.HasPrefix(f[0], "cpu") {
			continue
		}
		var v [8]uint64
		for i := range v {
			v[i], _ = strconv.ParseUint(f[i+1], 10, 64)
		}
		cur = append(cur, v)
	}
	out.PerCore = []float64{}
	if len(c.prevCPU) == len(cur) {
		for i, v := range cur {
			var d [8]float64
			var tot float64
			for j := range v {
				if v[j] >= c.prevCPU[i][j] {
					d[j] = float64(v[j] - c.prevCPU[i][j])
				}
				tot += d[j]
			}
			if tot == 0 {
				if i > 0 {
					out.PerCore = append(out.PerCore, 0)
				}
				continue
			}
			busy := (tot - d[3] - d[4]) / tot * 100
			if i == 0 {
				out.User = (d[0] + d[1]) / tot * 100
				out.System = (d[2] + d[5] + d[6]) / tot * 100
				out.IOWait = d[4] / tot * 100
				out.Steal = d[7] / tot * 100
				out.Busy = busy
			} else {
				out.PerCore = append(out.PerCore, busy)
			}
		}
	} else if len(cur) > 1 {
		out.PerCore = make([]float64, len(cur)-1)
	}
	c.prevCPU = cur

	var mhz float64
	var n int
	for _, l := range strings.Split(c.read(c.proc, "cpuinfo"), "\n") {
		k, v, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		switch strings.TrimSpace(k) {
		case "model name":
			if out.Model == "" {
				out.Model = strings.TrimSpace(v)
			}
		case "cpu MHz":
			f, _ := strconv.ParseFloat(strings.TrimSpace(v), 64)
			mhz += f
			n++
		}
	}
	if n > 0 {
		out.MHz = mhz / float64(n)
	}
	return out
}

func (c *Collector) mem() Mem {
	kv := map[string]uint64{}
	for _, l := range strings.Split(c.read(c.proc, "meminfo"), "\n") {
		f := strings.Fields(l)
		if len(f) >= 2 {
			n, _ := strconv.ParseUint(f[1], 10, 64)
			kv[strings.TrimSuffix(f[0], ":")] = n * 1024
		}
	}
	// Buffers + Cached also counts shared memory (tmpfs), which is not freeable, so the parts would overlap; split Total instead.
	m := Mem{Total: kv["MemTotal"], Available: kv["MemAvailable"], Free: kv["MemFree"], SwapTotal: kv["SwapTotal"]}
	if m.Total >= m.Available {
		m.Used = m.Total - m.Available
	}
	if m.Available >= m.Free {
		m.Cache = m.Available - m.Free
	}
	if kv["SwapTotal"] >= kv["SwapFree"] {
		m.SwapUsed = kv["SwapTotal"] - kv["SwapFree"]
	}
	return m
}

func (c *Collector) loadavg() (l [3]float64, t [2]int) {
	f := strings.Fields(c.read(c.proc, "loadavg"))
	for i := 0; i < 3 && i < len(f); i++ {
		l[i], _ = strconv.ParseFloat(f[i], 64)
	}
	if len(f) > 3 {
		r, tot, _ := strings.Cut(f[3], "/")
		t[0], _ = strconv.Atoi(r)
		t[1], _ = strconv.Atoi(tot)
	}
	return
}

// realFS lists the filesystems that hold user data; tmpfs, proc, cgroup, overlay and the like are left out.
var realFS = map[string]bool{"ext2": true, "ext3": true, "ext4": true, "xfs": true, "btrfs": true, "zfs": true, "f2fs": true,
	"vfat": true, "exfat": true, "ntfs": true, "ntfs3": true, "fuseblk": true, "nfs": true, "nfs4": true, "cifs": true, "bcachefs": true}

func (c *Collector) disks() []Disk {
	out := []Disk{} // never nil: the page reads JSON null as a failed poll
	seen := map[string]bool{}
	for _, l := range strings.Split(c.read(c.proc, "mounts"), "\n") {
		f := strings.Fields(l)
		if len(f) < 3 || !realFS[f[2]] || seen[f[0]] { // one row per device: btrfs subvolumes mount the same device many times
			continue
		}
		mount := strings.ReplaceAll(f[1], `\040`, " ")
		var st syscall.Statfs_t
		if syscall.Statfs(mount, &st) != nil || st.Blocks == 0 {
			continue
		}
		seen[f[0]] = true
		bs := uint64(st.Bsize)
		out = append(out, Disk{Mount: mount, Dev: f[0], FS: f[2], Total: st.Blocks * bs, Used: (st.Blocks - st.Bfree) * bs, Free: st.Bavail * bs})
	}
	return out
}

// rates turns cumulative counters into per-second rates, keyed by prefix+name.
func (c *Collector) rates(key string, in, out uint64, dt float64) (float64, float64) {
	p, ok := c.prevIO[key]
	c.prevIO[key] = [2]uint64{in, out}
	if !ok || dt == 0 || in < p[0] || out < p[1] {
		return 0, 0
	}
	return float64(in-p[0]) / dt, float64(out-p[1]) / dt
}

// diskIO reads /proc/diskstats for whole physical disks only (those with /sys/block/X/device), so partitions
// and device-mapper layers are not counted twice. Sectors are 512 bytes in this file.
func (c *Collector) diskIO(dt float64) []IO {
	out := []IO{} // never nil: the page reads JSON null as a failed poll
	for _, l := range strings.Split(c.read(c.proc, "diskstats"), "\n") {
		f := strings.Fields(l)
		if len(f) < 10 {
			continue
		}
		if _, err := os.Stat(filepath.Join(c.sys, "block", f[2], "device")); err != nil {
			continue
		}
		rd, _ := strconv.ParseUint(f[5], 10, 64)
		wr, _ := strconv.ParseUint(f[9], 10, 64)
		io := IO{Name: f[2], InTotal: rd * 512, OutTotal: wr * 512}
		io.In, io.Out = c.rates("d:"+f[2], io.InTotal, io.OutTotal, dt)
		out = append(out, io)
	}
	return out
}

func (c *Collector) net(dt float64) []IO {
	out := []IO{} // never nil: the page reads JSON null as a failed poll
	for _, l := range strings.Split(c.read(c.proc, "net/dev"), "\n") {
		name, rest, ok := strings.Cut(l, ":")
		name = strings.TrimSpace(name)
		f := strings.Fields(rest)
		if !ok || name == "lo" || len(f) < 9 {
			continue
		}
		rx, _ := strconv.ParseUint(f[0], 10, 64)
		tx, _ := strconv.ParseUint(f[8], 10, 64)
		io := IO{Name: name, InTotal: rx, OutTotal: tx}
		if _, err := os.Stat(filepath.Join(c.sys, "class/net", name, "device")); err != nil {
			io.Virtual = true
		}
		if _, err := os.Stat(filepath.Join(c.sys, "class/net", name, "phy80211")); err == nil {
			io.WiFi = true
		}
		io.In, io.Out = c.rates("n:"+name, rx, tx, dt)
		out = append(out, io)
	}
	return out
}

// cpuChips are hwmon driver names that report the CPU package; the first match sets CPUTemp.
var cpuChips = map[string]bool{"coretemp": true, "k10temp": true, "zenpower": true, "cpu_thermal": true, "soc_thermal": true}

func (c *Collector) temps() ([]Temp, float64) {
	out := []Temp{} // never nil: the page reads JSON null as a failed poll
	var cpu, max float64
	cores := c.coreCPUs()
	dirs, _ := filepath.Glob(filepath.Join(c.sys, "class/hwmon/hwmon*"))
	for _, d := range dirs {
		chip := c.read(d, "name")
		inputs, _ := filepath.Glob(filepath.Join(d, "temp*_input"))
		sort.Strings(inputs)
		for _, in := range inputs {
			base := strings.TrimSuffix(in, "_input")
			v, err := strconv.ParseFloat(c.read(in), 64)
			if err != nil || v <= 0 {
				continue
			}
			t := Temp{Chip: chip, Label: c.read(base + "_label"), C: v / 1000}
			if cr, err := strconv.ParseFloat(c.read(base+"_crit"), 64); err == nil {
				t.Crit = cr / 1000
			}
			if t.Label == "" {
				t.Label = strings.TrimPrefix(filepath.Base(base), "temp")
			}
			if id, ok := strings.CutPrefix(t.Label, "Core "); ok && chip == "coretemp" {
				t.CPUs, t.Kind = cores[id].cpus, cores[id].kind
			}
			out = append(out, t)
			if cpuChips[chip] && cpu == 0 {
				cpu = t.C
			}
			if t.C > max {
				max = t.C
			}
		}
	}
	if cpu == 0 {
		cpu = max
	}
	return out, cpu
}

type coreInfo struct {
	cpus []int
	kind string
}

// coreCPUs maps a topology core_id to its logical CPUs, and on hybrid Intel CPUs to the core type the kernel's PMU lists give.
// shortcut: assumes one CPU package (core ids repeat per package); key by package id too when a 2-socket server turns up.
func (c *Collector) coreCPUs() map[string]coreInfo {
	kind := map[int]string{}
	for dir, k := range map[string]string{"cpu_core": "P", "cpu_atom": "E", "cpu_lowpower": "LP-E"} {
		for _, n := range cpuList(c.read(c.sys, "devices", dir, "cpus")) {
			kind[n] = k
		}
	}
	out := map[string]coreInfo{}
	dirs, _ := filepath.Glob(filepath.Join(c.sys, "devices/system/cpu/cpu[0-9]*"))
	for _, d := range dirs {
		n, err := strconv.Atoi(strings.TrimPrefix(filepath.Base(d), "cpu"))
		id := c.read(d, "topology/core_id")
		if err != nil || id == "" {
			continue
		}
		ci := out[id]
		ci.cpus = append(ci.cpus, n)
		if ci.kind == "" {
			ci.kind = kind[n]
		}
		out[id] = ci
	}
	for _, ci := range out {
		sort.Ints(ci.cpus)
	}
	return out
}

// cpuList parses the kernel's CPU list format, e.g. "0-5,8,10-11".
func cpuList(s string) []int {
	var out []int
	for _, part := range strings.Split(s, ",") {
		a, b, rng := strings.Cut(part, "-")
		lo, err := strconv.Atoi(a)
		if err != nil {
			continue
		}
		hi := lo
		if rng {
			if hi, err = strconv.Atoi(b); err != nil {
				continue
			}
		}
		for n := lo; n <= hi; n++ {
			out = append(out, n)
		}
	}
	return out
}

func (c *Collector) battery() []Battery {
	out := []Battery{} // never nil: the page reads JSON null as a failed poll
	dirs, _ := filepath.Glob(filepath.Join(c.sys, "class/power_supply/*"))
	ac := false
	for _, d := range dirs {
		if c.read(d, "type") == "Mains" && c.read(d, "online") == "1" {
			ac = true
		}
	}
	// shortcut: reads energy_* (µWh) only; batteries that report charge_* (µAh) show no Wh, add a voltage conversion when one turns up.
	wh := func(d, f string) float64 { v, _ := strconv.ParseFloat(c.read(d, f), 64); return v / 1e6 }
	for _, d := range dirs {
		if c.read(d, "type") != "Battery" {
			continue
		}
		b := Battery{Name: filepath.Base(d), Status: c.read(d, "status")}
		b.Percent, _ = strconv.ParseFloat(c.read(d, "capacity"), 64)
		if p, err := strconv.ParseFloat(c.read(d, "power_now"), 64); err == nil {
			b.Watts = p / 1e6
		} else if i, err := strconv.ParseFloat(c.read(d, "current_now"), 64); err == nil {
			v, _ := strconv.ParseFloat(c.read(d, "voltage_now"), 64)
			b.Watts = i * v / 1e12
		}
		b.Wh, b.FullWh, b.DesignWh, b.AC = wh(d, "energy_now"), wh(d, "energy_full"), wh(d, "energy_full_design"), ac
		b.Cycles, _ = strconv.Atoi(c.read(d, "cycle_count"))
		out = append(out, b)
	}
	return out
}

// Top returns the n busiest processes by CPU, then the n largest by memory, for the dashboard.
func Top(ps []Proc, n int) map[string][]Proc {
	byCPU := append([]Proc{}, ps...)
	sort.Slice(byCPU, func(i, j int) bool { return byCPU[i].CPU > byCPU[j].CPU })
	byMem := append([]Proc{}, ps...)
	sort.Slice(byMem, func(i, j int) bool { return byMem[i].RSS > byMem[j].RSS })
	return map[string][]Proc{"cpu": byCPU[:min(n, len(byCPU))], "mem": byMem[:min(n, len(byMem))]}
}
