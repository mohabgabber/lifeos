package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPodcastLargeArchive(t *testing.T) {
	src := "<rss xmlns:itunes='urn:itunes'><channel><title>My Show</title><itunes:author>Creator</itunes:author><itunes:image href='https://img.example/show.jpg'/><description>" + strings.Repeat("a", 5<<20) + "</description>" + strings.Repeat("<item><title>Title</title><enclosure url='https://media.example/audio'/></item>", 650) + "</channel></rss>"
	n := 0
	err := decodePodcast(strings.NewReader(src), func(b podcastRSS) error {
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
		_ = relayPodcast(w, r, &http.Response{StatusCode: 206, Body: source, ContentLength: 8, Header: http.Header{"Content-Type": {"audio/mpeg"}, "Content-Range": {"bytes 10-17/100"}, "Set-Cookie": {"secret"}}}, false, func() bool { return true })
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
func TestPodcastTransferAccess(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	t.Setenv("LIFEOS_TRANSMISSION_ENABLED", "0")
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC}
	call := settingsClient(t, &s)
	feed := fields{"feed": fields{"url": "https://audio.example/feed?secret=redacted", "private": true, "notify": true}}
	if call("one", "v1/music/subscribe", feed, 200)["queued"] != true {
		t.Fatal("subscription was not queued")
	}
	if call("one", "v1/music/subscribe", feed, 200)["existing"] != true {
		t.Fatal("duplicated feed")
	}
	state := call("one", "v1/transfers", fields{"action": "list", "details": true}, 200)
	raw, _ := json.Marshal(state)
	if !strings.Contains(string(raw), "Podcast feed") || strings.Contains(string(raw), "secret") {
		t.Fatal("wrong transfer view")
	}
	claimed, e := s.pollPodcast(context.Background(), time.Now().Add(time.Minute), func(context.Context, *podcastOrigin) (podcastRSS, error) {
		entry := podcastEntry{Title: "Episode"}
		entry.Enclosure.URL = "https://publisher.example/audio.mp3?secret=redacted"
		return podcastRSS{Title: "Show", Creator: "Author", Entries: []podcastEntry{entry}}, nil
	})
	if !claimed || e != nil {
		t.Fatal(claimed, e)
	}
	var id string
	if e = db.QueryRow("SELECT id FROM lifeos_item WHERE app='music' AND kind='episode'").Scan(&id); e != nil {
		t.Fatal(e)
	}
	lease := call("one", "v1/music/stream", fields{"id": id}, 200)
	path := lease["path"].(string)
	token := digest(path[strings.LastIndex(path, "/")+1:])
	ctx := context.Background()
	if origin, art, e := s.podcastSource(ctx, token, digest("one")); e != nil || art || !strings.Contains(origin, "publisher.example") {
		t.Fatal("stream not authorized", e)
	}
	if _, _, e = s.podcastSource(ctx, token, digest("two")); e == nil {
		t.Fatal("wrong session")
	}
	var n int
	if e = db.QueryRow("SELECT count(*) FROM lifeos_file WHERE item=$1", id).Scan(&n); e != nil || n != 0 {
		t.Fatal("play stored episode")
	}
	if _, e = db.Exec("INSERT INTO lifeos_app_lock(member,app,verifier) VALUES('one','music','test')"); e != nil {
		t.Fatal(e)
	}
	if _, _, e = s.podcastSource(ctx, token, digest("one")); e == nil {
		t.Fatal("locked stream")
	}
	view := call("one", "v1/transfers", fields{"action": "list"}, 200)
	if len(view["jobs"].([]any)) != 0 {
		t.Fatal("private details after locking")
	}
}
func TestShieldOffline(t *testing.T) {
	t.Setenv("LIFEOS_SHIELD_ENDPOINT", "")
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC}
	call := settingsClient(t, &s)
	if call("one", "v1/shield/status", fields{}, 200)["online"] != false {
		t.Fatal("no gateway configured")
	}
	call("one", "v1/shield/enroll", fields{}, 400)
}
