package metrics

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// This file is what the Network page needs a memory for: changes, outages, VPN use, devices at home, blocked attempts.

const (
	useDays    = 14  // days of VPN use to keep
	maxChanges = 50  // newest changes to keep
	maxOutages = 20  // newest outages to keep
	maxDevices = 500 // so a device that keeps changing its hardware address cannot fill the disk
)

// Watched is the part of the page's data that Watcher collects over time. Slices and maps are never nil.
type Watched struct {
	Certs      []Cert              `json:"certs"`
	Internet   Internet            `json:"internet"`
	Use        map[string][]uint64 `json:"use"` // VPN device key -> bytes per day, oldest first, today last
	Devices    []Device            `json:"devices"`
	Blocked    []Attempt           `json:"blocked"` // last 24 hours, most tries first
	BlockedErr string              `json:"blockedErr,omitempty"`
	Changes    []Change            `json:"changes"` // newest first
}

// Cert is the HTTPS certificate that a browser gets for Name.
type Cert struct {
	Name  string `json:"name"`
	Until int64  `json:"until"` // Unix seconds
	Err   string `json:"err,omitempty"`
}

// CertTarget says where to ask for the certificate of Name.
type CertTarget struct{ Name, Addr string }

type Internet struct {
	State   string   `json:"state"` // "online", "offline", or empty if not checked
	Ms      int64    `json:"ms"`
	Outages []Outage `json:"outages"` // newest first
}

type Outage struct {
	From int64 `json:"from"`
	To   int64 `json:"to"` // 0 while it lasts
}

// Device is a device on the home network, known by its hardware address.
type Device struct {
	MAC    string `json:"mac"`
	IP     string `json:"ip"`
	Name   string `json:"name"` // what the router calls it
	Router bool   `json:"router"`
	First  int64  `json:"first"` // 0 if it was there when this page started to watch
	Last   int64  `json:"last"`
}

// Attempt is one address that the firewall turned away.
type Attempt struct {
	From  string   `json:"from"`
	Who   string   `json:"who"` // "home", "vpn" or "anyone"
	Count int      `json:"count"`
	Ports []string `json:"ports"`
	Last  int64    `json:"last"`
}

// Change is something that appeared (On) or went away. Kind is "port", "vpn", "rule", "firewall" or "device".
type Change struct {
	T    int64  `json:"t"`
	Kind string `json:"kind"`
	Key  string `json:"key"`
	Name string `json:"name"`
	On   bool   `json:"on"`
}

// history is the file on disk. It holds no VPN key beyond the first characters of public ones.
type history struct {
	Seen     map[string]map[string]string `json:"seen"` // kind -> key -> name
	Changes  []Change                     `json:"changes"`
	Outages  []Outage                     `json:"outages"`
	Counters map[string]uint64            `json:"counters"` // VPN device -> last value of WireGuard's own counter
	Use      map[string]map[string]uint64 `json:"use"`      // VPN device -> day -> bytes
	Devices  map[string]*Device           `json:"devices"`
}

// Watcher samples the network once a minute and answers the Network page.
type Watcher struct {
	net    NetReader
	file   string
	certs  []CertTarget
	probes []string

	mu     sync.Mutex // guards everything below
	h      history
	now    Watched
	gone   map[string]int       // kind and key -> samples it has been missing
	misses int                  // failed internet checks in a row
	asked  map[string]time.Time // MAC -> when the router was last asked for its name
}

// NewWatcher keeps its history in dir. probes are outside "address:port" pairs to connect to; none turns that check off.
func NewWatcher(dir string, certs []CertTarget, probes []string) *Watcher {
	w := &Watcher{file: filepath.Join(dir, "network.json"), certs: certs, probes: probes, gone: map[string]int{}, asked: map[string]time.Time{}}
	b, err := os.ReadFile(w.file)
	if err == nil {
		err = json.Unmarshal(b, &w.h)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("network history: starting again without the old one: %v", err)
		w.h = history{}
	}
	if w.h.Seen == nil {
		w.h.Seen = map[string]map[string]string{}
	}
	if w.h.Counters == nil {
		w.h.Counters = map[string]uint64{}
	}
	if w.h.Use == nil {
		w.h.Use = map[string]map[string]uint64{}
	}
	return w
}

// Read returns the current state together with what was collected over time.
func (w *Watcher) Read() Network {
	n := w.net.Read()
	w.mu.Lock()
	defer w.mu.Unlock()
	n.Watched = w.view(time.Now())
	return n
}

func (w *Watcher) view(now time.Time) Watched {
	v := w.now
	v.Certs = append([]Cert{}, v.Certs...)
	v.Blocked = append([]Attempt{}, v.Blocked...)
	v.Changes = append([]Change{}, w.h.Changes...)
	slices.Reverse(v.Changes)
	v.Internet.Outages = append([]Outage{}, w.h.Outages...)
	slices.Reverse(v.Internet.Outages)
	v.Use = map[string][]uint64{}
	for k, days := range w.h.Use {
		for i := useDays - 1; i >= 0; i-- {
			v.Use[k] = append(v.Use[k], days[now.AddDate(0, 0, -i).Format(time.DateOnly)])
		}
	}
	v.Devices = []Device{}
	for _, d := range w.h.Devices {
		v.Devices = append(v.Devices, *d)
	}
	slices.SortFunc(v.Devices, func(a, b Device) int { return strings.Compare(a.MAC, b.MAC) })
	return v
}

// Run samples until ctx ends, then saves the history.
func (w *Watcher) Run(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for i := 0; ; i++ {
		w.sample(ctx, i)
		if i%10 == 0 {
			w.save()
		}
		select {
		case <-ctx.Done():
			w.save()
			return
		case <-tick.C:
		}
	}
}

// sample runs the slow commands without the lock, so the page never waits for them.
func (w *Watcher) sample(ctx context.Context, i int) {
	n := w.net.Read()
	ms, online := probe(ctx, w.probes)
	var ds []Device
	if i%10 == 0 {
		sweep(ctx, n)
		ds = neighbours(n)
	}
	var certs []Cert
	if i == 0 || i%60 == 1 { // again after a minute: at boot the web server may start later than this page
		for _, t := range w.certs {
			certs = append(certs, readCert(ctx, t))
		}
	}
	var tries []Attempt
	var triesErr string
	if i%5 == 0 {
		tries, triesErr = readBlocked(ctx, n)
	}
	if ctx.Err() != nil {
		return // stopping: a check that was cut short says nothing
	}

	w.mu.Lock()
	now := time.Now()
	w.changes(n, now.Unix())
	w.traffic(n.VPN, now)
	if len(w.probes) > 0 {
		w.internet(online, ms, now.Unix())
	}
	if certs != nil {
		w.now.Certs = certs
	}
	if i%5 == 0 {
		w.now.Blocked, w.now.BlockedErr = tries, triesErr
	}
	w.devices(ds, now.Unix())
	ask := map[string]string{}
	for _, d := range ds {
		if w.h.Devices[d.MAC] != nil && now.Sub(w.asked[d.MAC]) > 6*time.Hour {
			ask[d.MAC], w.asked[d.MAC] = d.IP, now
		}
	}
	w.mu.Unlock()

	for mac, ip := range ask {
		if name := routerName(ctx, n.Gateways, ip); name != "" {
			w.mu.Lock()
			if d := w.h.Devices[mac]; d != nil {
				d.Name = name
			}
			w.mu.Unlock()
		}
	}
}

func (w *Watcher) save() {
	w.mu.Lock()
	b, err := json.Marshal(w.h)
	w.mu.Unlock()
	if err == nil {
		err = os.MkdirAll(filepath.Dir(w.file), 0o700)
	}
	if err == nil {
		err = os.WriteFile(w.file+".new", b, 0o600)
	}
	if err == nil {
		err = os.Rename(w.file+".new", w.file) // a crash while writing leaves the old file whole
	}
	if err != nil {
		log.Printf("network history: %v", err)
	}
}

// changes compares the state with the last one. A part that could not be read is left alone.
func (w *Watcher) changes(n Network, now int64) {
	if n.PortsErr == "" {
		cur := map[string]string{}
		for _, p := range n.Ports {
			// Linux hands out UDP ports from 32768 to programs that only ask a question; they come and go all the time.
			if p.Scope != "local" && !(p.Proto == "udp" && p.Port >= 32768) {
				cur[p.Proto+" "+strconv.Itoa(p.Port)] = p.Program
			}
		}
		w.diff("port", cur, now)
	}
	if n.VPNErr == "" {
		cur := map[string]string{}
		for _, t := range n.VPN {
			for _, p := range t.Peers {
				cur[p.Key] = p.Name
				if p.Name == "" {
					cur[p.Key] = p.Allowed
				}
			}
		}
		w.diff("vpn", cur, now)
	}
	if n.Firewall.State != "unknown" {
		cur := map[string]string{}
		if n.Firewall.State == "active" {
			cur["on"] = ""
			rules := map[string]string{} // ufw lists no rules while it is off, which does not mean they are gone
			for _, r := range n.Firewall.Rules {
				rules[strings.Join(strings.Fields(r.To+" "+r.Action+" "+r.Dir+" "+r.From), " ")] = r.Comment
			}
			w.diff("rule", rules, now)
		}
		w.diff("firewall", cur, now)
	}
}

// diff notes what appeared at once, and what went away once two samples missed it: a service that restarts is no news.
func (w *Watcher) diff(kind string, cur map[string]string, now int64) {
	seen := w.h.Seen[kind]
	if seen == nil { // the first look: everything is as it was
		w.h.Seen[kind] = cur
		return
	}
	for _, k := range slices.Sorted(maps.Keys(cur)) {
		if _, ok := seen[k]; !ok {
			w.note(Change{now, kind, k, cur[k], true})
		}
		seen[k] = cur[k]
		delete(w.gone, kind+" "+k)
	}
	for _, k := range slices.Sorted(maps.Keys(seen)) {
		if _, ok := cur[k]; ok {
			continue
		}
		if w.gone[kind+" "+k]++; w.gone[kind+" "+k] >= 2 {
			w.note(Change{now, kind, k, seen[k], false})
			delete(seen, k)
			delete(w.gone, kind+" "+k)
		}
	}
}

func (w *Watcher) note(c Change) {
	w.h.Changes = append(w.h.Changes, c)
	w.h.Changes = w.h.Changes[max(0, len(w.h.Changes)-maxChanges):]
}

// traffic adds what each VPN device moved since the last sample. WireGuard's counters start at 0 again with the VPN.
func (w *Watcher) traffic(vpn []Tunnel, now time.Time) {
	oldest := now.AddDate(0, 0, 1-useDays).Format(time.DateOnly)
	for _, t := range vpn {
		for _, p := range t.Peers {
			cur := p.Rx + p.Tx
			last, known := w.h.Counters[p.Key]
			w.h.Counters[p.Key] = cur
			if w.h.Use[p.Key] == nil {
				w.h.Use[p.Key] = map[string]uint64{}
			}
			if cur < last {
				last = 0
			}
			if known && cur > last {
				w.h.Use[p.Key][now.Format(time.DateOnly)] += cur - last
			}
		}
	}
	for k, days := range w.h.Use {
		maps.DeleteFunc(days, func(d string, _ uint64) bool { return d < oldest })
		if len(days) == 0 && !slices.ContainsFunc(vpn, func(t Tunnel) bool {
			return slices.ContainsFunc(t.Peers, func(p Peer) bool { return p.Key == k })
		}) {
			delete(w.h.Use, k)
			delete(w.h.Counters, k)
		}
	}
}

// internet counts an outage from the first of two failed checks in a row, so one lost packet is not an outage.
func (w *Watcher) internet(online bool, ms, now int64) {
	last := len(w.h.Outages) - 1
	open := last >= 0 && w.h.Outages[last].To == 0
	if online {
		if open {
			w.h.Outages[last].To = now
		}
		w.misses, w.now.Internet = 0, Internet{State: "online", Ms: ms}
		return
	}
	if w.misses++; w.misses < 2 {
		return
	}
	w.now.Internet = Internet{State: "offline"}
	if !open {
		w.h.Outages = append(w.h.Outages, Outage{From: now - 60})
		w.h.Outages = w.h.Outages[max(0, len(w.h.Outages)-maxOutages):]
	}
}

// probe opens a connection to each outside address in turn until one answers, and closes it without sending anything.
func probe(ctx context.Context, addrs []string) (int64, bool) {
	d := net.Dialer{Timeout: 3 * time.Second}
	for _, a := range addrs {
		t := time.Now()
		if c, err := d.DialContext(ctx, "tcp", a); err == nil {
			c.Close()
			return max(1, time.Since(t).Milliseconds()), true
		}
	}
	return 0, false
}

// readCert asks for the certificate as a browser would. It checks only the date, not who signed it.
func readCert(ctx context.Context, t CertTarget) Cert {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	d := tls.Dialer{Config: &tls.Config{ServerName: t.Name, InsecureSkipVerify: true}} // an expired one must be readable; nothing is sent
	c, err := d.DialContext(ctx, "tcp", t.Addr)
	if err != nil {
		log.Printf("network: certificate of %s: %v", t.Name, err)
		return Cert{Name: t.Name, Err: "could not be read; see the server log"}
	}
	defer c.Close()
	return Cert{Name: t.Name, Until: c.(*tls.Conn).ConnectionState().PeerCertificates[0].NotAfter.Unix()}
}

// homeNets are the server's own IPv4 addresses on the links that lead to the router.
func homeNets(n Network) []netip.Prefix {
	var out []netip.Prefix
	for _, l := range n.Links {
		if !slices.ContainsFunc(n.Gateways, func(g Route) bool { return g.Dev == l.Name }) {
			continue
		}
		for _, a := range l.Addrs {
			if p, err := netip.ParsePrefix(a); err == nil && p.Addr().Is4() && p.Addr().IsPrivate() {
				out = append(out, p)
			}
		}
	}
	return out
}

// sweep sends one byte to the discard port of every home address, which makes the kernel look up who is there.
// shortcut: networks above 256 addresses are not swept; their devices show once they talk to this server.
func sweep(ctx context.Context, n Network) {
	for _, p := range homeNets(n) {
		if p.Bits() < 24 {
			continue
		}
		for a := p.Masked().Addr().Next(); p.Contains(a) && p.Contains(a.Next()); a = a.Next() { // without the broadcast address
			if c, err := net.Dial("udp", netip.AddrPortFrom(a, 9).String()); err == nil {
				c.Write([]byte{0})
				c.Close()
			}
		}
	}
	select {
	case <-ctx.Done():
	case <-time.After(10 * time.Second): // the kernel waits 5 s before it asks a known device again, then asks three times
	}
}

func neighbours(n Network) []Device {
	s, err := run("ip", "-4", "-s", "-j", "neigh", "show")
	if err != nil {
		return nil
	}
	return parseNeigh(s, n.Gateways, time.Now().Unix())
}

func parseNeigh(s string, gws []Route, now int64) []Device {
	var es []struct {
		Dst, Dev, Lladdr string
		Confirmed        int64
		State            []string
	}
	if json.Unmarshal([]byte(s), &es) != nil {
		return nil
	}
	var out []Device
	for _, e := range es {
		if e.Lladdr == "" || slices.Contains(e.State, "FAILED") || !slices.ContainsFunc(gws, func(g Route) bool { return g.Dev == e.Dev }) {
			continue
		}
		d := Device{MAC: e.Lladdr, IP: e.Dst, Last: now - e.Confirmed}
		d.Router = slices.ContainsFunc(gws, func(g Route) bool { return g.Gateway == e.Dst })
		i := slices.IndexFunc(out, func(o Device) bool { return o.MAC == d.MAC })
		switch {
		case i < 0:
			out = append(out, d)
		case d.Router || !out[i].Router && d.Last > out[i].Last: // one device, several addresses: the router's own or the newest
			out[i] = d
		}
	}
	return out
}

func (w *Watcher) devices(ds []Device, now int64) {
	if len(ds) == 0 {
		return
	}
	first := w.h.Devices == nil
	if first {
		w.h.Devices = map[string]*Device{}
	}
	for _, d := range ds {
		old := w.h.Devices[d.MAC]
		if old != nil {
			old.IP, old.Router, old.Last = d.IP, d.Router, max(old.Last, d.Last)
			continue
		}
		if !first {
			d.First = now
			w.note(Change{now, "device", d.MAC, d.IP, true})
		}
		w.h.Devices[d.MAC] = &d
	}
	maps.DeleteFunc(w.h.Devices, func(_ string, d *Device) bool { return now-d.Last > 90*86400 })
	for len(w.h.Devices) > maxDevices {
		oldest := ""
		for k, d := range w.h.Devices {
			if oldest == "" || d.Last < w.h.Devices[oldest].Last {
				oldest = k
			}
		}
		delete(w.h.Devices, oldest)
	}
}

// routerName asks the router, and only the router, what it calls an address.
func routerName(ctx context.Context, gws []Route, ip string) string {
	for _, g := range gws {
		if a, err := netip.ParseAddr(g.Gateway); err != nil || !a.IsPrivate() {
			continue
		}
		r := net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, net.JoinHostPort(g.Gateway, "53"))
		}}
		c, cancel := context.WithTimeout(ctx, time.Second)
		names, err := r.LookupAddr(c, ip)
		cancel()
		if err == nil && len(names) > 0 {
			name, _, _ := strings.Cut(names[0], ".")
			return name
		}
	}
	return ""
}

func readBlocked(ctx context.Context, n Network) ([]Attempt, string) {
	if strings.HasPrefix(n.Firewall.Logging, "off") {
		return nil, "ufw does not log what it blocks"
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "journalctl", "_TRANSPORT=kernel", "--since=-24h", "-n", "5000", "-o", "short-unix", "--no-pager", "-g", `\[UFW (LIMIT )?BLOCK\]`)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	b, err := cmd.Output()
	var exit *exec.ExitError
	switch {
	case errors.Is(err, exec.ErrNotFound):
		return nil, "journalctl is not installed"
	case os.Geteuid() != 0:
		return nil, "reading the system log needs the server to run as root"
	case err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1 && stderr.Len() == 0): // 1 and silent: nothing matched
		log.Printf("network: journalctl: %v: %.200s", err, stderr.String())
		return nil, "the system log could not be read; see the server log"
	}
	return parseBlocked(string(b), zones(n)), ""
}

var ufwField = regexp.MustCompile(`\b(IN|SRC|DST|PROTO|DPT)=(\S+)`)

// parseBlocked counts the lines per sender. Traffic to a whole network (discovery, broadcasts) was not meant for this server.
func parseBlocked(s string, zs []zone) []Attempt {
	by := map[string]*Attempt{}
	for _, l := range strings.Split(s, "\n") {
		f := map[string]string{}
		for _, m := range ufwField.FindAllStringSubmatch(l, -1) {
			if _, ok := f[m[1]]; !ok { // an ICMP error repeats the fields of the packet it is about
				f[m[1]] = m[2]
			}
		}
		src, err := netip.ParseAddr(f["SRC"])
		dst, err2 := netip.ParseAddr(f["DST"])
		if err != nil || err2 != nil || dst.IsMulticast() || dst.Is4() && dst.As4()[3] == 255 {
			continue
		}
		a := by[src.String()]
		if a == nil {
			a = &Attempt{From: src.String(), Who: "anyone", Ports: []string{}}
			for _, z := range zs[1:3] {
				if slices.ContainsFunc(z.from, func(s source) bool {
					return s.net.Contains(src) || src.IsLinkLocalUnicast() && s.dev != "" && s.dev == f["IN"] // a link-local sender is on that link
				}) {
					a.Who = z.who
				}
			}
			by[a.From] = a
		}
		a.Count++
		sec, _, _ := strings.Cut(l, ".")
		if t, err := strconv.ParseInt(strings.TrimSpace(sec), 10, 64); err == nil {
			a.Last = max(a.Last, t)
		}
		if p := strings.TrimSpace(strings.ToLower(f["PROTO"]) + " " + f["DPT"]); len(a.Ports) < 8 && !slices.Contains(a.Ports, p) {
			a.Ports = append(a.Ports, p)
		}
	}
	out := []Attempt{}
	for _, a := range by {
		out = append(out, *a)
	}
	slices.SortFunc(out, func(a, b Attempt) int {
		if a.Count != b.Count {
			return b.Count - a.Count
		}
		return strings.Compare(a.From, b.From)
	})
	return out
}

// Bypass is a published container port that the ufw rules do not open to anyone, but that Docker lets anyone reach.
type Bypass struct {
	Container string   `json:"container"`
	Port      string   `json:"port"`     // "8080", or "8000-8010"
	Proto     string   `json:"proto"`    // tcp or udp
	Addr      string   `json:"addr"`     // the only address it listens on, empty for all
	Reach     []string `json:"reach"`    // who ufw's rules would let in
	Filtered  bool     `json:"filtered"` // DOCKER-USER has rules, which may block it after all
}

var dockerPort = regexp.MustCompile(`^(.*):(\d+)(?:-(\d+))?->\S+/(tcp|udp|sctp)$`)

// parseDocker reads `docker ps` lines of a name, a tab, and ports such as "0.0.0.0:8080->80/tcp, [::]:8080->80/tcp".
func parseDocker(s string, fw Firewall, zs []zone) []Bypass {
	out := []Bypass{}
	if fw.State != "active" {
		return out // nothing to bypass; the page already says that the firewall is off
	}
	for _, l := range strings.Split(s, "\n") {
		name, ports, _ := strings.Cut(l, "\t")
		for _, p := range strings.Split(ports, ", ") {
			m := dockerPort.FindStringSubmatch(strings.TrimSpace(p))
			if m == nil {
				continue // exposed to other containers only
			}
			addr := strings.Trim(m[1], "[]")
			ip, err := netip.ParseAddr(addr)
			if err == nil && ip.IsLoopback() {
				continue
			}
			if err == nil && ip.IsUnspecified() {
				addr = ""
			}
			lo, _ := strconv.Atoi(m[2])
			hi, _ := strconv.Atoi(m[3])
			b := Bypass{Container: name, Port: m[2], Proto: m[4], Addr: addr}
			if hi > lo {
				b.Port = fmt.Sprintf("%d-%d", lo, hi)
			}
			for i := lo; i <= max(lo, hi); i++ { // the least open port of a range decides
				if r := reach(fw, zs, Port{Proto: b.Proto, Port: i, Scope: "all"}); b.Reach == nil || len(r) < len(b.Reach) || !slices.Contains(r, "anyone") && slices.Contains(b.Reach, "anyone") {
					b.Reach = r
				}
			}
			same := func(o Bypass) bool {
				return o.Container == name && o.Port == b.Port && o.Proto == b.Proto && o.Addr == b.Addr
			}
			if !slices.Contains(b.Reach, "anyone") && !slices.ContainsFunc(out, same) {
				out = append(out, b)
			}
		}
	}
	return out
}

// readBypasses returns nothing if Docker is not running: then it publishes nothing.
func readBypasses(n Network) []Bypass {
	if _, err := os.Stat("/run/docker.sock"); err != nil {
		return []Bypass{}
	}
	s, err := run("docker", "ps", "--format", "{{.Names}}\t{{.Ports}}")
	if err != nil {
		return []Bypass{}
	}
	out := parseDocker(s, n.Firewall, zones(n))
	if len(out) > 0 {
		s, _ := run("iptables", "-S", "DOCKER-USER")
		for _, l := range strings.Split(s, "\n") {
			if strings.HasPrefix(l, "-A ") && !strings.HasSuffix(l, "-j RETURN") {
				for i := range out {
					out[i].Filtered = true
				}
			}
		}
	}
	return out
}
