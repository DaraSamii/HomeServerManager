package server

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"time"
)

// Thumbnails for the Files grid: page 1 of a PDF via pdftoppm (poppler-utils), a video frame or a
// scaled image via ffmpeg. Both tools are optional; without them the page keeps the file-type icon.
// shortcut: no disk cache, each request runs the tool again (the browser keeps the result for a day);
// add a cache under os.UserCacheDir if folders of videos feel slow.

var errNoThumb = errors.New("no thumbnail")

var thumbKind = map[string]string{".pdf": "pdf",
	".mp4": "video", ".webm": "video", ".mkv": "video", ".mov": "video", ".avi": "video", ".m4v": "video",
	".jpg": "image", ".jpeg": "image", ".png": "image", ".gif": "image", ".webp": "image", ".bmp": "image", ".avif": "image"}

// thumbSem caps converters at two, so opening a folder of 500 videos does not start 500 ffmpegs.
var thumbSem = make(chan struct{}, 2)

// thumb returns a JPEG at most 256 px on its long side.
func thumb(ctx context.Context, fh *os.File, ext string) ([]byte, error) {
	kind := thumbKind[ext]
	if kind == "" {
		return nil, errNoThumb
	}
	// the whitelist stops a fake video (an HLS playlist) from making ffmpeg fetch URLs
	ff := []string{"-protocol_whitelist", "file,pipe", "-i", "/dev/fd/3", "-frames:v", "1", "-vf", "scale=256:256:force_original_aspect_ratio=decrease",
		"-f", "image2pipe", "-c:v", "mjpeg", "pipe:1"}
	tries := [][]string{append([]string{"ffmpeg", "-v", "error", "-nostdin"}, ff...)}
	switch kind {
	case "pdf":
		return pdfPage(ctx, fh, 1, 256)
	case "video": // the frame at 1 s skips black lead-ins; a clip shorter than that falls back to the first frame
		tries = append([][]string{append([]string{"ffmpeg", "-v", "error", "-nostdin", "-ss", "1"}, ff...)}, tries...)
	}
	return convert(ctx, fh, tries...)
}

// pdfPage returns one page of a PDF as a JPEG with its long side scaled to px.
func pdfPage(ctx context.Context, fh *os.File, page, px int) ([]byte, error) {
	n := strconv.Itoa(page)
	return convert(ctx, fh, []string{"pdftoppm", "-f", n, "-l", n, "-scale-to", strconv.Itoa(px), "-jpeg", "-singlefile", "/dev/fd/3"})
}

var pdfCount = regexp.MustCompile(`(?m)^Pages:\s+(\d+)`)

func pdfPages(ctx context.Context, fh *os.File) (int, error) {
	out, err := convert(ctx, fh, []string{"pdfinfo", "/dev/fd/3"})
	if err != nil {
		return 0, err
	}
	m := pdfCount.FindSubmatch(out)
	if m == nil {
		return 0, errNoThumb
	}
	return strconv.Atoi(string(m[1]))
}

// convert returns the output of the first command that works. The tools read the already opened file as
// /dev/fd/3, so no path from the request ever reaches their command line.
func convert(ctx context.Context, fh *os.File, tries ...[]string) ([]byte, error) {
	select {
	case thumbSem <- struct{}{}:
		defer func() { <-thumbSem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	for _, a := range tries {
		cmd := exec.CommandContext(ctx, a[0], a[1:]...)
		cmd.ExtraFiles = []*os.File{fh}
		if out, err := cmd.Output(); err == nil && len(out) > 0 {
			return out, nil
		}
	}
	return nil, errNoThumb
}
