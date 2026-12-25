package metrics

import (
	"net/netip"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// This file gives the raw network state a meaning: who can reach a port, whose rule it is, which device a VPN peer is.
// Where a rule leaves a doubt, the answer is the more open one: the page must not call a port private when it is not.

// A who is "anyone", "home" (the networks of the physical links), "vpn", or an address or interface from a rule.
type zone struct {
	who  string
	from []source
}

// source is traffic arriving on dev from net; an unset net is every address of its family.
type source struct {
	dev string
	net netip.Prefix
	v6  bool
}

// side is the To or From column of a ufw rule. ports nil means every port.
type side struct {
	dev, proto, spec string
	net              netip.Prefix
	ports            [][2]int
	v6, ok           bool
}

var (
	ufwNote  = regexp.MustCompile(`\s*\(([^)]*)\)`) // "(v6)", "(app name (v6))", "(log)"
	ufwProto = regexp.MustCompile(`/([a-z][a-z0-9]*)$`)
)

// parseSide reads what ufw's get_status() prints: "[address] [ports][/proto] [(app)] [(v6)] [on interface]".
func parseSide(s string) side {
	out := side{v6: strings.Contains(s, "(v6)")}
	s = strings.ReplaceAll(ufwNote.ReplaceAllString(s, ""), ")", "")
	s, out.dev, _ = strings.Cut(s, " on ")
	out.dev = strings.TrimSpace(out.dev)
	f := strings.Fields(s)
	for _, w := range f {
		if m := ufwProto.FindStringSubmatch(w); m != nil {
			out.proto, w = m[1], strings.TrimSuffix(w, m[0])
		}
		if w == "Anywhere" {
			continue
		}
		if n, ok := parseNet(w); ok {
			out.net, out.v6 = n, n.Addr().Is6()
			continue
		}
		for _, r := range strings.Split(w, ",") {
			a, b, ranged := strings.Cut(r, ":")
			lo, err := strconv.Atoi(a)
			hi := lo
			if ranged && err == nil {
				hi, err = strconv.Atoi(b)
			}
			if err != nil {
				return out
			}
			out.ports = append(out.ports, [2]int{lo, hi})
		}
		out.spec = w
	}
	out.ok = len(f) > 0 || out.dev != ""
	return out
}

// parseNet reads "192.0.2.0/24" or a single address.
func parseNet(s string) (netip.Prefix, bool) {
	if a, err := netip.ParseAddr(s); err == nil {
		return netip.PrefixFrom(a, a.BitLen()), true
	}
	p, err := netip.ParsePrefix(s)
	return p.Masked(), err == nil
}

func contains(a, b netip.Prefix) bool { return a.Bits() <= b.Bits() && a.Contains(b.Addr()) }

// allows says if the rules let src reach the port. ufw uses the first rule that matches, then the default.
func (f Firewall) allows(src source, p Port) bool {
	for _, r := range f.Rules {
		to, from := parseSide(r.To), parseSide(r.From)
		if r.Dir != "IN" || !to.ok || !from.ok || (to.v6 || from.v6) != src.v6 || to.proto != "" && to.proto != p.Proto || from.proto != "" && from.proto != p.Proto {
			continue
		}
		open := r.Action == "ALLOW" || r.Action == "LIMIT"
		// A block for one server address or one source port leaves other ways in, so it does not count as a block.
		if !open && (to.net.IsValid() || from.ports != nil) {
			continue
		}
		if to.dev != "" && to.dev != src.dev {
			continue
		}
		if from.net.IsValid() && from.net.Bits() > 0 && !(src.net.IsValid() && contains(from.net, src.net)) {
			continue
		}
		if to.ports == nil || slices.ContainsFunc(to.ports, func(r [2]int) bool { return r[0] <= p.Port && p.Port <= r[1] }) {
			return open
		}
	}
	return !strings.HasPrefix(f.Defaults, "deny (incoming)") && !strings.HasPrefix(f.Defaults, "reject (incoming)")
}

// zones lists who may send traffic here: the known groups, then every other source a rule names.
func zones(n Network) []zone {
	anyone, home, vpn := zone{who: "anyone"}, zone{who: "home"}, zone{who: "vpn"}
	for _, l := range n.Links {
		i := slices.IndexFunc(n.VPN, func(t Tunnel) bool { return t.Name == l.Name })
		if l.Virtual && i < 0 {
			continue
		}
		z := &home
		if i >= 0 {
			z = &vpn
		} else {
			anyone.from = append(anyone.from, source{dev: l.Name}, source{dev: l.Name, v6: true})
		}
		nets := l.Addrs
		if i >= 0 {
			for _, p := range n.VPN[i].Peers {
				nets = slices.Concat(nets, strings.Split(p.Allowed, ","))
			}
		}
		for _, a := range nets {
			if p, ok := parseNet(a); ok && !p.Addr().IsLinkLocalUnicast() && p.Bits() > 0 {
				z.from = append(z.from, source{l.Name, p, p.Addr().Is6()})
			}
		}
	}
	if anyone.from == nil {
		anyone.from = []source{{}, {v6: true}}
	}
	out := []zone{anyone, home, vpn}
	for _, r := range n.Firewall.Rules {
		to, from := parseSide(r.To), parseSide(r.From)
		who := whose(to.dev, from, out[:3])
		if r.Dir != "IN" || !to.ok || !from.ok {
			continue
		}
		src := source{to.dev, from.net, to.v6 || from.v6}
		if i := slices.IndexFunc(out, func(z zone) bool { return z.who == who }); i < 0 {
			out = append(out, zone{who, []source{src}})
		} else if i > 2 { // the known groups already have all their sources
			out[i].from = append(out[i].from, src)
		}
	}
	return out
}

// whose names the source of a rule: a known group if it is exactly that group, else its address or interface.
func whose(dev string, from side, known []zone) string {
	for _, z := range known {
		for _, s := range z.from {
			if (dev == "" || dev == s.dev) && from.net == s.net || dev != "" && dev == s.dev && !from.net.IsValid() {
				return z.who
			}
		}
	}
	switch {
	case from.net.IsValid() && from.net.IsSingleIP():
		return from.net.Addr().String()
	case from.net.IsValid():
		return from.net.String()
	case dev != "":
		return dev
	}
	return "anyone"
}

// explain fills in the fields that need more than one source: who reaches a port, whose rule it is, where a peer is.
func explain(n *Network) {
	zs := zones(*n)
	for i := range n.Ports {
		n.Ports[i].Reach = reach(n.Firewall, zs, n.Ports[i])
	}
	for i := range n.Firewall.Rules {
		r := &n.Firewall.Rules[i]
		to, from := parseSide(r.To), parseSide(r.From)
		if !to.ok || !from.ok || r.Dir == "OUT" {
			continue
		}
		if r.Dir == "FWD" { // here ufw prints the incoming interface under From
			r.Who, r.Dest = whose(from.dev, from, zs[:3]), whose(to.dev, to, zs[:3])
		} else {
			r.Who = whose(to.dev, from, zs[:3])
		}
		r.Ports, r.Proto = to.spec, to.proto
	}
	for _, t := range n.VPN {
		for i := range t.Peers {
			a, err := netip.ParseAddrPort(t.Peers[i].Endpoint)
			t.Peers[i].Home = err == nil && slices.ContainsFunc(zs[1].from, func(s source) bool { return s.net.Contains(a.Addr()) })
		}
	}
}

func reach(fw Firewall, zs []zone, p Port) []string {
	out := []string{}
	if p.Scope == "local" || fw.State == "unknown" {
		return out
	}
	// Docker forwards its published ports before ufw's incoming rules see them.
	if fw.State == "inactive" || strings.Contains(p.Program, "docker-proxy") {
		return []string{"anyone"}
	}
	var open []source
	for _, z := range zs {
		// ufw's own before.rules let in DHCP answers and local discovery, whatever the user's rules say.
		ok := z.who == "home" && p.Proto == "udp" && slices.Contains([]int{68, 546, 1900, 5353}, p.Port)
		for _, s := range z.from {
			covered := s.net.IsValid() && slices.ContainsFunc(open, func(o source) bool { return o.net.IsValid() && contains(o.net, s.net) })
			if !covered && fw.allows(s, p) {
				ok = true
				open = append(open, s)
			}
		}
		if ok {
			out = append(out, z.who)
			if z.who == "anyone" {
				break
			}
		}
	}
	return out
}

var (
	cgUnit = regexp.MustCompile(`/([\w.:\\][\w@.:\\-]*)\.service(?:/|$)`)
	cgUser = regexp.MustCompile(`/user-(\d+)\.slice/`)
	cgBox  = regexp.MustCompile(`/(?:docker|libpod)[-/][0-9a-f]{12}`)
)

// parseCgroup finds the systemd service (its innermost one), the user id and whether the program is in a container.
func parseCgroup(s string) (unit, uid string, box bool) {
	s = strings.TrimSpace(s)
	if m := cgUser.FindStringSubmatch(s); m != nil {
		uid = m[1]
	}
	for _, part := range strings.Split(s, "/") {
		if m := cgUnit.FindStringSubmatch("/" + part); m != nil && !strings.HasPrefix(part, "user@") {
			unit = m[1]
		}
	}
	return unit, uid, cgBox.MatchString(s)
}

// identify says which service, user or container each listening program belongs to.
func identify(ports []Port) {
	args := []string{"show", "-p", "Id", "-p", "Description", "--"}
	for i := range ports {
		p := &ports[i]
		b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(p.pid), "cgroup"))
		if p.pid == 0 || err != nil {
			continue
		}
		var uid string
		p.Unit, uid, p.Container = parseCgroup(string(b))
		if uid != "" {
			p.User = uid
			if u, err := user.LookupId(uid); err == nil {
				p.User = u.Username
			}
		} else if p.Unit != "" && !slices.Contains(args, p.Unit+".service") {
			args = append(args, p.Unit+".service")
		}
	}
	if len(args) == 6 {
		return
	}
	s, _ := run("systemctl", args...) // without it the page shows the service name
	about := map[string]string{}
	for _, b := range strings.Split(s, "\n\n") {
		id, desc := "", ""
		for _, l := range strings.Split(b, "\n") {
			if v, ok := strings.CutPrefix(l, "Id="); ok {
				id = v
			} else if v, ok := strings.CutPrefix(l, "Description="); ok {
				desc = v
			}
		}
		about[id] = desc
	}
	for i := range ports {
		if ports[i].User == "" && ports[i].Unit != "" {
			ports[i].About = about[ports[i].Unit+".service"]
		}
	}
}

// nameProfile returns the addresses in a WireGuard device profile. The rest of the file holds private keys.
func nameProfile(s string) []string {
	out := []string{}
	for _, l := range strings.Split(s, "\n") {
		k, v, _ := strings.Cut(l, "=")
		if !strings.EqualFold(strings.TrimSpace(k), "Address") {
			continue
		}
		for _, a := range strings.Split(v, ",") {
			a, _, _ = strings.Cut(strings.TrimSpace(a), "/")
			if ip, err := netip.ParseAddr(a); err == nil {
				out = append(out, ip.String())
			}
		}
	}
	return out
}

// namePeers names a peer after the device profile with its address, such as /etc/wireguard/clients/laptop.conf.
func namePeers(vpn []Tunnel, glob string) {
	names := map[string]string{}
	files, _ := filepath.Glob(glob)
	for _, f := range files {
		b, _ := os.ReadFile(f)
		for _, a := range nameProfile(string(b)) {
			names[a] = strings.TrimSuffix(filepath.Base(f), ".conf")
		}
	}
	for _, t := range vpn {
		for i := range t.Peers {
			for _, a := range strings.Split(t.Peers[i].Allowed, ",") {
				if p, ok := parseNet(a); ok && p.IsSingleIP() && t.Peers[i].Name == "" {
					t.Peers[i].Name = names[p.Addr().String()]
				}
			}
		}
	}
}
