package metrics

import (
	"reflect"
	"strings"
	"testing"
)

func TestReach(t *testing.T) {
	ufw := `Status: active
Default: deny (incoming), allow (outgoing), deny (routed)

22/tcp                     ALLOW IN    192.0.2.0/24               # SSH
137,138/udp (Samba)        ALLOW IN    192.0.2.0/24
Anywhere on wg0            ALLOW IN    10.9.0.0/24
51820/udp                  ALLOW IN    Anywhere                   (log)
51820/udp (v6)             ALLOW IN    Anywhere (v6)
25/tcp                     DENY IN     Anywhere
25/tcp                     ALLOW IN    192.0.2.0/24
6000:6007/tcp              ALLOW IN    203.0.113.7
7000/tcp                   LIMIT IN    192.0.0.0/16
192.0.2.10 7100/tcp        DENY IN     Anywhere
7100/tcp                   ALLOW IN    Anywhere
7200/tcp (v6)              ALLOW IN    Anywhere (v6)
7300                       ALLOW IN    Anywhere 4000/tcp
7400/tcp on docker0        ALLOW IN    Anywhere
7500/tcp on docker0        ALLOW IN    203.0.113.7

Anywhere on eth0           ALLOW FWD   Anywhere on wg0
`
	net := func(s string) Network {
		return Network{Firewall: parseUFW(s), VPN: []Tunnel{{Name: "wg0", Port: 51820, Peers: []Peer{{Allowed: "10.9.0.2/32", Endpoint: "192.0.2.44:5"}, {Allowed: "10.9.0.3/32", Endpoint: "203.0.113.9:5"}}}},
			Links: []Link{{Name: "eth0", Up: true, Addrs: []string{"192.0.2.10/24", "fe80::1/64"}}, {Name: "wg0", Virtual: true, Addrs: []string{"10.9.0.1/24"}}, {Name: "docker0", Virtual: true, Addrs: []string{"172.17.0.1/16"}}}}
	}
	n := net(ufw)
	cases := []struct {
		proto string
		port  int
		want  string
	}{
		{"tcp", 22, "home vpn"}, {"udp", 22, "vpn"}, {"udp", 137, "home vpn"}, {"udp", 51820, "anyone"},
		{"tcp", 25, "vpn"},               // the first matching rule wins
		{"tcp", 6003, "vpn 203.0.113.7"}, // a range, and a source that is not a known group
		{"tcp", 7000, "home vpn 192.0.0.0/16"},
		{"tcp", 7100, "anyone"}, // a block for one address only is not a block
		{"tcp", 7200, "anyone"}, // IPv6 only is still anyone
		{"tcp", 7300, "anyone"}, // a sender can choose its source port
		{"tcp", 7400, "vpn 203.0.113.7 docker0"}, {"tcp", 7500, "vpn 203.0.113.7"},
		{"udp", 68, "home vpn"}, {"tcp", 9999, "vpn"},
	}
	for _, c := range cases {
		n.Ports = append(n.Ports, Port{Proto: c.proto, Port: c.port, Scope: "all"})
	}
	n.Ports = append(n.Ports, Port{Proto: "tcp", Port: 22, Scope: "local"}, Port{Proto: "tcp", Port: 9999, Scope: "all", Program: "docker-proxy"})
	explain(&n)
	for i, c := range cases {
		if got := strings.Join(n.Ports[i].Reach, " "); got != c.want {
			t.Errorf("%s/%d: got %q, want %q", c.proto, c.port, got, c.want)
		}
	}
	if got := n.Ports[len(cases):]; len(got[0].Reach) != 0 || got[0].Reach == nil || !reflect.DeepEqual(got[1].Reach, []string{"anyone"}) {
		t.Errorf("local and docker: %+v", got)
	}
	r := n.Firewall.Rules
	if r[0].Who != "home" || r[0].Ports != "22" || r[1].Ports != "137,138" || r[1].Proto != "udp" || r[2].Who != "vpn" || r[3].Who != "anyone" || r[7].Who != "203.0.113.7" || r[15].Who != "vpn" || r[15].Dest != "anyone" {
		t.Errorf("rules: %+v", r)
	}
	if p := n.VPN[0].Peers; !p[0].Home || p[1].Home {
		t.Errorf("peers: %+v", p)
	}
	for s, want := range map[string]int{"Status: inactive\n": 1, "garbage": 0, "Status: active\nDefault: allow (incoming), allow (outgoing), deny (routed)\n": 1} {
		n := net(s)
		n.Ports = []Port{{Proto: "tcp", Port: 80, Scope: "all"}}
		if explain(&n); len(n.Ports[0].Reach) != want {
			t.Errorf("%q: %v", s, n.Ports[0].Reach)
		}
	}
}

func TestParseCgroup(t *testing.T) {
	for in, want := range map[string][3]string{
		"0::/system.slice/web.service\n":                                                 {"web", "", ""},
		"0::/user.slice/user-1000.slice/user@1000.service/app.slice/my-app.service":      {"my-app", "1000", ""},
		"0::/user.slice/user-1000.slice/session-3.scope":                                 {"", "1000", ""},
		"0::/system.slice/docker-47e6019b146b0d1884339ce4ab415245f8edb2a962b6559f.scope": {"", "", "box"},
		"0::/system.slice/-x.service":                                                    {"", "", ""}, // never a systemctl option
	} {
		unit, uid, box := parseCgroup(in)
		if unit != want[0] || uid != want[1] || box != (want[2] != "") {
			t.Errorf("%q: %q %q %v", in, unit, uid, box)
		}
	}
}

func TestNameProfile(t *testing.T) {
	got := nameProfile("[Interface]\nPrivateKey = SECRET=\nAddress = 10.9.0.2/32, 2001:db8::2/128\n[Peer]\nPresharedKey = 10.9.0.9\n")
	if !reflect.DeepEqual(got, []string{"10.9.0.2", "2001:db8::2"}) {
		t.Fatalf("got %v", got)
	}
}
