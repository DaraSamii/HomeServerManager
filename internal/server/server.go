// Package server serves the web UI and the JSON API.
package server

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strconv"

	"github.com/DaraSamii/HomeServerManager/internal/metrics"
)

// Deps are the data sources the handlers read.
type Deps struct {
	Procs *metrics.Procs
	Sys   *metrics.SysReader
	UID   int
	UI    fs.FS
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
	mux.Handle("/", http.FileServerFS(d.UI))
	return secure(mux)
}

// secure adds headers and the CSRF guard: a state-changing request must be JSON and come from the page's own origin.
func secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Cache-Control", "no-store")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			u, err := url.Parse(r.Header.Get("Origin"))
			if err != nil || u.Host == "" || u.Host != r.Host {
				writeJSON(w, 403, map[string]string{"error": "bad origin"})
				return
			}
			if r.Header.Get("Content-Type") != "application/json" {
				writeJSON(w, 415, map[string]string{"error": "content-type must be application/json"})
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 1024)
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
