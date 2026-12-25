package server

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"time"

	"github.com/DaraSamii/HomeServerManager/internal/auth"
)

// forward sends an API call to the signed-in user's backend, or answers 401. The static UI files stay open: they hold
// no data, and the page shows the sign-in form when an API call answers 401.
func forward(f Front) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, ok := signedIn(w, r, f)
		if !ok {
			return
		}
		h, err := f.Backend(user)
		if err != nil {
			log.Printf("worker for %s: %v", user, err)
			writeJSON(w, 502, map[string]string{"error": "the server could not start your session; see its log"})
			return
		}
		r.Header.Del("Cookie") // the worker has no use for the session ID
		h.ServeHTTP(w, r)
	})
}

// signedIn returns the session's user, or answers 401.
func signedIn(w http.ResponseWriter, r *http.Request, f Front) (string, bool) {
	if c, err := r.Cookie(f.Cookie); err == nil {
		if user, ok := f.Sessions.User(c.Value); ok {
			setUser(r, user)
			return user, true
		}
	}
	writeJSON(w, 401, map[string]string{"error": "sign in first"})
	return "", false
}

func loginRoutes(mux *http.ServeMux, f Front) {
	lim := auth.NewLimiter()
	mux.HandleFunc("POST /api/login", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ User, Password string }
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			writeJSON(w, 400, map[string]string{"error": "bad json"})
			return
		}
		ip := auth.ClientIP(r)
		if !lim.Allow(ip) {
			log.Printf("login: too many failures from %s", ip)
			writeJSON(w, 429, map[string]string{"error": "too many wrong passwords, try again in 15 minutes"})
			return
		}
		// One answer for an unknown user and a wrong password, so the reply does not say which names exist.
		if err := f.Check(in.User, in.Password, ip); err != nil {
			log.Printf("login: refused from %s: %v", ip, err) // Check names the user only if they are allowed
			writeJSON(w, 401, map[string]string{"error": "wrong user name or password"})
			return
		}
		lim.Forgive(ip)
		setUser(r, in.User)
		log.Printf("login: %s signed in from %s", in.User, ip)
		// No MaxAge: the browser drops the cookie when it closes, and the server ends the session after its lifetime anyway.
		http.SetCookie(w, &http.Cookie{Name: f.Cookie, Value: f.Sessions.New(in.User), Path: "/", HttpOnly: true,
			Secure: secureConn(r), SameSite: http.SameSiteStrictMode})
		writeJSON(w, 200, map[string]any{"ok": true, "user": in.User})
	})
	mux.HandleFunc("POST /api/logout", func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(f.Cookie); err == nil {
			if user, ok := f.Sessions.User(c.Value); ok {
				setUser(r, user)
				log.Printf("login: %s signed out", user)
			}
			f.Sessions.End(c.Value)
		}
		http.SetCookie(w, &http.Cookie{Name: f.Cookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true,
			Secure: secureConn(r), SameSite: http.SameSiteStrictMode})
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
}

type userKey struct{}

// setUser tells logRequests who made the request.
func setUser(r *http.Request, user string) {
	if p, ok := r.Context().Value(userKey{}).(*string); ok {
		*p = user
	}
}

// recorder notes the status code. Unwrap lets http.ResponseController reach Flush for the terminal stream.
type recorder struct {
	http.ResponseWriter
	code int
}

func (r *recorder) WriteHeader(code int) {
	if r.code == 0 {
		r.code = code
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *recorder) Write(b []byte) (int, error) {
	if r.code == 0 {
		r.code = 200
	}
	return r.ResponseWriter.Write(b)
}

func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// logRequests writes one line per request: status, method, URL, user, client address and time taken. The dashboard,
// process and network polls are left out when they succeed.
func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start, user, rec := time.Now(), new(string), &recorder{ResponseWriter: w}
		defer func() { // deferred: the proxy ends a stream the browser dropped with panic(http.ErrAbortHandler)
			code := rec.code
			if code == 0 {
				code = 200
			}
			if code < 400 && r.Method == http.MethodGet && (r.URL.Path == "/api/dashboard" || r.URL.Path == "/api/processes" || r.URL.Path == "/api/network") {
				return
			}
			if *user == "" {
				*user = "-"
			}
			log.Printf("%d %s %s user=%s ip=%s %v", code, r.Method, r.URL.RequestURI(), *user, auth.ClientIP(r), time.Since(start).Round(time.Millisecond))
		}()
		next.ServeHTTP(rec, r.WithContext(context.WithValue(r.Context(), userKey{}, user)))
	})
}

// secureConn reports whether the browser uses HTTPS: directly, or to a proxy that says so. A false header only makes
// the cookie stricter, so the header needs no trust.
func secureConn(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}
