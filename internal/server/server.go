// Package server serves the web UI and the JSON API.
package server

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/DaraSamii/HomeServerManager/internal/files"
	"github.com/DaraSamii/HomeServerManager/internal/metrics"
	"github.com/DaraSamii/HomeServerManager/internal/term"
)

// Deps are the data sources the handlers read.
type Deps struct {
	Procs *metrics.Procs
	Sys   *metrics.SysReader
	UID   int
	UI    fs.FS
	// Token is the start-up secret; the page trades ?token= for a cookie. shortcut: one shared secret, replace with PAM login in M1.
	Token string
	Dash  *metrics.Collector
	Files *files.Files
	Term  *term.Manager
	// ConfigDir keeps the uploaded wallpaper; empty turns the upload off.
	ConfigDir string
}

// New builds the handler tree.
func New(d Deps) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("GET /api/processes", func(w http.ResponseWriter, r *http.Request) {
		procs := d.Procs.Snapshot()
		writeJSON(w, 200, map[string]any{"summary": d.Sys.Read(len(procs)), "procs": procs, "uid": d.UID})
	})
	mux.HandleFunc("POST /api/processes/{pid}/signal", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Signal string }
		if pid, ok := decode(w, r, &in); ok {
			reply(w, d.Procs.Signal(pid, in.Signal))
		}
	})
	mux.HandleFunc("POST /api/processes/{pid}/nice", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Nice int }
		if pid, ok := decode(w, r, &in); ok {
			reply(w, d.Procs.Renice(pid, in.Nice))
		}
	})
	if d.Dash != nil {
		mux.HandleFunc("GET /api/dashboard", func(w http.ResponseWriter, r *http.Request) {
			since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
			writeJSON(w, 200, map[string]any{"now": d.Dash.Snapshot(), "history": d.Dash.History(since), "top": metrics.Top(d.Procs.Snapshot(), 5)})
		})
	}
	if d.Files != nil {
		filesRoutes(mux, d.Files)
	}
	if d.Term != nil && d.Files != nil {
		termRoutes(mux, d.Term, d.Files.Home)
	}
	if d.ConfigDir != "" {
		wallpaper(mux, d.ConfigDir)
	}
	mux.Handle("/", http.FileServerFS(d.UI))
	return secure(auth(d.Token, mux))
}

const cookieName = "hsm_token"

// auth trades a correct ?token= for an HttpOnly cookie and requires that cookie on every API route but health.
// The static UI files hold no data, so they load without it and show a "use the start-up link" notice on 401.
func auth(token string, next http.Handler) http.Handler {
	ok := func(v string) bool { return token != "" && subtle.ConstantTimeCompare([]byte(v), []byte(token)) == 1 }
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if q := r.URL.Query().Get("token"); q != "" && r.Method == http.MethodGet {
			if !ok(q) {
				http.Error(w, "wrong token", http.StatusUnauthorized)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: cookieName, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(w, r, r.URL.Path, http.StatusSeeOther) // drop the token from the address bar and history
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api/health" {
			c, err := r.Cookie(cookieName)
			if err != nil || !ok(c.Value) {
				writeJSON(w, 401, map[string]string{"error": "open the link the server printed at start-up"})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// secure adds headers and the CSRF guard: a state-changing request must be JSON and come from the page's own origin.
func secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		// Scripts load only from this server. Inline styles are allowed because xterm.js injects <style> elements.
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Cache-Control", "no-store")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			u, err := url.Parse(r.Header.Get("Origin"))
			if err != nil || u.Host == "" || u.Host != r.Host {
				writeJSON(w, 403, map[string]string{"error": "bad origin"})
				return
			}
			want := "application/json"
			if r.Method == http.MethodPut && (r.URL.Path == "/api/files/upload" || r.URL.Path == "/api/files/save" || r.URL.Path == "/api/wallpaper") {
				want = "application/octet-stream" // a raw file body; upload size is limited by the disk, save and wallpaper by their handlers
			} else {
				r.Body = http.MaxBytesReader(w, r.Body, 64<<10) // room for a terminal paste or a long path list
			}
			if r.Header.Get("Content-Type") != want {
				writeJSON(w, 415, map[string]string{"error": "content-type must be " + want})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func decode(w http.ResponseWriter, r *http.Request, in any) (int, bool) {
	pid, err := strconv.Atoi(r.PathValue("pid"))
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad pid"})
		return 0, false
	}
	if err := json.NewDecoder(r.Body).Decode(in); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad json"})
		return 0, false
	}
	return pid, true
}

func reply(w http.ResponseWriter, err error) {
	switch {
	case err == nil:
		writeJSON(w, 200, map[string]bool{"ok": true})
	case errors.Is(err, metrics.ErrRefused):
		writeJSON(w, 403, map[string]string{"error": err.Error()})
	default: // includes EPERM from the kernel, unknown signal, bad nice
		writeJSON(w, 400, map[string]string{"error": err.Error()})
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

// CheckLoopback refuses any listen address that is not a loopback IP. There is no login yet (M1),
// so the server must not be reachable from the network.
func CheckLoopback(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if host == "localhost" {
		return nil
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return errors.New("refusing to listen on " + addr + ": no login exists yet, use a loopback address")
	}
	return nil
}
