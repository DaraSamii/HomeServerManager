package server

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestThumb(t *testing.T) {
	dir := t.TempDir()
	txt := filepath.Join(dir, "a.txt")
	os.WriteFile(txt, []byte("hi"), 0o600)
	fh, _ := os.Open(txt)
	defer fh.Close()
	if _, err := thumb(context.Background(), fh, ".txt"); err != errNoThumb {
		t.Fatalf("txt: want errNoThumb, got %v", err)
	}

	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	clip := filepath.Join(dir, "short.mp4") // 0.5 s: no frame at 1 s, so this checks the fallback to the first frame
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc=duration=0.5:size=640x360",
		"-pix_fmt", "yuv420p", clip).CombinedOutput(); err != nil {
		t.Fatalf("make clip: %v %s", err, out)
	}
	vh, _ := os.Open(clip)
	defer vh.Close()
	img, err := thumb(context.Background(), vh, ".mp4")
	if err != nil || !bytes.HasPrefix(img, []byte{0xff, 0xd8}) {
		t.Fatalf("mp4: want a JPEG, got %d bytes, %v", len(img), err)
	}
}

func TestPDFPages(t *testing.T) {
	if _, err := exec.LookPath("pdftoppm"); err != nil {
		t.Skip("poppler-utils not installed")
	}
	p := filepath.Join(t.TempDir(), "a.pdf") // two empty pages; poppler rebuilds the missing xref table
	os.WriteFile(p, []byte("%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Count 2/Kids[3 0 R 4 0 R]>>endobj\n"+
		"3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 100 200]>>endobj\n4 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 100 200]>>endobj\ntrailer<</Root 1 0 R>>\n"), 0o600)
	fh, _ := os.Open(p)
	defer fh.Close()
	if n, err := pdfPages(context.Background(), fh); n != 2 || err != nil {
		t.Fatalf("pages: want 2, got %d, %v", n, err)
	}
	if img, err := pdfPage(context.Background(), fh, 2, 300); err != nil || !bytes.HasPrefix(img, []byte{0xff, 0xd8}) {
		t.Fatalf("page 2: want a JPEG, got %d bytes, %v", len(img), err)
	}
	if _, err := pdfPage(context.Background(), fh, 3, 300); err == nil {
		t.Fatal("page 3 of 2: want an error")
	}
}
