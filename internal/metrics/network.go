package metrics

import (
	"context"
	"encoding/json"
	"errors"
	"log"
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

// Network is the read-only state behind the Network page. Slices are never nil: the page would get JSON null.
type Network struct {
	Now      int64    `json:"now"` // when it was read, Unix seconds
	Firewall Firewall `json:"firewall"`
	Ports    []Port   `json:"ports"`
	PortsErr string   `json:"portsErr,omitempty"`
	Links    []Link   `json:"links"`
	VPN      []Tunnel `json:"vpn"`
	VPNErr   string   `json:"vpnErr,omitempty"`
	Gateways []Route  `json:"gateways"`
	DNS      []string `json:"dns"`
	Bypasses []Bypass `json:"bypasses"`
	Watched
}

// Firewall is what `ufw status verbose` reports. State is "active", "inactive" or "unknown"; Err says why it is unknown.
type Firewall struct {
	State    string   `json:"state"`
	Err      string   `json:"err,omitempty"`
	Logging  string   `json:"logging"`
	Defaults string   `json:"defaults"`
	Rules    []FWRule `json:"rules"`
}

type FWRule struct {
	To      string `json:"to"`
	Action  string `json:"action"`
	Dir     string `json:"dir"`
	From    string `json:"from"`
	Comment string `json:"comment"`
	// Filled in by explain. Who is empty if this page does not understand the rule.
	Who   string `json:"who"`
	Dest  string `json:"dest"`  // for a rule about passing through: where to
	Ports string `json:"ports"` // "80,443" or "6000:6007", empty for all
	Proto string `json:"proto"`
}

// Port is a program waiting for traffic. Scope is "all" (every address), "local" (loopback only) or "some" (Addrs).
type Port struct {
	Proto   string   `json:"proto"`
	Port    int      `json:"port"`
	Program string   `json:"program"`
	Scope   string   `json:"scope"`
	Addrs   []string `json:"addrs"`
	// Filled in by explain and identify.
	Reach     []string `json:"reach"` // who the firewall lets in; empty for nobody, or if its state is unknown
	Unit      string   `json:"unit"`  // systemd service, without ".service"
	About     string   `json:"about"` // that service's own description
	User      string   `json:"user"`  // set if a signed-in user runs it, not the system
	Container bool     `json:"container"`
	pid       int
}

type Link struct {
	Name    string   `json:"name"`
	Up      bool     `json:"up"`
	Virtual bool     `json:"virtual"`
	WiFi    bool     `json:"wifi"`
	Speed   int      `json:"speed"` // Mbit/s, 0 if the driver does not say
	Addrs   []string `json:"addrs"`
}

// Tunnel is a WireGuard interface. It has no field for a private or preshared key on purpose.
type Tunnel struct {
	Name  string `json:"name"`
	Port  int    `json:"port"`
	Peers []Peer `json:"peers"`
}

type Peer struct {
	Key       string `json:"key"` // the start of the public key
	Endpoint  string `json:"endpoint"`
	Allowed   string `json:"allowed"`
	Handshake int64  `json:"handshake"` // Unix seconds, 0 for never
	Rx        uint64 `json:"rx"`
	Tx        uint64 `json:"tx"`
	Name      string `json:"name"` // from the device's profile file, if there is one
	Home      bool   `json:"home"` // connects from the home network
}

type Route struct {
	Gateway string `json:"gateway"`
	Dev     string `json:"dev"`
}

// NetReader reads the network state with fixed commands. ufw, wg and the program names of other users need root.
type NetReader struct {
	mu   sync.Mutex
	last Network
	at   time.Time
}

// Read returns the state, at most 5 seconds old, so many open pages do not start many commands.
func (n *NetReader) Read() Network {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.at.IsZero() || time.Since(n.at) > 5*time.Second {
		n.last, n.at = readNetwork(), time.Now()
	}
	return n.last
}

func readNetwork() Network {
	out := Network{Now: time.Now().Unix(), Ports: []Port{}, Links: readLinks("/sys"), VPN: []Tunnel{}, Gateways: []Route{}}
	if s, err := run("ufw", "status", "verbose"); err != nil {
		out.Firewall = Firewall{State: "unknown", Err: err.Error(), Rules: []FWRule{}}
	} else {
		out.Firewall = parseUFW(s)
	}
	if s, err := run("ss", "-H", "-tulpn"); err != nil {
		out.PortsErr = err.Error()
	} else {
		out.Ports = parseSS(s)
		identify(out.Ports)
	}
	if s, err := run("wg", "show", "all", "dump"); err != nil {
		out.VPNErr = err.Error()
	} else {
		out.VPN = parseWG(s)
		namePeers(out.VPN, "/etc/wireguard/*/*.conf")
	}
	if s, err := run("ip", "-j", "route", "show", "default"); err == nil {
		var rs []Route
		if json.Unmarshal([]byte(s), &rs) == nil && rs != nil {
			out.Gateways = rs
		}
	}
	b, _ := os.ReadFile("/etc/resolv.conf")
	out.DNS = parseDNS(string(b))
	explain(&out)
	out.Bypasses = readBypasses(out)
	return out
}

// run returns a command's stdout. Its error never holds the output, which for wg contains private keys.
func run(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	b, err := cmd.Output()
	switch {
	case err == nil:
		return string(b), nil
	case errors.Is(err, exec.ErrNotFound):
		return "", errors.New(name + " is not installed")
	case os.Geteuid() != 0:
		return "", errors.New(name + " needs the server to run as root")
	}
	log.Printf("network: %s: %v", name, err)
	return "", errors.New(name + " failed; see the server log")
}

// ufw pads its columns, but a long value leaves only one space, so the action word is what separates them.
var ufwRule = regexp.MustCompile(`^(.+?)\s+(ALLOW|DENY|REJECT|LIMIT)(?: (IN|OUT|FWD))?\s+(.*?)(?:\s+# (.*))?$`)

func parseUFW(s string) Firewall {
	fw := Firewall{State: "unknown", Rules: []FWRule{}}
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		if v, ok := strings.CutPrefix(l, "Status: "); ok {
			fw.State = v
		} else if v, ok := strings.CutPrefix(l, "Logging: "); ok {
			fw.Logging = v
		} else if v, ok := strings.CutPrefix(l, "Default: "); ok {
			fw.Defaults = v
		} else if m := ufwRule.FindStringSubmatch(l); m != nil {
			fw.Rules = append(fw.Rules, FWRule{To: m[1], Action: m[2], Dir: m[3], From: m[4], Comment: m[5]})
		}
	}
	if fw.State != "active" && fw.State != "inactive" {
		fw.State, fw.Err = "unknown", "ufw gave an answer this page does not understand"
	}
	return fw
}

var ssProgram = regexp.MustCompile(`\("(.*?)",pid=(\d+)`)

// parseSS reads `ss -H -tulpn` and merges the sockets of one program on one port (IPv4, IPv6, several addresses).
func parseSS(s string) []Port {
	out := []Port{}
	for _, l := range strings.Split(s, "\n") {
		f := strings.Fields(l)
		if len(f) < 6 {
			continue
		}
		i := strings.LastIndex(f[4], ":")
		if i < 0 {
			continue
		}
		port, err := strconv.Atoi(f[4][i+1:])
		if err != nil {
			continue
		}
		names, pid := []string{}, 0
		for _, m := range ssProgram.FindAllStringSubmatch(l, -1) {
			if !slices.Contains(names, m[1]) {
				names = append(names, m[1])
			}
			if pid == 0 {
				pid, _ = strconv.Atoi(m[2])
			}
		}
		// "0.0.0.0", "[::]", "*", "127.0.0.53%lo" or "[fe80::1]%eth0"
		addr, dev, _ := strings.Cut(strings.NewReplacer("[", "", "]", "").Replace(f[4][:i]), "%")
		ip, err := netip.ParseAddr(addr)
		scope := "some"
		switch {
		case err == nil && ip.Unmap().IsLoopback():
			scope = "local"
		case (addr == "*" || err == nil && ip.IsUnspecified()) && dev == "":
			scope = "all"
		case dev != "":
			addr += " on " + dev
		}
		p := Port{Proto: f[0], Port: port, Program: strings.Join(names, ", "), Scope: scope, Addrs: []string{addr}, pid: pid}
		j := slices.IndexFunc(out, func(o Port) bool { return o.Proto == p.Proto && o.Port == p.Port && o.Program == p.Program })
		if j < 0 {
			out = append(out, p)
			continue
		}
		o := &out[j]
		if !slices.Contains(o.Addrs, addr) {
			o.Addrs = append(o.Addrs, addr)
		}
		if o.Scope != scope { // the widest scope wins, so the page never shows a port as more private than it is
			if o.Scope == "all" || scope == "all" {
				o.Scope = "all"
			} else {
				o.Scope = "some"
			}
		}
	}
	slices.SortStableFunc(out, func(a, b Port) int {
		if a.Port != b.Port {
			return a.Port - b.Port
		}
		return strings.Compare(a.Proto, b.Proto)
	})
	return out
}

// parseWG reads `wg show all dump`. Field 2 of an interface line is its private key and field 3 of a peer line the
// preshared key; neither is copied.
func parseWG(s string) []Tunnel {
	out := []Tunnel{}
	for _, l := range strings.Split(s, "\n") {
		f := strings.Split(l, "\t")
		switch len(f) {
		case 5:
			port, _ := strconv.Atoi(f[3])
			out = append(out, Tunnel{Name: f[0], Port: port, Peers: []Peer{}})
		case 9:
			i := slices.IndexFunc(out, func(t Tunnel) bool { return t.Name == f[0] })
			if i < 0 {
				continue
			}
			p := Peer{Key: f[1][:min(8, len(f[1]))], Endpoint: f[3], Allowed: f[4]}
			if p.Endpoint == "(none)" {
				p.Endpoint = ""
			}
			p.Handshake, _ = strconv.ParseInt(f[5], 10, 64)
			p.Rx, _ = strconv.ParseUint(f[6], 10, 64)
			p.Tx, _ = strconv.ParseUint(f[7], 10, 64)
			out[i].Peers = append(out[i].Peers, p)
		}
	}
	return out
}

func readLinks(sys string) []Link {
	out := []Link{}
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagLoopback != 0 {
			continue
		}
		dir := filepath.Join(sys, "class/net", i.Name)
		l := Link{Name: i.Name, Up: i.Flags&net.FlagRunning != 0, Addrs: []string{}}
		if _, err := os.Stat(filepath.Join(dir, "device")); err != nil {
			l.Virtual = true
		}
		if _, err := os.Stat(filepath.Join(dir, "phy80211")); err == nil {
			l.WiFi = true
		}
		if b, err := os.ReadFile(filepath.Join(dir, "speed")); err == nil && !l.Virtual {
			v, _ := strconv.Atoi(strings.TrimSpace(string(b)))
			l.Speed = max(v, 0) // -1 when the link is down
		}
		as, _ := i.Addrs()
		for _, a := range as {
			l.Addrs = append(l.Addrs, a.String())
		}
		out = append(out, l)
	}
	return out
}

func parseDNS(s string) []string {
	out := []string{}
	for _, l := range strings.Split(s, "\n") {
		if f := strings.Fields(l); len(f) > 1 && f[0] == "nameserver" {
			out = append(out, f[1])
		}
	}
	return out
}
