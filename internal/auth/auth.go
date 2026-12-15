// Package auth holds login sessions, the failed-login limit and the LAN address filter. Passwords are checked by PAM
// (package pam); a session remembers which Linux user signed in.
package auth

import (
	"crypto/rand"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Sessions are random IDs with a fixed lifetime, each tied to the Linux user who signed in.
// shortcut: kept in memory, so a restart signs everyone out; store them on disk if that gets annoying.
type Sessions struct {
	mu  sync.Mutex
	m   map[string]session
	ttl time.Duration
	now func() time.Time
}

type session struct {
	user string
	exp  time.Time
}

// NewSessions makes a store whose sessions last ttl from sign-in.
func NewSessions(ttl time.Duration) *Sessions {
	return &Sessions{m: map[string]session{}, ttl: ttl, now: time.Now}
}

// New starts a session for user and returns its ID.
func (s *Sessions) New(user string) string {
	id := rand.Text()
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for k, v := range s.m { // drop expired ones so the map cannot grow without bound
		if now.After(v.exp) {
			delete(s.m, k)
		}
	}
	s.m[id] = session{user, now.Add(s.ttl)}
	return id
}

// User returns the user of a live session.
func (s *Sessions) User(id string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[id]
	if !ok || s.now().After(v.exp) {
		return "", false
	}
	return v.user, true
}

// End signs a session out.
func (s *Sessions) End(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, id)
}

// Limiter counts failed logins: at most PerIP per address and Total overall within Window. A try counts as failed
// until Forgive says otherwise.
// The total cap also stops many addresses from burning CPU on password checks; it can lock the owner out for one Window during an attack.
type Limiter struct {
	PerIP, Total int
	Window       time.Duration
	mu           sync.Mutex
	fails        map[string][]time.Time
	all          []time.Time
	now          func() time.Time
}

// NewLimiter allows 5 failures per address and 20 in all per 15 minutes.
func NewLimiter() *Limiter {
	return &Limiter{PerIP: 5, Total: 20, Window: 15 * time.Minute, fails: map[string][]time.Time{}, now: time.Now}
}

// Allow reports whether ip may try a password now, and if so counts the try at once, so parallel requests cannot all
// pass before the first failure is recorded. Call Forgive after a correct password.
func (l *Limiter) Allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	cut := now.Add(-l.Window)
	l.all = recent(l.all, cut)
	for k, v := range l.fails {
		if v = recent(v, cut); len(v) == 0 {
			delete(l.fails, k)
		} else {
			l.fails[k] = v
		}
	}
	if len(l.fails[ip]) >= l.PerIP || len(l.all) >= l.Total {
		return false
	}
	l.fails[ip] = append(l.fails[ip], now)
	l.all = append(l.all, now)
	return true
}

// Forgive takes back the try Allow counted for ip, after the password was right.
func (l *Limiter) Forgive(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if v := l.fails[ip]; len(v) > 0 {
		if l.fails[ip] = v[:len(v)-1]; len(v) == 1 {
			delete(l.fails, ip)
		}
	}
	if len(l.all) > 0 {
		l.all = l.all[:len(l.all)-1] // the newest entry: only the count matters
	}
}

func recent(ts []time.Time, cut time.Time) []time.Time {
	i := 0
	for i < len(ts) && ts[i].Before(cut) {
		i++
	}
	return ts[i:]
}

// ClientIP is the address part of r.RemoteAddr. There is no proxy in front, so forwarding headers are ignored.
func ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// LocalOnly refuses requests whose address is not loopback, private (net.IP.IsPrivate: 10/8, 172.16/12, 192.168/16,
// fc00::/7) or link-local, so a port forwarded by mistake does not open the server to the internet. It is a second
// guard only: the Go docs warn that "private" is not a security property, and the password stays the real lock.
// shortcut: VPN ranges such as Tailscale's 100.64.0.0/10 are refused too; add an allow-list flag if one is needed.
func LocalOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := net.ParseIP(ClientIP(r))
		if ip == nil || !(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()) {
			http.Error(w, "only the local network may use this server", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// KnownHost refuses requests whose Host header is not an IP address or one of names. Without it a web page could point
// its own domain at this server (DNS rebinding) and try passwords from the visitor's browser: the Origin check passes
// there because the attacker's domain is both the origin and the host. Names are compared without case or port.
func KnownHost(names []string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		host = strings.TrimSuffix(strings.Trim(host, "[]"), ".")
		ok := net.ParseIP(host) != nil
		for _, n := range names {
			ok = ok || strings.EqualFold(host, n)
		}
		if !ok {
			http.Error(w, "unknown host name; open this server by its IP address or host name", http.StatusMisdirectedRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}
