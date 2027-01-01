package media

import (
	mediamodel "lifeos/backend/media/model"
	"strings"
	"testing"
)

func TestDirectMediaLinks(t *testing.T) {
	for _, raw := range []string{
		"http://media.example/title.mp4", "https://user:pw@media.example/title.mp4",
		"https://127.0.0.1/", "https://10.10.0.1/", "https://169.254.169.254/",
		"https://[::ffff:192.168.0.1]/", "https://localhost/a", "https://loop.localhost/a",
		"https://media.example:8000/", "file:///tmp/x", "https://media.example/a#private",
	} {
		if _, err := mediamodel.DirectMediaJob("cinema", mediamodel.YoutubeInput{URL: raw}); err == nil {
			t.Errorf("accepted invalid source %s", raw)
		}
	}
	raw := "https://media.example/files/Studio%20session.mp4?ticket=hidden"
	j, err := mediamodel.DirectMediaJob("cinema", mediamodel.YoutubeInput{URL: raw})
	if err != nil || !j.Direct || j.Source != raw || j.Title != "Studio session" || j.Playlist || len(j.IDs) != 1 {
		t.Fatal("direct media metadata", err)
	}
	if _, err = mediamodel.DirectMediaJob("music", mediamodel.YoutubeInput{URL: raw, Title: strings.Repeat("x", 201)}); err == nil {
		t.Fatal("oversized title accepted")
	}
}
