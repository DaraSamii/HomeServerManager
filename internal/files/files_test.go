package files

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func names(es []Entry) string {
	var s []string
	for _, e := range es {
		s = append(s, e.Name)
	}
	return strings.Join(s, ",")
}

func setup(t *testing.T) (*Files, string) {
	t.Helper()
	home := t.TempDir()
	f, err := Open(home)
	if err != nil {
		t.Fatal(err)
	}
	return f, home
}

func TestClean(t *testing.T) {
	for in, want := range map[string]string{"": ".", "/": ".", "../..": ".", "a/../../b": "b", "/x/y/": "x/y"} {
		if got := Clean(in); got != want {
			t.Errorf("Clean(%q) = %q want %q", in, got, want)
		}
	}
}

func TestBasicOps(t *testing.T) {
	f, home := setup(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(f.Mkdir(".", "b"))
	must(f.Mkdir(".", "A"))
	must(f.Touch(".", "z.txt"))
	must(f.Touch(".", ".hidden"))
	if !errors.Is(f.Touch(".", "z.txt"), fs.ErrExist) {
		t.Error("Touch must not overwrite")
	}
	if f.Mkdir(".", "a/b") != ErrBadName || f.Mkdir(".", "..") != ErrBadName {
		t.Error("names with a slash or .. must be refused")
	}

	l, _ := f.List(".", false)
	if names(l) != "A,b,z.txt" {
		t.Errorf("list: %s", names(l))
	}
	l, _ = f.List("/", true)
	if names(l) != "A,b,.hidden,z.txt" {
		t.Errorf("list hidden: %s", names(l))
	}

	if !errors.Is(f.Rename("z.txt", "A"), fs.ErrExist) {
		t.Error("rename onto a taken name must fail")
	}
	must(f.Rename("z.txt", "y.txt"))

	// copy into the same folder gets a free name; copying a folder into itself is refused
	must(f.Copy([]string{"y.txt"}, "."))
	must(f.Copy([]string{"y.txt"}, "."))
	if _, err := os.Stat(filepath.Join(home, "y (3).txt")); err != nil {
		t.Errorf("second copy should be 'y (3).txt': %v", err)
	}
	if f.Copy([]string{"A"}, "A") == nil || f.Move([]string{"A"}, "A/sub") == nil {
		t.Error("copy/move into itself must fail")
	}
	must(f.Move([]string{"y.txt", "b"}, "A"))
	l, _ = f.List("A", false)
	if names(l) != "b,y.txt" {
		t.Errorf("after move: %s", names(l))
	}
	must(f.Copy([]string{"A"}, "."))
	if _, err := os.Stat(filepath.Join(home, "A (2)", "b")); err != nil {
		t.Errorf("folder copy: %v", err)
	}

	name, err := f.Upload("A", "y.txt", strings.NewReader("hello"))
	if err != nil || name != "y (2).txt" {
		t.Errorf("upload name %q %v", name, err)
	}
	hits, _ := f.Search("A", "Y", false, 10) // case ignored: A/y.txt and A/y (2).txt
	if len(hits) != 2 || hits[0].Dir != "A" {
		t.Errorf("search in A: %+v", hits)
	}
	if hits, partial := f.Search(".", "y", false, 1); len(hits) != 1 || !partial {
		t.Errorf("search limit: %d %v", len(hits), partial)
	}
	must(f.Delete([]string{"A (2)"}))
	if f.Delete([]string{"/"}) != ErrBadName {
		t.Error("deleting home must be refused")
	}
}

func TestSymlinkEscape(t *testing.T) {
	f, home := setup(t)
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "secret"), []byte("x"), 0o600)
	os.Symlink(outside, filepath.Join(home, "out"))
	os.Symlink(filepath.Join(outside, "secret"), filepath.Join(home, "s"))

	if _, err := f.List("out", false); err == nil {
		t.Error("listing through a symlink that leaves home must fail")
	}
	if fh, _, err := f.OpenFile("s"); err == nil {
		fh.Close()
		t.Error("opening a symlink that leaves home must fail")
	}
	if f.Copy([]string{"out/secret"}, ".") == nil {
		t.Error("copying through an escaping symlink must fail")
	}
}

func TestTrash(t *testing.T) {
	f, home := setup(t)
	os.MkdirAll(filepath.Join(home, "d"), 0o755)
	os.WriteFile(filepath.Join(home, "d", "a"), []byte("1"), 0o644)
	os.WriteFile(filepath.Join(home, "a"), []byte("2"), 0o644)

	if err := f.Trash([]string{"d/a", "a"}); err != nil {
		t.Fatal(err)
	}
	if f.Trash([]string{".local/share/Trash/files"}) == nil || f.Trash([]string{".local"}) == nil {
		t.Error("trashing the trash must fail")
	}
	l, _ := f.TrashList()
	if len(l) != 2 || l[0].Name != "a" || l[0].Orig != "d/a" || l[1].Name != "a.2" || l[1].Orig != "a" || l[0].Deleted == "" {
		t.Fatalf("trash list: %+v", l)
	}
	// restoring into a taken name picks a free one
	os.WriteFile(filepath.Join(home, "d", "a"), []byte("new"), 0o644)
	if err := f.Restore([]string{"a"}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(home, "d", "a (2)")); string(b) != "1" {
		t.Errorf("restored content %q", b)
	}
	if f.Restore([]string{"../x"}) != ErrBadName {
		t.Error("restore must validate names")
	}
	if f.EmptyTrash(nil); len(must1(f.TrashList())) != 1 {
		t.Error("EmptyTrash with no names must delete nothing")
	}
	if err := f.EmptyTrash([]string{"a.2"}); err != nil {
		t.Fatal(err)
	}
	if l, _ := f.TrashList(); len(l) != 0 {
		t.Errorf("trash not empty: %+v", l)
	}
	if es, _ := os.ReadDir(filepath.Join(home, trashDir, "info")); len(es) != 0 {
		t.Errorf("info files left: %d", len(es))
	}
}

func must1[T any](v T, _ error) T { return v }

func TestCopyLinkAndFreeLimit(t *testing.T) {
	f, home := setup(t)
	os.Mkdir(filepath.Join(home, "d"), 0o755)
	os.Symlink(".", filepath.Join(home, "d", "self")) // copying this must not walk into itself
	if err := f.Copy([]string{"d/self"}, "."); err != nil {
		t.Fatal(err)
	}
	if t2, err := os.Readlink(filepath.Join(home, "self")); err != nil || t2 != "." {
		t.Errorf("copied link: %q %v", t2, err)
	}

	os.WriteFile(filepath.Join(home, "x"), nil, 0o644)
	for i := 2; i <= 999; i++ {
		os.WriteFile(filepath.Join(home, fmt.Sprintf("x (%d)", i)), nil, 0o644)
	}
	os.Mkdir(filepath.Join(home, "e"), 0o755)
	os.WriteFile(filepath.Join(home, "e", "x"), []byte("keep"), 0o644)
	if err := f.Move([]string{"e/x"}, "."); !errors.Is(err, errNoFreeName) {
		t.Errorf("move with no free name: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(home, "e", "x")); string(b) != "keep" {
		t.Error("the file must stay where it was")
	}
}

func TestSave(t *testing.T) {
	f, home := setup(t)
	p := filepath.Join(home, "notes.txt")
	os.WriteFile(p, []byte("old"), 0o600)
	os.Chmod(p, 0o666) // more than the usual umask allows
	fi, _ := os.Stat(p)
	mt, err := f.Save("notes.txt", fi.ModTime().UnixMilli(), strings.NewReader("new text"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	fi, _ = os.Stat(p)
	if string(b) != "new text" || fi.Mode().Perm() != 0o666 || fi.ModTime().UnixMilli() != mt {
		t.Errorf("after save: %q mode %v mtime %d want %d", b, fi.Mode().Perm(), fi.ModTime().UnixMilli(), mt)
	}
	if _, err := f.Save("notes.txt", mt-5000, strings.NewReader("stale")); !errors.Is(err, ErrChanged) {
		t.Errorf("stale mtime: %v want ErrChanged", err)
	}
	if b, _ = os.ReadFile(p); string(b) != "new text" {
		t.Errorf("a refused save changed the file: %q", b)
	}
	os.Symlink("notes.txt", filepath.Join(home, "ln"))
	if _, err := f.Save("ln", 0, strings.NewReader("x")); err == nil {
		t.Error("saving through a link must be refused")
	}
	if es, _ := f.List(".", true); names(es) != "ln,notes.txt" {
		t.Errorf("temp file left behind: %s", names(es))
	}
}

func TestStatFolder(t *testing.T) {
	f, home := setup(t)
	os.WriteFile(filepath.Join(home, "a"), []byte("1234"), 0o644)
	if in, _ := f.Stat("."); in.Partial || in.Total != 4 || in.Mode[0] != 'd' {
		t.Errorf("readable folder: %+v", in)
	}
	os.Mkdir(filepath.Join(home, "locked"), 0)
	if in, _ := f.Stat("."); os.Getuid() != 0 && !in.Partial {
		t.Errorf("a folder that cannot be read must mark the size as partial: %+v", in)
	}
}
