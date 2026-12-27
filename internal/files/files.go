// Package files is the file manager backend. Every path is relative to one home folder and is opened through
// os.Root, so neither ".." nor a symlink can reach outside it.
package files

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Files serves one home folder.
type Files struct {
	root *os.Root
	Home string // absolute path of the home folder
}

// ErrBadName is returned for an empty name, ".", "..", or a name with a slash or NUL.
var ErrBadName = errors.New("bad file name")

// Open opens home as the root for all later calls.
func Open(home string) (*Files, error) {
	abs, err := filepath.Abs(home)
	if err != nil {
		return nil, err
	}
	r, err := os.OpenRoot(abs)
	if err != nil {
		return nil, err
	}
	return &Files{root: r, Home: abs}, nil
}

// Clean turns a client path into a path relative to home: "/", "" and "." all mean home, and leading ".." are dropped.
func Clean(p string) string {
	p = strings.TrimPrefix(path.Clean("/"+p), "/")
	if p == "" {
		return "."
	}
	return p
}

func validName(n string) error {
	if n == "" || n == "." || n == ".." || strings.ContainsAny(n, "/\x00") {
		return ErrBadName
	}
	return nil
}

// Entry is one row of a folder listing.
type Entry struct {
	Name  string `json:"name"`
	Dir   bool   `json:"dir"`
	Link  bool   `json:"link,omitempty"`
	Size  int64  `json:"size"`
	Mtime int64  `json:"mtime"` // unix ms
	Mode  string `json:"mode"`
	Owner int    `json:"uid"`
}

func entry(name string, fi fs.FileInfo) Entry {
	e := Entry{Name: name, Dir: fi.IsDir(), Size: fi.Size(), Mtime: fi.ModTime().UnixMilli(), Mode: fi.Mode().Perm().String()}
	if e.Dir {
		e.Mode = "d" + e.Mode[1:]
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		e.Owner = int(st.Uid)
	}
	return e
}

// List returns the entries of dir, folders first, then by name. Hidden entries (dot files) only when hidden is true.
func (f *Files) List(dir string, hidden bool) ([]Entry, error) {
	dir = Clean(dir)
	d, err := f.root.Open(dir)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	des, err := d.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(des))
	for _, de := range des {
		if !hidden && strings.HasPrefix(de.Name(), ".") {
			continue
		}
		fi, err := de.Info()
		if err != nil {
			continue // removed between ReadDir and Info
		}
		e := entry(de.Name(), fi)
		if fi.Mode()&fs.ModeSymlink != 0 {
			e.Link = true
			if t, err := f.root.Stat(path.Join(dir, de.Name())); err == nil { // a link that leaves home fails here and stays a plain entry
				e.Dir, e.Size = t.IsDir(), t.Size()
			}
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

// Info is the Properties dialog: the entry plus, for a folder, the total size and count of what is inside.
type Info struct {
	Entry
	Path    string `json:"path"`
	Abs     string `json:"abs"`
	Items   int    `json:"items"`
	Total   int64  `json:"total"`
	Partial bool   `json:"partial,omitempty"` // the walk stopped at the time limit or met a folder it may not read
	Target  string `json:"target,omitempty"`  // symlink target
}

func (f *Files) Stat(p string) (Info, error) {
	p = Clean(p)
	fi, err := f.root.Lstat(p)
	if err != nil {
		return Info{}, err
	}
	in := Info{Entry: entry(path.Base(p), fi), Path: p, Abs: filepath.Join(f.Home, p), Total: fi.Size()}
	if fi.Mode()&fs.ModeSymlink != 0 {
		in.Link = true
		in.Target, _ = f.root.Readlink(p)
		return in, nil
	}
	if fi.IsDir() {
		in.Total = 0
		stop := time.Now().Add(3 * time.Second)
		fs.WalkDir(f.root.FS(), p, func(q string, d fs.DirEntry, err error) error {
			if err != nil {
				in.Partial = true
				return nil
			}
			if q == p {
				return nil
			}
			if time.Now().After(stop) {
				in.Partial = true
				return fs.SkipAll
			}
			in.Items++
			if i, err := d.Info(); err == nil && !d.IsDir() {
				in.Total += i.Size()
			}
			return nil
		})
	}
	return in, nil
}

// Mkdir creates the folder dir/name.
func (f *Files) Mkdir(dir, name string) error {
	if err := validName(name); err != nil {
		return err
	}
	return f.root.Mkdir(path.Join(Clean(dir), name), 0o755)
}

// Touch creates the empty file dir/name; it fails if the name is taken.
func (f *Files) Touch(dir, name string) error {
	if err := validName(name); err != nil {
		return err
	}
	fh, err := f.root.OpenFile(path.Join(Clean(dir), name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	return fh.Close()
}

// Rename gives p a new name in the same folder; it fails if the name is taken.
func (f *Files) Rename(p, name string) error {
	p = Clean(p)
	if err := validName(name); err != nil || p == "." {
		return ErrBadName
	}
	to := path.Join(path.Dir(p), name)
	if _, err := f.root.Lstat(to); err == nil {
		return fs.ErrExist
	}
	return f.root.Rename(p, to)
}

// errNoFreeName means "name (2)" up to "name (999)" are all taken.
var errNoFreeName = errors.New("no free name left for this file")

// free returns name, or "stem (2).ext" and so on, whichever does not exist yet in dir.
// shortcut: a file created between free and the caller's Rename is overwritten; renameat2 RENAME_NOREPLACE would close
// that gap if two people ever move files into the same folder at once.
func (f *Files) free(dir, name string) (string, error) {
	ext := path.Ext(name)
	if strings.HasPrefix(name, ".") && strings.Count(name, ".") == 1 {
		ext = "" // ".bashrc" has no extension
	}
	stem := strings.TrimSuffix(name, ext)
	for i := 1; ; i++ {
		n := name
		if i > 1 {
			n = fmt.Sprintf("%s (%d)%s", stem, i, ext)
		}
		if i > 999 {
			return "", errNoFreeName
		}
		if _, err := f.root.Lstat(path.Join(dir, n)); errors.Is(err, fs.ErrNotExist) {
			return n, nil
		}
	}
}

func inside(child, parent string) bool {
	return parent == "." || child == parent || strings.HasPrefix(child, parent+"/")
}

// Copy copies each path into the folder to. A name that is taken gets " (2)" and so on.
func (f *Files) Copy(paths []string, to string) error {
	to = Clean(to)
	for _, p := range paths {
		p = Clean(p)
		if p == "." || inside(to, p) {
			return fmt.Errorf("cannot copy %s into itself", p)
		}
		n, err := f.free(to, path.Base(p))
		if err == nil {
			err = f.copyTree(p, path.Join(to, n))
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (f *Files) copyTree(src, dst string) error {
	if fi, err := f.root.Lstat(src); err != nil {
		return err
	} else if fi.Mode()&fs.ModeSymlink != 0 { // WalkDir would follow a top-level link, and a link to its own folder loops
		t, err := f.root.Readlink(src)
		if err != nil {
			return err
		}
		return f.root.Symlink(t, dst)
	}
	return fs.WalkDir(f.root.FS(), src, func(q string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		out := dst + strings.TrimPrefix(q, src)
		fi, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case fi.Mode()&fs.ModeSymlink != 0:
			t, err := f.root.Readlink(q)
			if err != nil {
				return err
			}
			return f.root.Symlink(t, out)
		case d.IsDir():
			return f.root.Mkdir(out, fi.Mode().Perm()|0o700)
		case fi.Mode().IsRegular():
			return f.copyFile(q, out, fi.Mode().Perm())
		}
		return nil // sockets, fifos and devices are skipped
	})
}

func (f *Files) copyFile(src, dst string, perm fs.FileMode) error {
	in, err := f.root.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := f.root.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		f.root.Remove(dst)
		return err
	}
	return out.Close()
}

// Move moves each path into the folder to, renaming on a name clash like Copy.
func (f *Files) Move(paths []string, to string) error {
	to = Clean(to)
	for _, p := range paths {
		p = Clean(p)
		if p == "." || inside(to, p) {
			return fmt.Errorf("cannot move %s into itself", p)
		}
		if path.Dir(p) == to {
			continue // already there
		}
		n, err := f.free(to, path.Base(p))
		if err != nil {
			return err
		}
		dst := path.Join(to, n)
		err = f.root.Rename(p, dst)
		if errors.Is(err, syscall.EXDEV) { // another filesystem mounted inside home: copy, then delete
			if err = f.copyTree(p, dst); err == nil {
				err = f.root.RemoveAll(p)
			}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// Delete removes the paths for good.
func (f *Files) Delete(paths []string) error {
	for _, p := range paths {
		if p = Clean(p); p == "." {
			return ErrBadName
		}
		if err := f.root.RemoveAll(p); err != nil {
			return err
		}
	}
	return nil
}

// Upload writes body to dir/name, or to "name (2)" if the name is taken, and returns the name used.
func (f *Files) Upload(dir, name string, body io.Reader) (string, error) {
	if err := validName(name); err != nil {
		return "", err
	}
	dir = Clean(dir)
	name, err := f.free(dir, name)
	if err != nil {
		return "", err
	}
	p := path.Join(dir, name)
	out, err := f.root.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, body); err != nil {
		out.Close()
		f.root.Remove(p) // no half-written file left behind
		return "", err
	}
	return name, out.Close()
}

// ErrChanged is returned by Save when the file on disk is newer than the copy the editor loaded.
var ErrChanged = errors.New("file changed on disk since it was opened")

// Save replaces the regular file p with body and returns the new mtime (unix ms). If mtime is not 0 and differs
// from the file's, nothing is written and ErrChanged is returned. The body goes to a temp file that is renamed over
// p, so a failed write leaves the old file whole; the file keeps its permissions.
func (f *Files) Save(p string, mtime int64, body io.Reader) (int64, error) {
	p = Clean(p)
	fi, err := f.root.Lstat(p)
	if err != nil {
		return 0, err
	}
	if !fi.Mode().IsRegular() { // shortcut: links are refused, not followed; resolve the target if people edit linked dotfiles
		return 0, errors.New("only regular files can be saved")
	}
	if mtime != 0 && fi.ModTime().UnixMilli() != mtime {
		return 0, ErrChanged
	}
	tn, err := f.free(path.Dir(p), "."+path.Base(p)+".hsm-save")
	if err != nil {
		return 0, err
	}
	tmp := path.Join(path.Dir(p), tn)
	out, err := f.root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, fi.Mode().Perm())
	if err != nil {
		return 0, err
	}
	st, err := out.Stat()
	if err == nil && st.Mode().Perm() != fi.Mode().Perm() { // the umask took bits away
		err = out.Chmod(fi.Mode().Perm())
	}
	if err == nil {
		_, err = io.Copy(out, body)
	}
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = f.root.Rename(tmp, p)
	}
	if err != nil {
		f.root.Remove(tmp)
		return 0, err
	}
	if fi, err = f.root.Lstat(p); err != nil {
		return 0, err
	}
	return fi.ModTime().UnixMilli(), nil
}

// OpenFile opens a regular file for download.
func (f *Files) OpenFile(p string) (*os.File, fs.FileInfo, error) {
	fh, err := f.root.Open(Clean(p))
	if err != nil {
		return nil, nil, err
	}
	fi, err := fh.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		fh.Close()
		return nil, nil, errors.Join(err, errors.New("not a regular file"))
	}
	return fh, fi, nil
}

// FS exposes the root for read-only walks (zip download).
func (f *Files) FS() fs.FS { return f.root.FS() }

// Hit is one search result.
type Hit struct {
	Entry
	Dir string `json:"parent"`
}

// Search walks dir for names containing q (case ignored), up to limit hits or 3 seconds.
func (f *Files) Search(dir, q string, hidden bool, limit int) ([]Hit, bool) {
	dir, q = Clean(dir), strings.ToLower(q)
	var out []Hit
	stop, partial := time.Now().Add(3*time.Second), false
	fs.WalkDir(f.root.FS(), dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == dir {
			return nil
		}
		if !hidden && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if len(out) >= limit || time.Now().After(stop) {
			partial = true
			return fs.SkipAll
		}
		if strings.Contains(strings.ToLower(d.Name()), q) {
			if fi, err := d.Info(); err == nil {
				out = append(out, Hit{Entry: entry(d.Name(), fi), Dir: path.Dir(p)})
			}
		}
		return nil
	})
	return out, partial
}

// Place is a sidebar entry.
type Place struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// Places lists home and the usual XDG folders that exist, plus free, used and total bytes on the home filesystem.
func (f *Files) Places() ([]Place, uint64, uint64, uint64) {
	out := []Place{{"Home", "."}}
	for _, n := range []string{"Desktop", "Documents", "Downloads", "Music", "Pictures", "Videos", "Public", "Templates"} {
		if fi, err := f.root.Stat(n); err == nil && fi.IsDir() {
			out = append(out, Place{n, n})
		}
	}
	var st syscall.Statfs_t
	if syscall.Statfs(f.Home, &st) != nil {
		return out, 0, 0, 0
	}
	bs := uint64(st.Bsize)
	return out, st.Bavail * bs, (st.Blocks - st.Bfree) * bs, st.Blocks * bs
}

// Trash: the layout below (files/ plus info/NAME.trashinfo holding Path= and DeletionDate=) was written from
// memory of the freedesktop.org Trash specification, not checked against it. Dolphin and Nautilus interoperability is untested.
const trashDir = ".local/share/Trash"

// Trash moves the paths into the home trash.
func (f *Files) Trash(paths []string) error {
	if err := f.root.MkdirAll(trashDir+"/files", 0o700); err != nil {
		return err
	}
	if err := f.root.MkdirAll(trashDir+"/info", 0o700); err != nil {
		return err
	}
	for _, p := range paths {
		p = Clean(p)
		if p == "." || inside(trashDir, p) || inside(p, trashDir) {
			return fmt.Errorf("cannot trash %s", p)
		}
		name, info, err := f.claim(path.Base(p))
		if err != nil {
			return err
		}
		abs := (&url.URL{Path: filepath.Join(f.Home, p)}).EscapedPath()
		fmt.Fprintf(info, "[Trash Info]\nPath=%s\nDeletionDate=%s\n", abs, time.Now().Format("2006-01-02T15:04:05"))
		info.Close()
		if err := f.root.Rename(p, trashDir+"/files/"+name); err != nil {
			f.root.Remove(trashDir + "/info/" + name + ".trashinfo")
			return err
		}
	}
	return nil
}

// claim reserves a free trash name by creating its info file with O_EXCL.
func (f *Files) claim(base string) (string, *os.File, error) {
	for i := 1; i < 1000; i++ {
		name := base
		if i > 1 {
			name = base + "." + strconv.Itoa(i)
		}
		fh, err := f.root.OpenFile(trashDir+"/info/"+name+".trashinfo", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			if _, err := f.root.Lstat(trashDir + "/files/" + name); err == nil { // stale file without info
				fh.Close()
				f.root.Remove(trashDir + "/info/" + name + ".trashinfo")
				continue
			}
			return name, fh, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", nil, err
		}
	}
	return "", nil, errors.New("trash: no free name")
}

// Trashed is one item in the trash.
type Trashed struct {
	Entry
	Orig    string `json:"orig"`    // path relative to home, or absolute if it came from elsewhere
	Deleted string `json:"deleted"` // as written in the info file
}

func (f *Files) TrashList() ([]Trashed, error) {
	des, err := fs.ReadDir(f.root.FS(), trashDir+"/files")
	if errors.Is(err, fs.ErrNotExist) {
		return []Trashed{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []Trashed{}
	for _, de := range des {
		fi, err := de.Info()
		if err != nil {
			continue
		}
		t := Trashed{Entry: entry(de.Name(), fi)}
		t.Orig, t.Deleted = f.trashInfo(de.Name())
		out = append(out, t)
	}
	return out, nil
}

func (f *Files) trashInfo(name string) (orig, deleted string) {
	b, _ := f.root.ReadFile(trashDir + "/info/" + name + ".trashinfo")
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(l, "Path="); ok {
			orig, _ = url.PathUnescape(v)
			if rel, err := filepath.Rel(f.Home, orig); err == nil && filepath.IsLocal(rel) {
				orig = rel
			}
		}
		if v, ok := strings.CutPrefix(l, "DeletionDate="); ok {
			deleted = v
		}
	}
	return
}

// Restore moves trash items back to where they came from. An item whose origin is outside home goes to home.
func (f *Files) Restore(names []string) error {
	for _, n := range names {
		if err := validName(n); err != nil {
			return err
		}
		orig, _ := f.trashInfo(n)
		if orig == "" || filepath.IsAbs(orig) {
			orig = n
		}
		dir := path.Dir(Clean(orig))
		if err := f.root.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		to, err := f.free(dir, path.Base(orig))
		if err == nil {
			err = f.root.Rename(trashDir+"/files/"+n, path.Join(dir, to))
		}
		if err != nil {
			return err
		}
		f.root.Remove(trashDir + "/info/" + n + ".trashinfo")
	}
	return nil
}

// EmptyTrash deletes the named trash items for good. No names deletes nothing, so a bad request cannot wipe the Trash.
func (f *Files) EmptyTrash(names []string) error {
	for _, n := range names {
		if err := validName(n); err != nil {
			return err
		}
		if err := f.root.RemoveAll(trashDir + "/files/" + n); err != nil {
			return err
		}
		f.root.Remove(trashDir + "/info/" + n + ".trashinfo")
	}
	return nil
}
