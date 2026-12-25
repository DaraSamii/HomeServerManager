package web

import (
	"encoding/json"
	"fmt"
	"image/png"
	"testing"
)

// The browser only offers to install the app when the manifest's icons load and have the size it states.
func TestManifestIcons(t *testing.T) {
	f, err := Static().Open("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var m struct{ Icons []struct{ Src, Sizes string } }
	if err := json.NewDecoder(f).Decode(&m); err != nil || len(m.Icons) == 0 {
		t.Fatalf("manifest: %v, %d icons", err, len(m.Icons))
	}
	for _, ic := range m.Icons {
		p, err := Static().Open(ic.Src)
		if err != nil {
			t.Error(err)
			continue
		}
		c, err := png.DecodeConfig(p)
		p.Close()
		if got := fmt.Sprintf("%dx%d", c.Width, c.Height); err != nil || got != ic.Sizes {
			t.Errorf("%s: %s, want %s (%v)", ic.Src, got, ic.Sizes, err)
		}
	}
}
