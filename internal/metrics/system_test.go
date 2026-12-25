package metrics

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func put(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for p, s := range files {
		full := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func TestCollectorFixture(t *testing.T) {
	root := t.TempDir()
	proc, sys, etc := filepath.Join(root, "proc"), filepath.Join(root, "sys"), filepath.Join(root, "etc")
	put(t, root, map[string]string{
		"proc/stat":                                      "cpu  100 0 100 800 0 0 0 0 0 0\ncpu0 100 0 100 800 0 0 0 0 0 0\n",
		"proc/meminfo":                                   "MemTotal: 1000 kB\nMemFree: 100 kB\nMemAvailable: 400 kB\nBuffers: 50 kB\nCached: 200 kB\nSReclaimable: 50 kB\nSwapTotal: 200 kB\nSwapFree: 150 kB\n",
		"proc/loadavg":                                   "0.50 0.25 0.10 2/300 999\n",
		"proc/uptime":                                    "3600.5 100\n",
		"proc/net/dev":                                   "Inter-|\n face |\n    lo: 9 0 0 0 0 0 0 0 9 0 0 0 0 0 0 0\n  eth0: 1000 0 0 0 0 0 0 0 2000 0 0 0 0 0 0 0\n  tun0: 5 0 0 0 0 0 0 0 5 0 0 0 0 0 0 0\n  wlp2s0: 5 0 0 0 0 0 0 0 5 0 0 0 0 0 0 0\n",
		"proc/diskstats":                                 "   8 0 sda 1 0 10 0 1 0 20 0 0 0 0\n   8 1 sda1 1 0 10 0 1 0 20 0 0 0 0\n",
		"sys/block/sda/device/x":                         "",
		"sys/class/net/eth0/device/x":                    "",
		"sys/class/net/wlp2s0/device/x":                  "",
		"sys/class/net/wlp2s0/phy80211/x":                "",
		"sys/class/hwmon/hwmon0/name":                    "nvme",
		"sys/class/hwmon/hwmon0/temp1_input":             "70000",
		"sys/class/hwmon/hwmon1/name":                    "coretemp",
		"sys/class/hwmon/hwmon1/temp1_input":             "45000",
		"sys/class/hwmon/hwmon1/temp1_label":             "Package id 0",
		"sys/class/hwmon/hwmon1/temp1_crit":              "100000",
		"sys/class/hwmon/hwmon1/temp2_input":             "50000",
		"sys/class/hwmon/hwmon1/temp2_label":             "Core 8",
		"sys/devices/system/cpu/cpu0/topology/core_id":   "0",
		"sys/devices/system/cpu/cpu6/topology/core_id":   "8",
		"sys/devices/system/cpu/cpu7/topology/core_id":   "8",
		"sys/devices/cpu_core/cpus":                      "0-5",
		"sys/devices/cpu_atom/cpus":                      "6-7,9",
		"sys/class/power_supply/AC/type":                 "Mains",
		"sys/class/power_supply/AC/online":               "1",
		"sys/class/power_supply/BAT0/energy_now":         "40000000",
		"sys/class/power_supply/BAT0/energy_full":        "50000000",
		"sys/class/power_supply/BAT0/energy_full_design": "60000000",
		"sys/class/power_supply/BAT0/cycle_count":        "55",
		"sys/class/power_supply/BAT0/type":               "Battery",
		"sys/class/power_supply/BAT0/capacity":           "80",
		"sys/class/power_supply/BAT0/status":             "Discharging",
		"sys/class/power_supply/BAT0/power_now":          "7500000",
		"etc/os-release":                                 "NAME=X\nPRETTY_NAME=\"Test OS 1\"\n",
	})
	c := NewCollector(proc, sys, etc)
	t0 := time.UnixMilli(1_000_000)
	c.Sample(t0)

	put(t, root, map[string]string{
		// +60 user, +10 nice, +20 system, +100 idle, +10 iowait: total 200
		"proc/stat":      "cpu  160 10 120 900 10 0 0 0 0 0\ncpu0 160 10 120 900 10 0 0 0 0 0\n",
		"proc/net/dev":   "  eth0: 3000 0 0 0 0 0 0 0 6000 0 0 0 0 0 0 0\n  tun0: 105 0 0 0 0 0 0 0 5 0 0 0 0 0 0 0\n  wlp2s0: 5 0 0 0 0 0 0 0 5 0 0 0 0 0 0 0\n",
		"proc/diskstats": "   8 0 sda 1 0 14 0 1 0 28 0 0 0 0\n",
	})
	c.Sample(t0.Add(2 * time.Second))
	d := c.Snapshot()

	if !near(d.CPU.User, 35) || !near(d.CPU.System, 10) || !near(d.CPU.IOWait, 5) || !near(d.CPU.Busy, 45) || len(d.CPU.PerCore) != 1 {
		t.Errorf("cpu: %+v", d.CPU)
	}
	if d.Mem.Used != 600*1024 || d.Mem.Cache != 300*1024 || d.Mem.Used+d.Mem.Cache+d.Mem.Free != d.Mem.Total || d.Mem.SwapUsed != 50*1024 {
		t.Errorf("mem: %+v", d.Mem)
	}
	if d.Load[0] != 0.5 || d.Tasks != [2]int{2, 300} || d.Host.OS != "Test OS 1" || d.Host.Uptime != 3600.5 {
		t.Errorf("load/host: %v %v %+v", d.Load, d.Tasks, d.Host)
	}
	if len(d.Net) != 3 || d.Net[0].Name != "eth0" || d.Net[0].In != 1000 || d.Net[0].Out != 2000 || d.Net[0].Virtual || !d.Net[1].Virtual || d.Net[0].WiFi || !d.Net[2].WiFi {
		t.Errorf("net: %+v", d.Net)
	}
	if len(d.DiskIO) != 1 || d.DiskIO[0].In != 4*512/2 || d.DiskIO[0].Out != 8*512/2 {
		t.Errorf("diskIO (partitions must be skipped): %+v", d.DiskIO)
	}
	if d.CPUTemp != 45 || len(d.Temps) != 3 || d.Temps[1].Crit != 100 || d.Temps[1].Label != "Package id 0" ||
		fmt.Sprint(d.Temps[2].CPUs) != "[6 7]" || d.Temps[2].Kind != "E" {
		t.Errorf("temps: cpu %v %+v", d.CPUTemp, d.Temps)
	}
	if len(d.Battery) != 1 || d.Battery[0].Percent != 80 || d.Battery[0].Watts != 7.5 ||
		d.Battery[0].Wh != 40 || d.Battery[0].FullWh != 50 || d.Battery[0].DesignWh != 60 || d.Battery[0].Cycles != 55 || !d.Battery[0].AC {
		t.Errorf("battery: %+v", d.Battery)
	}

	h := c.History(t0.UnixMilli())
	// virtual interfaces (tun0) stay out of the history total
	if len(h) != 1 || !near(h[0].CPU, 45) || h[0].Rx != 1000 || !near(h[0].Mem, 60) || !near(h[0].Swap, 25) {
		t.Errorf("history: %+v", h)
	}
	if len(c.History(0)) != 2 {
		t.Error("History(0) must return every point")
	}
	if b, _ := json.Marshal(c.History(time.Now().UnixMilli())); string(b) != "[]" {
		t.Errorf("History with no new points must encode as [], got %s", b)
	}
}

// The page treats a JSON null list as a failed poll, so a host with no disks, sensors or processes must still send [].
func TestCollectorEmptyHostHasNoNull(t *testing.T) {
	root := t.TempDir()
	c := NewCollector(filepath.Join(root, "proc"), filepath.Join(root, "sys"), filepath.Join(root, "etc"))
	c.Sample(time.UnixMilli(1_000_000))
	c.Sample(time.UnixMilli(1_002_000))
	b, _ := json.Marshal(map[string]any{"now": c.Snapshot(), "top": Top(nil, 5)})
	if strings.Contains(string(b), "null") {
		t.Errorf("null in dashboard JSON: %s", b)
	}
}

func TestCollectorRealProc(t *testing.T) {
	if _, err := os.Stat("/proc/stat"); err != nil {
		t.Skip("no /proc")
	}
	c := NewCollector("/proc", "/sys", "/etc")
	c.Sample(time.Now())
	c.Sample(time.Now().Add(time.Second))
	d := c.Snapshot()
	if d.Mem.Total == 0 || len(d.CPU.PerCore) == 0 || d.Host.Kernel == "" || d.CPU.Busy < 0 {
		t.Fatalf("real /proc: %+v", d)
	}
}
