package server

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const maxWallpaper = 25 << 20

// wallpaper stores one uploaded background picture in dir and serves it back.
// shortcut: one picture per server account, shared by every browser; make it per user when PAM logins land (M1).
func wallpaper(mux *http.ServeMux, dir string) {
	file := filepath.Join(dir, "wallpaper")
	mux.HandleFunc("PUT /api/wallpaper", func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxWallpaper))
		if err != nil {
			writeJSON(w, 413, map[string]string{"error": "the picture is larger than 25 MiB"})
			return
		}
		// trust the bytes, not the file name: only formats the browser sniffs as a raster image are kept
		if ct := http.DetectContentType(b); !strings.HasPrefix(ct, "image/") || ct == "image/svg+xml" {
			writeJSON(w, 415, map[string]string{"error": "not a PNG, JPEG, GIF, WebP or BMP picture"})
			return
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		tmp := file + ".part"
		if err := os.WriteFile(tmp, b, 0o600); err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		if err := os.Rename(tmp, file); err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]int{"size": len(b)})
	})
	mux.HandleFunc("GET /api/wallpaper", func(w http.ResponseWriter, r *http.Request) {
		fh, err := os.Open(file)
		if err != nil {
			writeJSON(w, 404, map[string]string{"error": "no wallpaper uploaded"})
			return
		}
		defer fh.Close()
		fi, err := fh.Stat()
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
		http.ServeContent(w, r, "", fi.ModTime(), fh) // sniffs the Content-Type from the bytes
	})
}
