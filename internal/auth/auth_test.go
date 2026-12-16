package auth

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSessions(t *testing.T) {
	now := time.Unix(1000, 0)
	s := NewSessions(time.Hour)
	s.now = func() time.Time { return now }
	a := s.New("alice")
	if u, ok := s.User(a); !ok || u != "alice" {
		t.Fatalf("fresh session: %q %v", u, ok)
	}
	if _, ok := s.User(""); ok {
		t.Error("empty ID valid")
	}
	if _, ok := s.User("other"); ok {
		t.Error("unknown ID valid")
	}
	now = now.Add(2 * time.Hour)
	if _, ok := s.User(a); ok {
		t.Error("expired session still valid")
	}
	b := s.New("bob") // also prunes a
	if u, _ := s.User(b); len(s.m) != 1 || u != "bob" {
		t.Errorf("prune: %d left, user %q", len(s.m), u)
	}
	s.End(b)
	if _, ok := s.User(b); ok {
		t.Error("ended session still valid")
	}
}

func TestLimiter(t *testing.T) {
	now := time.Unix(1000, 0)
	l := NewLimiter()
	l.now = func() time.Time { return now }
	for range 20 {
		if !l.Allow("10.0.0.2") {
			t.Fatal("blocked too early")
		}
	}
	if l.Allow("10.0.0.2") {
		t.Error("21st try allowed")
	}
	l.Forgive("10.0.0.2")
	if !l.Allow("10.0.0.2") {
		t.Error("a forgiven try still counts")
	}
	if !l.Allow("10.0.0.3") { // 21 tries in all so far
		t.Error("other address blocked")
	}
	for i := range 30 {
		l.Allow(string(rune('a' + i)))
	}
	if !l.Allow("10.0.0.3") {
		t.Error("tries from other addresses blocked this one")
	}
	now = now.Add(16 * time.Minute)
	if !l.Allow("10.0.0.2") || len(l.fails) != 1 {
		t.Error("window did not expire")
	}
}

func TestLimiterParallel(t *testing.T) {
	l := NewLimiter()
	var wg sync.WaitGroup
	var n atomic.Int32
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if l.Allow("10.0.0.2") {
				n.Add(1)
			}
		}()
	}
	wg.Wait()
	if n.Load() != 20 {
		t.Errorf("%d parallel tries allowed, want 20", n.Load())
	}
}

func TestLocalOnly(t *testing.T) {
	h := LocalOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	for addr, want := range map[string]int{
		"127.0.0.1:5": 200, "[::1]:5": 200, "192.168.1.20:5": 200, "10.1.2.3:5": 200, "172.20.0.1:5": 200,
		"[fd00::1]:5": 200, "[fe80::1]:5": 200, "8.8.8.8:5": 403, "[2001:db8::1]:5": 403, "100.64.0.1:5": 403, "junk": 403,
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = addr
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("%s: got %d, want %d", addr, w.Code, want)
		}
	}
}

func TestKnownHost(t *testing.T) {
	h := KnownHost([]string{"localhost", "nas", "nas.local"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	for host, want := range map[string]int{
		"127.0.0.1:8787": 200, "192.168.1.5": 200, "[::1]:8787": 200, "localhost:8787": 200, "NAS.local:8787": 200,
		"nas.local.:8787": 200, "evil.example:8787": 421, "nas.evil.example": 421, "": 421,
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Host = host
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("%q: got %d, want %d", host, w.Code, want)
		}
	}
}

func TestFromProxy(t *testing.T) {
	var got string
	h := FromProxy(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = ClientIP(r) }))
	for _, c := range []struct {
		peer string
		xff  []string // nil: no header
		want string
	}{
		{"127.0.0.1:5", []string{"192.168.2.25"}, "192.168.2.25"},
		{"[::1]:5", []string{"8.8.8.8, 192.168.2.36"}, "192.168.2.36"},       // only the proxy's own entry counts
		{"127.0.0.1:5", []string{"8.8.8.8", "192.168.2.36"}, "192.168.2.36"}, // two header lines: the last one
		{"127.0.0.1:5", []string{"fd00::1"}, "fd00::1"},
		{"127.0.0.1:5", nil, "127.0.0.1"},
		{"127.0.0.1:5", []string{""}, "400"},
		{"127.0.0.1:5", []string{"1.2.3.4,"}, "400"},
		{"127.0.0.1:5", []string{"junk"}, "400"},
		{"127.0.0.1:5", []string{"1.2.3.4:99"}, "400"},
		{"192.168.2.25:5", []string{"127.0.0.1"}, "192.168.2.25"}, // a device on the LAN cannot pick its address
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.peer
		for _, v := range c.xff {
			r.Header.Add("X-Forwarded-For", v)
		}
		got = ""
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code == 400 {
			got = "400"
		}
		if got != c.want {
			t.Errorf("%s with %q: got %s, want %s", c.peer, c.xff, got, c.want)
		}
	}
}
