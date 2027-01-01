package music

import (
	"io"
	musicmodel "lifeos/backend/music/model"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPodcastLargeArchive(t *testing.T) {
	src := "<rss xmlns:itunes='urn:itunes'><channel><title>My Show</title><itunes:author>Creator</itunes:author><itunes:image href='https://img.example/show.jpg'/><description>" + strings.Repeat("a", 5<<20) + "</description>" + strings.Repeat("<item><title>Title</title><enclosure url='https://media.example/audio'/></item>", 650) + "</channel></rss>"
	n := 0
	err := musicmodel.DecodePodcast(strings.NewReader(src), func(b musicmodel.PodcastRSS) error {
		if b.Creator != "Creator" || b.Artwork != "https://img.example/show.jpg" || len(b.Entries) > 64 {
			t.Fatal("metadata or batching error")
		}
		n += len(b.Entries)
		return nil
	})
	if err != nil || n != 650 {
		t.Fatal(n, err)
	}
}

func TestPodcastRelayStreamsBeforeEOF(t *testing.T) {
	source, write := io.Pipe()
	defer write.Close()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = musicmodel.RelayPodcast(w, r, &http.Response{StatusCode: 206, Body: source, ContentLength: 8, Header: http.Header{"Content-Type": {"audio/mpeg"}, "Content-Range": {"bytes 10-17/100"}, "Set-Cookie": {"secret"}}}, false, func() bool { return true })
	}))
	defer s.Close()
	defer source.Close()
	go func() { _, _ = write.Write([]byte("1234")) }()
	client := http.Client{Timeout: 2 * time.Second}
	res, e := client.Get(s.URL)
	if e != nil {
		t.Fatal(e)
	}
	defer res.Body.Close()
	buf := make([]byte, 4)
	if _, e = io.ReadFull(res.Body, buf); e != nil || string(buf) != "1234" || res.StatusCode != 206 || res.Header.Get("Content-Range") != "bytes 10-17/100" || res.Header.Get("Set-Cookie") != "" {
		t.Fatal("immediate range delivery", e)
	}
}
