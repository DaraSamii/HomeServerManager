package metrics

import (
	"net/netip"
	"os"
	"reflect"
	"testing"
	"time"
)

func TestWatcherChanges(t *testing.T) {
	w := NewWatcher(t.TempDir(), nil, nil)
	web, db := Port{Proto: "tcp", Port: 80, Program: "web", Scope: "all"}, Port{Proto: "tcp", Port: 5432, Program: "db", Scope: "local"}
	look := func(ps []Port, err string) int {
		w.changes(Network{Ports: ps, PortsErr: err, VPNErr: "no", Firewall: Firewall{State: "unknown"}}, 1)
		return len(w.h.Changes)
	}
	alt := Port{Proto: "tcp", Port: 8080, Program: "alt", Scope: "all"}
	for i, s := range []struct {
		ports []Port
		err   string
		want  int
	}{
		{[]Port{web, db}, "", 0},  // the first look is no change
		{[]Port{web, alt}, "", 1}, // opened; the local port does not count
		{nil, "failed", 1},        // not read: nothing is gone
		{[]Port{alt}, "", 1},      // missed once: may be a restart
		{[]Port{web, alt}, "", 1}, // it was
		{[]Port{alt}, "", 1},      // missed again, counted from the start
		{[]Port{alt}, "", 2},      // twice in a row: gone
	} {
		if got := look(s.ports, s.err); got != s.want {
			t.Errorf("step %d: %d changes, want %d: %+v", i, got, s.want, w.h.Changes)
		}
	}
	if c := w.h.Changes[1]; c.Key != "tcp 80" || c.Name != "web" || c.On {
		t.Errorf("last change %+v", c)
	}
	w.save()
	if again := NewWatcher(w.file[:len(w.file)-len("/network.json")], nil, nil); !reflect.DeepEqual(again.h.Changes, w.h.Changes) || again.h.Seen["port"]["tcp 8080"] != "alt" {
		t.Errorf("after a restart: %+v", again.h)
	}
	if s, _ := os.Stat(w.file); s.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", s.Mode())
	}
	os.WriteFile(w.file, []byte("{broken"), 0o600)
	if again := NewWatcher(w.file[:len(w.file)-len("/network.json")], nil, nil); again.h.Seen == nil || again.h.Changes != nil {
		t.Errorf("after a broken file: %+v", again.h)
	}
}

func TestWatcherTraffic(t *testing.T) {
	w := NewWatcher(t.TempDir(), nil, nil)
	day := time.Date(2026, 5, 20, 12, 0, 0, 0, time.Local)
	for _, s := range []struct {
		at     time.Time
		rx, tx uint64
	}{{day, 1000, 0}, {day, 1000, 50}, {day.AddDate(0, 0, 1), 1100, 50}, {day.AddDate(0, 0, 1), 7, 0}} { // the last one: counters restarted
		w.traffic([]Tunnel{{Peers: []Peer{{Key: "k", Rx: s.rx, Tx: s.tx}}}}, s.at)
	}
	use := w.view(day.AddDate(0, 0, 1)).Use["k"]
	if len(use) != useDays || use[useDays-1] != 107 || use[useDays-2] != 50 {
		t.Errorf("use %v", use)
	}
	w.traffic(nil, day.AddDate(0, 0, useDays+1))
	if len(w.h.Use) != 0 || len(w.h.Counters) != 0 {
		t.Errorf("a removed device stays: %+v", w.h)
	}
}

func TestWatcherInternet(t *testing.T) {
	w := NewWatcher(t.TempDir(), nil, nil)
	w.internet(true, 12, 100)
	w.internet(false, 0, 160)
	if w.now.Internet.State != "online" || len(w.h.Outages) != 0 {
		t.Errorf("one failure is an outage: %+v", w.now.Internet)
	}
	w.internet(false, 0, 220)
	w.internet(false, 0, 280)
	w.internet(true, 9, 340)
	if !reflect.DeepEqual(w.h.Outages, []Outage{{160, 340}}) || w.now.Internet.Ms != 9 {
		t.Errorf("outages %+v, now %+v", w.h.Outages, w.now.Internet)
	}
}

func TestWatcherDevices(t *testing.T) {
	const now = 100000
	gws := []Route{{Gateway: "192.0.2.1", Dev: "eth0"}}
	ds := parseNeigh(`[{"dst":"192.0.2.1","dev":"eth0","lladdr":"02:00:00:00:00:01","confirmed":5,"state":["REACHABLE"]},
		{"dst":"192.0.2.7","dev":"eth0","lladdr":"02:00:00:00:00:07","confirmed":900,"state":["STALE"]},
		{"dst":"192.0.2.8","dev":"eth0","lladdr":"02:00:00:00:00:07","confirmed":3,"state":["REACHABLE"]},
		{"dst":"192.0.2.9","dev":"eth0","state":["FAILED"]},{"dst":"172.17.0.2","dev":"docker0","lladdr":"02:00:00:00:00:02","confirmed":1,"state":["REACHABLE"]}]`, gws, now)
	want := []Device{{MAC: "02:00:00:00:00:01", IP: "192.0.2.1", Router: true, Last: now - 5}, {MAC: "02:00:00:00:00:07", IP: "192.0.2.8", Last: now - 3}}
	if !reflect.DeepEqual(ds, want) {
		t.Fatalf("got %+v", ds)
	}
	w := NewWatcher(t.TempDir(), nil, nil)
	w.devices(ds, now)
	w.devices([]Device{{MAC: "02:00:00:00:00:0a", IP: "192.0.2.20", Last: now}}, now)
	if len(w.h.Changes) != 1 || w.h.Devices["02:00:00:00:00:0a"].First != now || w.h.Devices["02:00:00:00:00:07"].First != 0 {
		t.Errorf("changes %+v", w.h.Changes)
	}
}

func TestParseBlocked(t *testing.T) {
	zs := []zone{{who: "anyone"}, {who: "home", from: []source{{dev: "eth0", net: netip.MustParsePrefix("192.0.2.0/24")}}}, {who: "vpn"}}
	got := parseBlocked(`1000.5 host kernel: [UFW BLOCK] IN=eth0 OUT= MAC=02 SRC=203.0.113.9 DST=192.0.2.10 LEN=40 PROTO=TCP SPT=5 DPT=23 SYN
1001.5 host kernel: [UFW BLOCK] IN=eth0 OUT= MAC=02 SRC=203.0.113.9 DST=192.0.2.10 LEN=40 PROTO=TCP SPT=5 DPT=23 SYN
1002.5 host kernel: [UFW BLOCK] IN=eth0 OUT= MAC=02 SRC=192.0.2.7 DST=192.0.2.10 LEN=40 PROTO=UDP SPT=5 DPT=9
1003.5 host kernel: [UFW BLOCK] IN=eth0 OUT= MAC=02 SRC=192.0.2.7 DST=224.0.0.251 LEN=40 PROTO=UDP SPT=5 DPT=5353
1004.5 host kernel: [UFW BLOCK] IN=eth0 OUT= MAC=02 SRC=fe80::1 DST=fe80::2 LEN=40 PROTO=TCP SPT=5 DPT=80
1005.5 host kernel: [UFW BLOCK] IN=eth1 OUT= MAC=02 SRC=fe80::9 DST=fe80::2 LEN=40 PROTO=TCP SPT=5 DPT=80
-- Boot 0123 --
`, zs)
	want := []Attempt{{"203.0.113.9", "anyone", 2, []string{"tcp 23"}, 1001}, {"192.0.2.7", "home", 1, []string{"udp 9"}, 1002}, {"fe80::1", "home", 1, []string{"tcp 80"}, 1004}, {"fe80::9", "anyone", 1, []string{"tcp 80"}, 1005}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}

func TestParseDocker(t *testing.T) {
	n := Network{Firewall: Firewall{State: "active", Defaults: "deny (incoming)", Rules: []FWRule{{To: "443/tcp", Action: "ALLOW", Dir: "IN", From: "Anywhere"}}}}
	ps := "db\t127.0.0.1:5432->5432/tcp\nweb\t0.0.0.0:443->443/tcp, [::]:443->443/tcp\nwiki\t0.0.0.0:8080-8081->80-81/tcp, [::]:8080-8081->80-81/tcp, 9000/tcp\none\t192.0.2.10:53->53/udp\n"
	got := parseDocker(ps, n.Firewall, zones(n))
	if len(got) != 2 || got[0].Container != "wiki" || got[0].Port != "8080-8081" || got[0].Addr != "" || got[1].Addr != "192.0.2.10" || got[1].Proto != "udp" {
		t.Errorf("got %+v", got)
	}
	n.Firewall.State = "inactive"
	if got := parseDocker(ps, n.Firewall, zones(n)); len(got) != 0 {
		t.Errorf("firewall off: %+v", got)
	}
}
