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
