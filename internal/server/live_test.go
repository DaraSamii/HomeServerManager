package server

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/DaraSamii/HomeServerManager/internal/auth"
)

func TestLogin(t *testing.T) {
	var asked []string // users whose backend was requested
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" {
			t.Error("session cookie forwarded to the backend")
		}
		w.Write([]byte("api " + r.URL.Path))
	})
	srv := httptest.NewServer(New(Front{UI: fstest.MapFS{"index.html": {Data: []byte("hi")}}, Sessions: auth.NewSessions(time.Hour), Cookie: "hsm_1",
		Check: func(user, pw, ip string) error {
			if user == "alice" && pw == "right password" && ip == "127.0.0.1" {
				return nil
			}
			return errors.New("refused")
		},
		Backend: func(user string) (http.Handler, error) {
			asked = append(asked, user)
			if user == "broken" {
				return nil, errors.New("no worker")
			}
			return api, nil
		}}))
	defer srv.Close()
	send := func(path, body string, c *http.Cookie) *http.Response {
		req, _ := http.NewRequest("POST", srv.URL+path, strings.NewReader(body))
		req.Header.Set("Origin", srv.URL)
		req.Header.Set("Content-Type", "application/json")
		if c != nil {
			req.AddCookie(c)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	getWith := func(c *http.Cookie) (int, string) {
		req, _ := http.NewRequest("GET", srv.URL+"/api/processes", nil)
		req.AddCookie(c)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}

	for path, want := range map[string]int{"/api/processes": 401, "/api/health": 200, "/": 200} {
		if res, _ := http.Get(srv.URL + path); res.StatusCode != want {
			t.Errorf("GET %s without cookie: %d want %d", path, res.StatusCode, want)
		}
	}
	for _, body := range []string{`{"user":"alice","password":"wrong"}`, `{"user":"bob","password":"right password"}`} {
		res := send("/api/login", body, nil)
		b, _ := io.ReadAll(res.Body)
		if res.StatusCode != 401 || len(res.Cookies()) != 0 || !strings.Contains(string(b), "wrong user name or password") {
			t.Errorf("%s: %d %v %s", body, res.StatusCode, res.Cookies(), b)
		}
	}
	res := send("/api/login", `{"user":"alice","password":"right password"}`, nil)
	c := res.Cookies()
	if res.StatusCode != 200 || len(c) != 1 || c[0].Name != "hsm_1" || !c[0].HttpOnly || c[0].SameSite != http.SameSiteStrictMode || c[0].Secure {
		t.Fatalf("login: %d %+v", res.StatusCode, c)
	}
	if code, body := getWith(c[0]); code != 200 || body != "api /api/processes" || len(asked) != 1 || asked[0] != "alice" {
		t.Errorf("with session: %d %q, backends %v", code, body, asked)
	}
	if code, _ := getWith(&http.Cookie{Name: "hsm_1", Value: "made-up"}); code != 401 {
		t.Errorf("made-up session: %d", code)
	}
	send("/api/logout", "{}", c[0])
	if code, _ := getWith(c[0]); code != 401 {
		t.Errorf("after logout: %d", code)
	}

	for range 18 { // with the 2 above, 20 wrong passwords from this address
		send("/api/login", `{"user":"alice","password":"wrong"}`, nil)
	}
	if res := send("/api/login", `{"user":"alice","password":"right password"}`, nil); res.StatusCode != 429 {
		t.Errorf("after 20 failures: %d want 429", res.StatusCode)
	}
}

// TestBackendError checks that a worker that cannot start gives 502, not a crash or a silent 200.
func TestBackendError(t *testing.T) {
	ss := auth.NewSessions(time.Hour)
	srv := httptest.NewServer(New(Front{UI: fstest.MapFS{}, Sessions: ss, Cookie: "c",
		Check:   func(string, string, string) error { return nil },
		Backend: func(string) (http.Handler, error) { return nil, errors.New("no worker") }}))
	defer srv.Close()
	req, _ := http.NewRequest("GET", srv.URL+"/api/files", nil)
	req.AddCookie(&http.Cookie{Name: "c", Value: ss.New("broken")})
	if res, _ := http.DefaultClient.Do(req); res.StatusCode != 502 {
		t.Errorf("got %d want 502", res.StatusCode)
	}
}

// TestLogAbort checks that a request the proxy aborts (a terminal stream the browser dropped) is still logged.
func TestLogAbort(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	ss := auth.NewSessions(time.Hour)
	srv := httptest.NewServer(New(Front{UI: fstest.MapFS{}, Sessions: ss, Cookie: "c",
		Check: func(string, string, string) error { return nil },
		Backend: func(string) (http.Handler, error) {
			return http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }), nil
		}}))
	defer srv.Close()
	req, _ := http.NewRequest("GET", srv.URL+"/api/term/x/stream", nil)
	req.AddCookie(&http.Cookie{Name: "c", Value: ss.New("alice")})
	http.DefaultClient.Do(req) // the server drops the connection: an error is expected
	srv.Close()                // waits for the handler, so the log line is written
	if !strings.Contains(buf.String(), "GET /api/term/x/stream user=alice") {
		t.Errorf("aborted request not logged: %q", buf.String())
	}
}

func TestDashboard(t *testing.T) {
	srv, _ := newTest(t)
	var out struct {
		Now struct {
			Host struct{ Kernel string }
			Mem  struct{ Total uint64 }
		}
		History []json.RawMessage
		Top     map[string][]json.RawMessage
	}
	res := get(srv, "/api/dashboard?since=0")
	json.NewDecoder(res.Body).Decode(&out)
	// newTest does not run the collector, so history is empty and Now is zero; this checks the route and shape only.
	if res.StatusCode != 200 || out.Top["cpu"] == nil {
		t.Fatalf("dashboard: %d %+v", res.StatusCode, out)
	}
}

func TestFilesRoutes(t *testing.T) {
	srv, _ := newTest(t)
	host := "http://" + strings.TrimPrefix(srv.URL, "http://")
	js := func(path, body string) int { return post(srv, path, host, "application/json", body).StatusCode }

	if c := js("/api/files/mkdir", `{"dir":"","name":"docs"}`); c != 200 {
		t.Fatalf("mkdir: %d", c)
	}
	if c := js("/api/files/mkdir", `{"dir":"","name":"docs"}`); c != 409 {
		t.Errorf("mkdir twice: %d want 409", c)
	}
	if c := js("/api/files/mkdir", `{"dir":"","name":"../x"}`); c != 400 {
		t.Errorf("slash in name: %d want 400", c)
	}

	if c := js("/api/files/mkdir", `{"dir":"","name":"big","x":"`+strings.Repeat("a", 100<<10)+`"}`); c != 200 {
		t.Errorf("100 KiB body: %d want 200", c)
	}
	if c := js("/api/login", `{"user":"`+strings.Repeat("a", 100<<10)+`"}`); c != 400 {
		t.Errorf("100 KiB sign-in: %d want 400", c)
	}

	req, _ := http.NewRequest("PUT", srv.URL+"/api/files/upload?dir=docs&name=a.html", strings.NewReader("<script>x</script>"))
	req.Header.Set("Origin", host)
	req.Header.Set("Content-Type", "application/octet-stream")
	if res := do(req); res.StatusCode != 200 {
		t.Fatalf("upload: %d", res.StatusCode)
	}
	req, _ = http.NewRequest("PUT", srv.URL+"/api/files/upload?dir=docs&name=b", strings.NewReader("x"))
	req.Header.Set("Origin", "http://evil.example")
	req.Header.Set("Content-Type", "application/octet-stream")
	if res := do(req); res.StatusCode != 403 {
		t.Errorf("cross-origin upload: %d want 403", res.StatusCode)
	}

	save := func(q, origin string) int {
		req, _ := http.NewRequest("PUT", srv.URL+"/api/files/save?"+q, strings.NewReader("<p>edited</p>"))
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/octet-stream")
		return do(req).StatusCode
	}
	if c := save("path=docs/a.html&mtime=1", host); c != 409 {
		t.Errorf("save with a stale mtime: %d want 409", c)
	}
	if c := save("path=docs/a.html", "http://evil.example"); c != 403 {
		t.Errorf("cross-origin save: %d want 403", c)
	}
	if c := save("path=docs/a.html", host); c != 200 {
		t.Fatalf("save: %d", c)
	}
	if b, _ := io.ReadAll(get(srv, "/api/files/download?path=docs/a.html").Body); string(b) != "<p>edited</p>" {
		t.Fatalf("saved text: %q", b)
	}
	req, _ = http.NewRequest("PUT", srv.URL+"/api/files/save?path=docs/a.html", strings.NewReader("<script>x</script>")) // put the upload's text back for the checks below
	req.Header.Set("Origin", host)
	req.Header.Set("Content-Type", "application/octet-stream")
	do(req)

	res := get(srv, "/api/files/download?path=docs/a.html&inline=1")
	b, _ := io.ReadAll(res.Body)
	if string(b) != "<script>x</script>" || res.Header.Get("Content-Type") != "application/octet-stream" ||
		!strings.HasPrefix(res.Header.Get("Content-Security-Policy"), "sandbox") || !strings.HasPrefix(res.Header.Get("Content-Disposition"), "attachment") {
		t.Errorf("html download must be a sandboxed attachment: %v", res.Header)
	}
	if res := get(srv, "/api/files/download?path=../../etc/passwd"); res.StatusCode != 404 {
		t.Errorf("escape: %d want 404 (path is cleaned to home/etc/passwd)", res.StatusCode)
	}

	var list struct{ Entries []struct{ Name string } }
	json.NewDecoder(get(srv, "/api/files/list?path=docs").Body).Decode(&list)
	if len(list.Entries) != 1 || list.Entries[0].Name != "a.html" {
		t.Errorf("list: %+v", list)
	}
	if c := js("/api/files/trash", `{"paths":["docs/a.html"]}`); c != 200 {
		t.Fatalf("trash: %d", c)
	}
	var tr struct{ Entries []struct{ Name, Orig string } }
	json.NewDecoder(get(srv, "/api/files/trash").Body).Decode(&tr)
	if len(tr.Entries) != 1 || tr.Entries[0].Orig != "docs/a.html" {
		t.Fatalf("trash list: %+v", tr)
	}
	if c := js("/api/files/restore", `{"names":["a.html"]}`); c != 200 {
		t.Fatalf("restore: %d", c)
	}
	if res := get(srv, "/api/files/stat?path=docs/a.html"); res.StatusCode != 200 {
		t.Errorf("restored file missing: %d", res.StatusCode)
	}
	if res := get(srv, "/api/files/zip?path=docs"); res.StatusCode != 200 || res.Header.Get("Content-Type") != "application/zip" {
		t.Errorf("zip: %d", res.StatusCode)
	}
}

func TestTerminal(t *testing.T) {
	srv, _ := newTest(t)
	host := "http://" + strings.TrimPrefix(srv.URL, "http://")
	res := post(srv, "/api/term", host, "application/json", `{"cols":80,"rows":24}`)
	var info struct{ ID string }
	json.NewDecoder(res.Body).Decode(&info)
	if res.StatusCode != 200 || info.ID == "" {
		t.Fatalf("start: %d", res.StatusCode)
	}

	stream := get(srv, "/api/term/"+info.ID+"/stream")
	if stream.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("stream type %q", stream.Header.Get("Content-Type"))
	}
	if c := post(srv, "/api/term/"+info.ID+"/input", host, "application/json", `{"data":"echo hsm-$((6*7))\n"}`).StatusCode; c != 200 {
		t.Fatalf("input: %d", c)
	}

	got := make(chan string, 1)
	go func() {
		var all strings.Builder
		sc := bufio.NewScanner(stream.Body)
		for sc.Scan() {
			if d, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				b, _ := base64.StdEncoding.DecodeString(d)
				all.Write(b)
				if strings.Contains(all.String(), "hsm-42") { // the shell computed it, so input reached the PTY
					got <- "ok"
					return
				}
			}
			if sc.Text() == "event: exit" {
				got <- "exit"
				return
			}
		}
		got <- "eof"
	}()
	select {
	case r := <-got:
		if r != "ok" {
			t.Fatalf("stream ended: %s", r)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no shell output")
	}

	if c := post(srv, "/api/term/"+info.ID+"/resize", host, "application/json", `{"cols":0,"rows":5}`).StatusCode; c != 400 {
		t.Errorf("bad resize: %d want 400", c)
	}
	req, _ := http.NewRequest("DELETE", srv.URL+"/api/term/"+info.ID, nil)
	req.Header.Set("Origin", host)
	req.Header.Set("Content-Type", "application/json")
	if res := do(req); res.StatusCode != 200 {
		t.Fatalf("close: %d", res.StatusCode)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		var l []json.RawMessage
		json.NewDecoder(get(srv, "/api/term").Body).Decode(&l)
		if len(l) == 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("session still listed after close")
}

func TestWallpaper(t *testing.T) {
	srv, _ := newTest(t)
	host := "http://" + strings.TrimPrefix(srv.URL, "http://")
	put := func(body, origin string) int {
		req, _ := http.NewRequest("PUT", srv.URL+"/api/wallpaper", strings.NewReader(body))
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/octet-stream")
		return do(req).StatusCode
	}
	if c := get(srv, "/api/wallpaper").StatusCode; c != 404 {
		t.Errorf("before upload: %d want 404", c)
	}
	png := "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"
	if c := put(png, host); c != 200 {
		t.Fatalf("png upload: %d", c)
	}
	if c := put("<svg xmlns='http://www.w3.org/2000/svg'></svg>", host); c != 415 {
		t.Errorf("svg upload: %d want 415", c)
	}
	if c := put(png, "http://evil.example"); c != 403 {
		t.Errorf("cross-origin upload: %d want 403", c)
	}
	res := get(srv, "/api/wallpaper")
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || string(b) != png || res.Header.Get("Content-Type") != "image/png" {
		t.Errorf("get: %d %q %q", res.StatusCode, res.Header.Get("Content-Type"), b)
	}
}
