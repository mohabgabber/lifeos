package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCinemaQualityProfiles(t *testing.T) {
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("requires " + tool)
		}
	}
	dir := t.TempDir()
	if err := exec.CommandContext(t.Context(), "ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=gray:s=1920x1080:r=12", "-t", "1", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-f", "mp4", filepath.Join(dir, "input")).Run(); err != nil {
		t.Fatal(err)
	}
	for _, profile := range []string{"360p", "480p", "720p", "1080p"} {
		if err := render(t.Context(), dir, profile); err != nil {
			t.Fatalf("%s encode: %v", profile, err)
		}
		out, err := exec.CommandContext(t.Context(), "ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=height", "-of", "csv=p=0", filepath.Join(dir, "000000.ts")).Output()
		if err != nil || !strings.HasPrefix(strings.TrimSpace(string(out)), strings.TrimSuffix(profile, "p")) {
			t.Errorf("%s height: %q, %v", profile, out, err)
		}
	}
}
