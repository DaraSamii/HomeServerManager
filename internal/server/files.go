package server

import (
	"archive/zip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/DaraSamii/HomeServerManager/internal/files"
	"github.com/DaraSamii/HomeServerManager/internal/term"
)

// body decodes a JSON request body; on failure it writes 400 and returns false.
func body(w http.ResponseWriter, r *http.Request, in any) bool {
	if err := json.NewDecoder(r.Body).Decode(in); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad json"})
		return false
	}
	return true
}

// fileErr maps file errors to HTTP codes.
func fileErr(w http.ResponseWriter, err error) {
	code := 400
	switch {
	case err == nil:
		writeJSON(w, 200, map[string]bool{"ok": true})
		return
	case errors.Is(err, fs.ErrNotExist):
		code = 404
	case errors.Is(err, fs.ErrExist):
		code = 409
	case errors.Is(err, fs.ErrPermission):
		code = 403
	}
	msg := err.Error()
	var pe *fs.PathError
	if errors.As(err, &pe) { // drop the absolute path the os layer adds
		msg = pe.Op + " " + pe.Path + ": " + pe.Err.Error()
	}
	writeJSON(w, code, map[string]string{"error": msg})
}

// inlineTypes are shown in the browser; anything else is sent as an attachment. Every download also gets a
// sandbox CSP, so an uploaded HTML or SVG file cannot run script on this origin.
var inlineTypes = map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif",
	".webp": "image/webp", ".avif": "image/avif", ".svg": "image/svg+xml", ".bmp": "image/bmp", ".ico": "image/x-icon",
	".mp4": "video/mp4", ".webm": "video/webm", ".mp3": "audio/mpeg", ".ogg": "audio/ogg", ".wav": "audio/wav", ".flac": "audio/flac",
	".mkv": "video/x-matroska", ".mov": "video/quicktime", ".m4v": "video/mp4", ".m4a": "audio/mp4", ".opus": "audio/ogg", ".aac": "audio/aac",
	".pdf": "application/pdf"}

// maxEdit is the largest file the text editor saves; the client refuses to open bigger ones.
const maxEdit = 4 << 20

func filesRoutes(mux *http.ServeMux, f *files.Files) {
	q := func(r *http.Request, k string) string { return r.URL.Query().Get(k) }
	mux.HandleFunc("GET /api/files/list", func(w http.ResponseWriter, r *http.Request) {
		p := files.Clean(q(r, "path"))
		es, err := f.List(p, q(r, "hidden") == "1")
		if err != nil {
			fileErr(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"path": p, "entries": es})
	})
	mux.HandleFunc("GET /api/files/stat", func(w http.ResponseWriter, r *http.Request) {
		in, err := f.Stat(q(r, "path"))
		if err != nil {
			fileErr(w, err)
			return
		}
		writeJSON(w, 200, in)
	})
	mux.HandleFunc("GET /api/files/search", func(w http.ResponseWriter, r *http.Request) {
		if len(q(r, "q")) < 1 {
			writeJSON(w, 400, map[string]string{"error": "empty search"})
			return
		}
		hits, partial := f.Search(q(r, "path"), q(r, "q"), q(r, "hidden") == "1", 500)
		writeJSON(w, 200, map[string]any{"hits": hits, "partial": partial})
	})
	mux.HandleFunc("GET /api/files/places", func(w http.ResponseWriter, r *http.Request) {
		ps, free, used, total := f.Places()
		writeJSON(w, 200, map[string]any{"places": ps, "free": free, "used": used, "total": total, "home": f.Home})
	})
	mux.HandleFunc("GET /api/files/download", func(w http.ResponseWriter, r *http.Request) {
		fh, fi, err := f.OpenFile(q(r, "path"))
		if err != nil {
			fileErr(w, err)
			return
		}
		defer fh.Close()
		h := w.Header()
		// frame-ancestors and SAMEORIGIN let the app's own viewer show a PDF in an iframe; other sites still cannot frame it.
		h.Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self'; media-src 'self'; style-src 'unsafe-inline'; frame-ancestors 'self'")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		ext := strings.ToLower(path.Ext(fi.Name()))
		ctype, inline := inlineTypes[ext]
		if q(r, "inline") == "1" && !inline && q(r, "text") == "1" {
			ctype, inline = "text/plain; charset=utf-8", true // the preview pane asks for text explicitly
		}
		if q(r, "inline") != "1" || !inline {
			ctype = "application/octet-stream"
			h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": fi.Name()}))
		}
		h.Set("Content-Type", ctype)
		http.ServeContent(w, r, "", fi.ModTime(), fh)
	})
	mux.HandleFunc("GET /api/files/thumb", func(w http.ResponseWriter, r *http.Request) {
		fh, fi, err := f.OpenFile(q(r, "path"))
		if err != nil {
			fileErr(w, err)
			return
		}
		defer fh.Close()
		h := w.Header()
		h.Set("Cache-Control", "private, max-age=86400")                // the page puts the mtime in the URL, so an edited file gets a new one
		h.Set("Content-Security-Policy", "sandbox; default-src 'none'") // like downloads: an SVG opened directly cannot run script
		ext := strings.ToLower(path.Ext(fi.Name()))
		img, err := thumb(r.Context(), fh, ext)
		if err == nil {
			h.Set("Content-Type", "image/jpeg")
			w.Write(img)
			return
		}
		// no ffmpeg, or SVG and icons: a small image is its own thumbnail
		if ctype := inlineTypes[ext]; strings.HasPrefix(ctype, "image/") && fi.Size() < 5<<20 {
			h.Set("Content-Type", ctype)
			http.ServeContent(w, r, "", fi.ModTime(), fh)
			return
		}
		writeJSON(w, 404, map[string]string{"error": "no preview"})
	})
	// Phone browsers do not show a PDF inside the page, so quick look asks for its pages as pictures:
	// without page= the page count, with it that page as a JPEG.
	mux.HandleFunc("GET /api/files/pdf", func(w http.ResponseWriter, r *http.Request) {
		fh, _, err := f.OpenFile(q(r, "path"))
		if err != nil {
			fileErr(w, err)
			return
		}
		defer fh.Close()
		if q(r, "page") == "" {
			n, err := pdfPages(r.Context(), fh)
			if err != nil {
				writeJSON(w, 404, map[string]string{"error": "no preview"})
				return
			}
			writeJSON(w, 200, map[string]int{"pages": n})
			return
		}
		page, err := strconv.Atoi(q(r, "page"))
		if err != nil || page < 1 {
			writeJSON(w, 400, map[string]string{"error": "bad page"})
			return
		}
		img, err := pdfPage(r.Context(), fh, page, 2000)
		if err != nil {
			writeJSON(w, 404, map[string]string{"error": "no preview"})
			return
		}
		w.Header().Set("Cache-Control", "private, max-age=86400") // the page puts the mtime in the URL
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write(img)
	})
	mux.HandleFunc("GET /api/files/zip", func(w http.ResponseWriter, r *http.Request) {
		paths := r.URL.Query()["path"]
		if len(paths) == 0 {
			writeJSON(w, 400, map[string]string{"error": "no paths"})
			return
		}
		name := "files.zip"
		if len(paths) == 1 {
			name = path.Base(files.Clean(paths[0])) + ".zip"
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
		zw := zip.NewWriter(w)
		for _, p := range paths {
			p = files.Clean(p)
			base := path.Dir(p)
			fs.WalkDir(f.FS(), p, func(q string, d fs.DirEntry, err error) error {
				if err != nil || !d.Type().IsRegular() {
					return nil // folders are implied by file paths; links and special files are left out
				}
				rel := strings.TrimPrefix(q, base+"/")
				if base == "." {
					rel = q
				}
				in, err := f.FS().Open(q)
				if err != nil {
					return nil
				}
				defer in.Close()
				h := &zip.FileHeader{Name: rel, Method: zip.Deflate}
				if fi, err := in.Stat(); err == nil {
					h.Modified = fi.ModTime()
				}
				out, err := zw.CreateHeader(h)
				if err != nil {
					return err
				}
				_, err = io.Copy(out, in)
				return err
			})
		}
		zw.Close() // errors after the first byte cannot change the status code; the client sees a truncated zip
	})
	mux.HandleFunc("PUT /api/files/upload", func(w http.ResponseWriter, r *http.Request) {
		name, err := f.Upload(q(r, "dir"), q(r, "name"), r.Body)
		if err != nil {
			fileErr(w, err)
			return
		}
		writeJSON(w, 200, map[string]string{"name": name})
	})
	mux.HandleFunc("PUT /api/files/save", func(w http.ResponseWriter, r *http.Request) {
		mt, _ := strconv.ParseInt(q(r, "mtime"), 10, 64)
		r.Body = http.MaxBytesReader(w, r.Body, maxEdit)
		nt, err := f.Save(q(r, "path"), mt, r.Body)
		if errors.Is(err, files.ErrChanged) {
			writeJSON(w, 409, map[string]any{"error": err.Error(), "changed": true})
			return
		}
		if err != nil {
			fileErr(w, err)
			return
		}
		writeJSON(w, 200, map[string]int64{"mtime": nt})
	})

	type req struct {
		Dir, Name, Path, To string
		Paths, Names        []string
	}
	post := func(route string, do func(req) error) {
		mux.HandleFunc("POST /api/files/"+route, func(w http.ResponseWriter, r *http.Request) {
			var in req
			if body(w, r, &in) {
				fileErr(w, do(in))
			}
		})
	}
	post("mkdir", func(in req) error { return f.Mkdir(in.Dir, in.Name) })
	post("touch", func(in req) error { return f.Touch(in.Dir, in.Name) })
	post("rename", func(in req) error { return f.Rename(in.Path, in.Name) })
	post("copy", func(in req) error { return f.Copy(in.Paths, in.To) })
	post("move", func(in req) error { return f.Move(in.Paths, in.To) })
	post("trash", func(in req) error { return f.Trash(in.Paths) })
	post("delete", func(in req) error { return f.Delete(in.Paths) })
	post("restore", func(in req) error { return f.Restore(in.Names) })
	post("empty-trash", func(in req) error { return f.EmptyTrash(in.Names) })
	mux.HandleFunc("GET /api/files/trash", func(w http.ResponseWriter, r *http.Request) {
		ts, err := f.TrashList()
		if err != nil {
			fileErr(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"entries": ts})
	})
}

func termRoutes(mux *http.ServeMux, m *term.Manager, home string) {
	mux.HandleFunc("GET /api/term", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, m.List()) })
	mux.HandleFunc("POST /api/term", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Cwd        string
			Cols, Rows int
		}
		if !body(w, r, &in) {
			return
		}
		dir := filepath.Join(home, files.Clean(in.Cwd)) // "Open terminal here" passes a path relative to home
		s, err := m.Start(dir, max(in.Cols, 80), max(in.Rows, 24))
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, s.Info)
	})
	session := func(w http.ResponseWriter, r *http.Request) *term.Session {
		s := m.Get(r.PathValue("id"))
		if s == nil {
			writeJSON(w, 404, map[string]string{"error": "no such terminal"})
		}
		return s
	}
	mux.HandleFunc("POST /api/term/{id}/input", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Data string }
		if s := session(w, r); s != nil && body(w, r, &in) {
			reply(w, s.Write([]byte(in.Data)))
		}
	})
	mux.HandleFunc("POST /api/term/{id}/resize", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Cols, Rows int }
		if s := session(w, r); s != nil && body(w, r, &in) {
			reply(w, s.Resize(in.Cols, in.Rows))
		}
	})
	mux.HandleFunc("DELETE /api/term/{id}", func(w http.ResponseWriter, r *http.Request) {
		if session(w, r) != nil {
			m.Close(r.PathValue("id"))
			writeJSON(w, 200, map[string]bool{"ok": true})
		}
	})
	// Output goes out as server-sent events with base64 data, so no websocket library is needed.
	mux.HandleFunc("GET /api/term/{id}/stream", func(w http.ResponseWriter, r *http.Request) {
		s := session(w, r)
		if s == nil {
			return
		}
		replay, ch, cancel := s.Subscribe()
		defer cancel()
		w.Header().Set("Content-Type", "text/event-stream")
		rc := http.NewResponseController(w)
		send := func(b []byte) error {
			if len(b) > 0 {
				if _, err := fmt.Fprintf(w, "data: %s\n\n", base64.StdEncoding.EncodeToString(b)); err != nil {
					return err
				}
			}
			return rc.Flush()
		}
		if send(replay) != nil {
			return
		}
		ping := time.NewTicker(25 * time.Second)
		defer ping.Stop()
		for {
			select {
			case b, ok := <-ch:
				if !ok {
					if s.Exited() { // a dropped slow subscriber just reconnects; only a real exit ends the tab
						fmt.Fprint(w, "event: exit\ndata: \n\n")
						rc.Flush()
					}
					return
				}
				if send(b) != nil {
					return
				}
			case <-ping.C:
				fmt.Fprint(w, ": ping\n\n")
				rc.Flush()
			case <-r.Context().Done():
				return
			}
		}
	})
}
