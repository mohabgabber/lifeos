package music

import (
	"context"
	"encoding/json"
	integrationfixtures "lifeos/backend/integration/fixtures"
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	musicservice "lifeos/backend/music/service"
	"strings"
	"testing"
	"time"
)

func TestPodcastTransferAccess(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	t.Setenv("LIFEOS_TRANSMISSION_ENABLED", "0")
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC}
	call := integrationfixtures.SettingsClient(t, &s)
	feed := platform.Fields{"feed": platform.Fields{"url": "https://audio.example/feed?secret=redacted", "private": true, "notify": true}}
	if call("one", "v1/music/subscribe", feed, 200)["queued"] != true {
		t.Fatal("subscription was not queued")
	}
	if call("one", "v1/music/subscribe", feed, 200)["existing"] != true {
		t.Fatal("duplicated feed")
	}
	state := call("one", "v1/transfers", platform.Fields{"action": "list", "details": true}, 200)
	raw, _ := json.Marshal(state)
	if !strings.Contains(string(raw), "Podcast feed") || strings.Contains(string(raw), "secret") {
		t.Fatal("wrong transfer view")
	}
	claimed, e := musicservice.PollPodcast(&s, context.Background(), time.Now().Add(time.Minute), func(context.Context, *musicmodel.PodcastOrigin) (musicmodel.PodcastRSS, error) {
		entry := musicmodel.PodcastEntry{Title: "Episode"}
		entry.Enclosure.URL = "https://publisher.example/audio.mp3?secret=redacted"
		return musicmodel.PodcastRSS{Title: "Show", Creator: "Author", Entries: []musicmodel.PodcastEntry{entry}}, nil
	})
	if !claimed || e != nil {
		t.Fatal(claimed, e)
	}
	var id string
	if e = db.QueryRow("SELECT id FROM lifeos_item WHERE app='music' AND kind='episode'").Scan(&id); e != nil {
		t.Fatal(e)
	}
	lease := call("one", "v1/music/stream", platform.Fields{"id": id}, 200)
	path := lease["path"].(string)
	token := platform.Digest(path[strings.LastIndex(path, "/")+1:])
	ctx := context.Background()
	if origin, art, e := musicmodel.PodcastSource(&s, ctx, token, platform.Digest("one")); e != nil || art || !strings.Contains(origin, "publisher.example") {
		t.Fatal("stream not authorized", e)
	}
	if _, _, e = musicmodel.PodcastSource(&s, ctx, token, platform.Digest("two")); e == nil {
		t.Fatal("wrong session")
	}
	var n int
	if e = db.QueryRow("SELECT count(*) FROM lifeos_file WHERE item=$1", id).Scan(&n); e != nil || n != 0 {
		t.Fatal("play stored episode")
	}
	if _, e = db.Exec("INSERT INTO lifeos_app_lock(member,app,verifier) VALUES('one','music','test')"); e != nil {
		t.Fatal(e)
	}
	if _, _, e = musicmodel.PodcastSource(&s, ctx, token, platform.Digest("one")); e == nil {
		t.Fatal("locked stream")
	}
	view := call("one", "v1/transfers", platform.Fields{"action": "list"}, 200)
	if len(view["jobs"].([]any)) != 0 {
		t.Fatal("private details after locking")
	}
}

func TestShieldOffline(t *testing.T) {
	t.Setenv("LIFEOS_SHIELD_ENDPOINT", "")
	t.Setenv("LIFEOS_SECURITY_KEY", platform.RandomID())
	db := integrationfixtures.FinanceTestDatabase(t)
	s := platform.Server{Db: db, Zone: time.UTC}
	call := integrationfixtures.SettingsClient(t, &s)
	if call("one", "v1/shield/status", platform.Fields{}, 200)["online"] != false {
		t.Fatal("no gateway configured")
	}
	call("one", "v1/shield/enroll", platform.Fields{}, 400)
}
