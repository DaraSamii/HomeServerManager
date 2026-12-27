package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/DaraSamii/HomeServerManager/internal/auth"
	"github.com/DaraSamii/HomeServerManager/internal/files"
	"github.com/DaraSamii/HomeServerManager/internal/metrics"
	"github.com/DaraSamii/HomeServerManager/internal/term"
)

func newTest(t *testing.T) (*httptest.Server, *metrics.Procs) {
	p := metrics.NewProcs("/proc", os.Getuid())
	p.Sample(time.Now())
	ui := fstest.MapFS{"index.html": {Data: []byte("<h1>hi</h1>")}}
	fm, err := files.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tm := term.NewManager("/bin/sh")
	t.Cleanup(tm.CloseAll)
	api := API(Deps{Procs: p, Sys: metrics.NewSysReader("/proc"), UID: os.Getuid(), Dash: metrics.NewCollector("/proc", "/sys", "/etc"),
		Files: fm, Term: tm, ConfigDir: t.TempDir()})
	srv := httptest.NewServer(New(Front{UI: ui, Sessions: testSessions, Cookie: testCookie,
		Check:   func(user, pw, ip string) error { return errors.New("no sign-in in this test") },
		Backend: func(string) (http.Handler, error) { return api, nil },
		Network: func() metrics.Network { return metrics.Network{DNS: []string{"192.0.2.1"}} },
		Links:   []Link{{Name: "Router", URL: "http://192.0.2.1"}}}))
	t.Cleanup(srv.Close)
	return srv, p
}

const testCookie = "hsm_test"

// All test servers share one store, so do can sign every request in with one session.
var testSessions = auth.NewSessions(time.Hour)
var testSession = testSessions.New("tester")

// do sends req with the session cookie.
func do(req *http.Request) *http.Response {
	req.AddCookie(&http.Cookie{Name: testCookie, Value: testSession})
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		panic(err)
	}
	return res
}

func get(srv *httptest.Server, path string) *http.Response {
	req, _ := http.NewRequest("GET", srv.URL+path, nil)
	return do(req)
}

func post(srv *httptest.Server, path, origin, ctype, body string) *http.Response {
	req, _ := http.NewRequest("POST", srv.URL+path, strings.NewReader(body))
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	req.Header.Set("Content-Type", ctype)
	return do(req)
}

func TestNetworkNeedsSession(t *testing.T) {
	srv, _ := newTest(t)
	res, err := http.Get(srv.URL + "/api/network")
	if err != nil || res.StatusCode != 401 {
		t.Fatalf("no session: %v %v", res, err)
	}
	var out metrics.Network
	res = get(srv, "/api/network")
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil || res.StatusCode != 200 || len(out.DNS) != 1 {
		t.Fatalf("signed in: %d %v %+v", res.StatusCode, err, out)
	}
}

func TestLinksWithoutSession(t *testing.T) {
	srv, _ := newTest(t)
	res, err := http.Get(srv.URL + "/api/links")
	if err != nil {
		t.Fatal(err)
	}
	var out []Link
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil || res.StatusCode != 200 || len(out) != 1 || out[0].Name != "Router" {
		t.Fatalf("%d %v %+v", res.StatusCode, err, out)
	}
}

func TestListIncludesSelfAndHeaders(t *testing.T) {
	srv, _ := newTest(t)
	res := get(srv, "/api/processes")
	var out struct {
		Procs []metrics.Proc
		UID   int
	}
	json.NewDecoder(res.Body).Decode(&out)
	found := false
	for _, p := range out.Procs {
		found = found || p.PID == os.Getpid()
	}
	if !found || out.UID != os.Getuid() {
		t.Fatalf("own pid missing or wrong uid (%d procs)", len(out.Procs))
	}
	if res.Header.Get("Content-Security-Policy") == "" || res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Error("security headers missing")
	}
}

func TestPostRejections(t *testing.T) {
	srv, _ := newTest(t)
	host := "http://" + strings.TrimPrefix(srv.URL, "http://")
	cases := []struct {
		name, origin, ctype, path string
		want                      int
	}{
		{"no origin", "", "application/json", "/api/processes/5/signal", 403},
		{"foreign origin", "http://evil.example", "application/json", "/api/processes/5/signal", 403},
		{"form content type", host, "application/x-www-form-urlencoded", "/api/processes/5/signal", 415},
		{"pid 1 protected", host, "application/json", "/api/processes/1/signal", 403},
		{"own pid protected", host, "application/json", "/api/processes/" + itoa(os.Getpid()) + "/signal", 403},
		{"bad pid", host, "application/json", "/api/processes/abc/signal", 400},
	}
	for _, c := range cases {
		res := post(srv, c.path, c.origin, c.ctype, `{"signal":"TERM"}`)
		if res.StatusCode != c.want {
			t.Errorf("%s: got %d want %d", c.name, res.StatusCode, c.want)
		}
	}
}

func TestSignalEndToEnd(t *testing.T) {
	srv, _ := newTest(t)
	cmd := exec.Command("sleep", "60")
	if err := cmd.Start(); err != nil {
		t.Skip(err)
	}
	go cmd.Wait()
	defer cmd.Process.Kill()
	host := "http://" + strings.TrimPrefix(srv.URL, "http://")
	res := post(srv, "/api/processes/"+itoa(cmd.Process.Pid)+"/nice", host, "application/json", `{"nice":3}`)
	if res.StatusCode != 200 {
		t.Fatalf("nice: %d", res.StatusCode)
	}
	res = post(srv, "/api/processes/"+itoa(cmd.Process.Pid)+"/signal", host, "application/json", `{"signal":"KILL"}`)
	if res.StatusCode != 200 {
		t.Fatalf("kill: %d", res.StatusCode)
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestProcessesCPUFromCollector(t *testing.T) {
	root := t.TempDir()
	w := func(s string) { os.WriteFile(filepath.Join(root, "stat"), []byte(s), 0o644) }
	c := metrics.NewCollector(root, root, root)
	w("cpu 100 0 100 800 0 0 0 0 0 0\n")
	c.Sample(time.Now())
	w("cpu 150 0 150 900 0 0 0 0 0 0\n") // +100 busy, +100 idle: 50 %
	c.Sample(time.Now().Add(time.Second))
	api := API(Deps{Procs: metrics.NewProcs(root, 0), Sys: metrics.NewSysReader(root), Dash: c})
	for range 2 { // a second request right after the first must not change the value
		rec := httptest.NewRecorder()
		api.ServeHTTP(rec, httptest.NewRequest("GET", "/api/processes", nil))
		var out struct{ Summary metrics.Summary }
		json.Unmarshal(rec.Body.Bytes(), &out)
		if out.Summary.CPU < 49.9 || out.Summary.CPU > 50.1 {
			t.Errorf("cpu %v want 50", out.Summary.CPU)
		}
	}
}
