// Package server serves the web UI and the JSON API.
package server

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"strconv"

	"github.com/DaraSamii/HomeServerManager/internal/auth"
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
	// PasswordFile holds this instance's password hash (auth.SetPassword).
	PasswordFile string
	// Sessions keeps who is signed in. Cookie names the session cookie: "hsm_<port>", so two instances on one host do not clash.
	Sessions *auth.Sessions
	Cookie   string
	Dash     *metrics.Collector
	Files    *files.Files
	Term     *term.Manager
	// Hosts are the names, besides IP addresses, that the server answers to (see auth.KnownHost).
	Hosts []string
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
	loginRoutes(mux, d)
	mux.Handle("/", http.FileServerFS(d.UI))
	return auth.LocalOnly(auth.KnownHost(d.Hosts, secure(requireSession(d, mux))))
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
