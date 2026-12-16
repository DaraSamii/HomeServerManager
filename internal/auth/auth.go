// Package auth holds login sessions, the per-address failed-login limit and the LAN address filter. Passwords are checked by PAM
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

// Limiter counts failed logins: at most PerIP per address within Window. A try counts as failed until Forgive says otherwise.
// No overall cap (Dara, 2026-12-15): one device must not be able to lock everyone out; many addresses can still guess in parallel.
type Limiter struct {
	PerIP  int
	Window time.Duration
	mu     sync.Mutex
	fails  map[string][]time.Time
	now    func() time.Time
}

// NewLimiter allows 20 failures per address per 15 minutes.
func NewLimiter() *Limiter {
	return &Limiter{PerIP: 20, Window: 15 * time.Minute, fails: map[string][]time.Time{}, now: time.Now}
}

// Allow reports whether ip may try a password now, and if so counts the try at once, so parallel requests cannot all
// pass before the first failure is recorded. Call Forgive after a correct password.
func (l *Limiter) Allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	cut := now.Add(-l.Window)
	for k, v := range l.fails {
		if v = recent(v, cut); len(v) == 0 {
			delete(l.fails, k)
		} else {
			l.fails[k] = v
		}
	}
	if len(l.fails[ip]) >= l.PerIP {
		return false
	}
	l.fails[ip] = append(l.fails[ip], now)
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
}

func recent(ts []time.Time, cut time.Time) []time.Time {
	i := 0
	for i < len(ts) && ts[i].Before(cut) {
		i++
	}
	return ts[i:]
}

// ClientIP is the address part of r.RemoteAddr. Forwarding headers are ignored here: FromProxy reads them, when it is on.
func ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// FromProxy trusts a reverse proxy on this machine: for a request from a loopback address, it sets RemoteAddr to the
// last address in X-Forwarded-For, which the proxy added. Then the sign-in limit, LocalOnly and the log see each
// device, not the proxy. A request from any other address keeps its own. A loopback request whose last entry is not
// an IP gets 400.
// shortcut: every local process is trusted like the proxy, so a local user can choose an address and pass the
// sign-in limit. Fine while all local users are trusted; else listen on a unix socket that only the proxy can open.
func FromProxy(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peer := net.ParseIP(ClientIP(r))
		xff := r.Header.Values("X-Forwarded-For")
		if peer == nil || !peer.IsLoopback() || len(xff) == 0 {
			next.ServeHTTP(w, r)
			return
		}
		parts := strings.Split(xff[len(xff)-1], ",")
		ip := net.ParseIP(strings.TrimSpace(parts[len(parts)-1]))
		if ip == nil { // fail closed: never fall back to the trusted loopback address
			http.Error(w, "bad X-Forwarded-For", http.StatusBadRequest)
			return
		}
		r = r.Clone(r.Context())
		r.RemoteAddr = net.JoinHostPort(ip.String(), "0") // the proxy does not send the port; nothing reads it
		next.ServeHTTP(w, r)
	})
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
