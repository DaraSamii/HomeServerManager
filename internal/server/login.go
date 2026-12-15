package server

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"

	"github.com/DaraSamii/HomeServerManager/internal/auth"
)

// requireSession lets API calls through only with a live session cookie. Health and login stay open, and so do the
// static UI files: they hold no data, and the page shows the sign-in form when an API call answers 401.
func requireSession(d Deps, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p := r.URL.Path; strings.HasPrefix(p, "/api/") && p != "/api/health" && p != "/api/login" {
			c, err := r.Cookie(d.Cookie)
			if err != nil || !d.Sessions.Valid(c.Value) {
				writeJSON(w, 401, map[string]string{"error": "sign in first"})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func loginRoutes(mux *http.ServeMux, d Deps) {
	lim := auth.NewLimiter()
	mux.HandleFunc("POST /api/login", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Password string }
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			writeJSON(w, 400, map[string]string{"error": "bad json"})
			return
		}
		ip := auth.ClientIP(r)
		if !lim.Allow(ip) {
			writeJSON(w, 429, map[string]string{"error": "too many wrong passwords, try again in 15 minutes"})
			return
		}
		ok, err := auth.CheckPassword(d.PasswordFile, in.Password)
		if err != nil {
			log.Print("login: ", err) // the path and cause go to the owner's log, not to whoever is knocking
			writeJSON(w, 500, map[string]string{"error": "the server has no usable password; see its log"})
			return
		}
		if !ok {
			log.Printf("login: wrong password from %s", ip)
			writeJSON(w, 401, map[string]string{"error": "wrong password"})
			return
		}
		lim.Forgive(ip)
		// No MaxAge: the browser drops the cookie when it closes, and the server ends the session after its lifetime anyway.
		http.SetCookie(w, &http.Cookie{Name: d.Cookie, Value: d.Sessions.New(), Path: "/", HttpOnly: true,
			Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode})
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/logout", func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(d.Cookie); err == nil {
			d.Sessions.End(c.Value)
		}
		http.SetCookie(w, &http.Cookie{Name: d.Cookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true,
			Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode})
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
}
