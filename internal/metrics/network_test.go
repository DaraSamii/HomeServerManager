package metrics

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestParseUFW(t *testing.T) {
	fw := parseUFW(`Status: active
Logging: on (low)
Default: deny (incoming), allow (outgoing), deny (routed)
New profiles: skip

To                         Action      From
--                         ------      ----
22/tcp                     ALLOW IN    192.0.2.0/24               # SSH from home
Anywhere on wg0            ALLOW IN    Anywhere
2001:db8:1111:2222:3333::1 443/tcp DENY IN     Anywhere (v6)
198.51.100.0/24 on eth0    ALLOW FWD   Anywhere on wg0

`)
	want := []FWRule{
		{To: "22/tcp", Action: "ALLOW", Dir: "IN", From: "192.0.2.0/24", Comment: "SSH from home"},
		{To: "Anywhere on wg0", Action: "ALLOW", Dir: "IN", From: "Anywhere"},
		{To: "2001:db8:1111:2222:3333::1 443/tcp", Action: "DENY", Dir: "IN", From: "Anywhere (v6)"},
		{To: "198.51.100.0/24 on eth0", Action: "ALLOW", Dir: "FWD", From: "Anywhere on wg0"},
	}
	if fw.State != "active" || fw.Logging != "on (low)" || !strings.HasPrefix(fw.Defaults, "deny (incoming)") || !reflect.DeepEqual(fw.Rules, want) {
		t.Fatalf("got %+v", fw)
	}
	if fw := parseUFW("Status: inactive\n"); fw.State != "inactive" || fw.Rules == nil {
		t.Fatalf("inactive: %+v", fw)
	}
	if fw := parseUFW("something else"); fw.State != "unknown" || fw.Err == "" {
		t.Fatalf("garbage: %+v", fw)
	}
}

func TestParseSS(t *testing.T) {
	got := parseSS(`udp   UNCONN 0      0      127.0.0.53%lo:53        0.0.0.0:*    users:(("resolver",pid=9,fd=1))
tcp   LISTEN 0      128          0.0.0.0:22        0.0.0.0:*    users:(("sshd",pid=1,fd=3),("systemd",pid=1,fd=4))
tcp   LISTEN 0      128             [::]:22           [::]:*    users:(("sshd",pid=1,fd=5),("systemd",pid=1,fd=6))
tcp   LISTEN 0      128                *:80              *:*    users:(("web server",pid=2,fd=3))
tcp   LISTEN 0      128            [::1]:90           [::]:*
tcp   LISTEN 0      128       192.0.2.10:90        0.0.0.0:*
udp   UNCONN 0      0     [fe80::1]%eth0:546          [::]:*    users:(("dhcp",pid=3,fd=3))
udp   UNCONN 0      0       0.0.0.0%wg0:600        0.0.0.0:*
`)
	want := []Port{
		{Proto: "tcp", Port: 22, Program: "sshd, systemd", Scope: "all", Addrs: []string{"0.0.0.0", "::"}, pid: 1},
		{Proto: "udp", Port: 53, Program: "resolver", Scope: "local", Addrs: []string{"127.0.0.53"}, pid: 9},
		{Proto: "tcp", Port: 80, Program: "web server", Scope: "all", Addrs: []string{"*"}, pid: 2},
		{Proto: "tcp", Port: 90, Program: "", Scope: "some", Addrs: []string{"::1", "192.0.2.10"}},
		{Proto: "udp", Port: 546, Program: "dhcp", Scope: "some", Addrs: []string{"fe80::1 on eth0"}, pid: 3},
		{Proto: "udp", Port: 600, Program: "", Scope: "some", Addrs: []string{"0.0.0.0 on wg0"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

func TestParseWGDropsSecrets(t *testing.T) {
	got := parseWG("wg0\tPRIVATEKEY\tSERVERPUBLIC\t51820\toff\n" +
		"wg0\tPEERPUBLICKEY\tPRESHAREDKEY\t203.0.113.5:4000\t10.0.0.2/32\t1700000000\t100\t200\toff\n" +
		"wg0\tSHORT\t(none)\t(none)\t10.0.0.3/32\t0\t0\t0\t25\n")
	want := []Tunnel{{"wg0", 51820, []Peer{
		{"PEERPUBL", "203.0.113.5:4000", "10.0.0.2/32", 1700000000, 100, 200, "", false},
		{"SHORT", "", "10.0.0.3/32", 0, 0, 0, "", false},
	}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	b, _ := json.Marshal(got)
	if s := string(b); strings.Contains(s, "PRIVATE") || strings.Contains(s, "PRESHARED") {
		t.Fatalf("a secret key is in the output: %s", s)
	}
}

func TestParseDNS(t *testing.T) {
	if got := parseDNS("# nameserver 1.1.1.1\nsearch lan\nnameserver 192.0.2.1\n"); !reflect.DeepEqual(got, []string{"192.0.2.1"}) {
		t.Fatalf("got %v", got)
	}
}
