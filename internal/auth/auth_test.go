package auth

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPassword(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "password")
	if _, err := CheckPassword(p, "x"); !errors.Is(err, ErrNoPassword) {
		t.Fatalf("missing file: %v", err)
	}
	if SetPassword(p, "short") == nil {
		t.Error("accepted a 5-character password")
	}
	start := time.Now()
	if err := SetPassword(p, "correct horse"); err != nil {
		t.Fatal(err)
	}
	t.Logf("one hash took %v", time.Since(start))
	if st, _ := os.Stat(p); st.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want 0600", st.Mode().Perm())
	}
	for pw, want := range map[string]bool{"correct horse": true, "correct hors": false, "": false} {
		if ok, err := CheckPassword(p, pw); ok != want || err != nil {
			t.Errorf("%q: got %v %v", pw, ok, err)
		}
	}
	os.WriteFile(p, []byte("garbage"), 0o600)
	if _, err := CheckPassword(p, "correct horse"); err == nil {
		t.Error("damaged file gave no error")
	}
}

func TestSessions(t *testing.T) {
	now := time.Unix(1000, 0)
	s := NewSessions(time.Hour)
	s.now = func() time.Time { return now }
	a := s.New()
	if !s.Valid(a) || s.Valid("") || s.Valid("other") {
		t.Fatal("fresh session check wrong")
	}
	now = now.Add(2 * time.Hour)
	if s.Valid(a) {
		t.Error("expired session still valid")
	}
	b := s.New() // also prunes a
	if len(s.m) != 1 || !s.Valid(b) {
		t.Errorf("prune: %d left", len(s.m))
	}
	s.End(b)
	if s.Valid(b) {
		t.Error("ended session still valid")
	}
}

func TestLimiter(t *testing.T) {
	now := time.Unix(1000, 0)
	l := NewLimiter()
	l.now = func() time.Time { return now }
	for range 5 {
		if !l.Allow("10.0.0.2") {
			t.Fatal("blocked too early")
		}
	}
	if l.Allow("10.0.0.2") {
		t.Error("6th try allowed")
	}
	l.Forgive("10.0.0.2")
	if !l.Allow("10.0.0.2") {
		t.Error("a forgiven try still counts")
	}
	if !l.Allow("10.0.0.3") { // 6 tries in all so far
		t.Error("other address blocked")
	}
	for i := range 14 {
		l.Allow(string(rune('a' + i)))
	}
	if l.Allow("10.0.0.3") {
		t.Error("total cap not applied")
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
	if n.Load() != 5 {
		t.Errorf("%d parallel tries allowed, want 5", n.Load())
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
