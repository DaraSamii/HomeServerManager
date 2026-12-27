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

// Deps are the data sources the API handlers read. A worker process builds them as the signed-in Linux user.
type Deps struct {
	Procs *metrics.Procs
	Sys   *metrics.SysReader
	UID   int
	Dash  *metrics.Collector
	Files *files.Files
	Term  *term.Manager
	// ConfigDir keeps the uploaded wallpaper; empty turns the upload off.
	ConfigDir string
}

// Front is what the public-facing process needs: it serves the UI, signs users in and forwards their API calls.
type Front struct {
	UI fs.FS
	// Sessions keeps who is signed in. Cookie names the session cookie: "hsm_<port>", so two servers on one host do not clash.
	Sessions *auth.Sessions
	Cookie   string
	// Hosts are the names, besides IP addresses, that the server answers to (see auth.KnownHost).
	Hosts []string
	// Check returns nil if user may sign in with password; ip is the client address. Its error goes to the log only.
	Check func(user, password, ip string) error
	// Backend returns the handler for user's API calls: a proxy to a worker that runs as that user.
	Backend func(user string) (http.Handler, error)
	// Network reads the firewall, ports, links and VPN. The front answers it itself because ufw and wg need root.
	Network func() metrics.Network
	// Links are the buttons that open other pages. Everyone who can open the sign-in page can read them.
	Links []Link
}

// Link is one button on the dashboard and below the sign-in form.
type Link struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// New builds the front: access log, LAN and host guards, security headers, sign-in, the static UI, and every other
// /api/ call forwarded to the signed-in user's backend.
func New(f Front) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	loginRoutes(mux, f)
	if f.Network != nil {
		mux.HandleFunc("GET /api/network", func(w http.ResponseWriter, r *http.Request) {
			if _, ok := signedIn(w, r, f); ok {
				writeJSON(w, 200, f.Network())
			}
		})
	}
	// No session: the sign-in form shows the links too.
	mux.HandleFunc("GET /api/links", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, f.Links) })
	mux.Handle("/api/", forward(f))
	mux.Handle("/", http.FileServerFS(f.UI))
	return logRequests(auth.LocalOnly(auth.KnownHost(f.Hosts, secure(mux))))
}

// API builds the data routes. It has no guards of its own: only the front may reach it.
func API(d Deps) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/processes", func(w http.ResponseWriter, r *http.Request) {
		procs := d.Procs.Snapshot()
		sum := d.Sys.Read(len(procs))
		if d.Dash != nil {
			sum.CPU = d.Dash.Snapshot().CPU.Busy
		}
		writeJSON(w, 200, map[string]any{"summary": sum, "procs": procs, "uid": d.UID})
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
	return mux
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
				limit := int64(4 << 20) // room for a terminal paste or a long path list
				if r.URL.Path == "/api/login" {
					limit = 64 << 10 // anyone can send this one
				}
				r.Body = http.MaxBytesReader(w, r.Body, limit)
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
