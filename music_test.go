package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMusicLibrary(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	t.Setenv("LIFEOS_MUSIC_WORKER", "")
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC, passwordSlots: make(chan struct{}, 2)}
	api := s.handler()
	if _, err := db.Exec("INSERT INTO sessions VALUES($1,'one',now()+interval '1 hour')", digest("player")); err != nil {
		t.Fatal(err)
	}
	call := func(actor, op string, in fields, status int) fields {
		t.Helper()
		b, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "/api/v1/music/"+op, bytes.NewReader(b))
		r.Header.Set("Authorization", "Bearer "+actor)
		r.Header.Set("X-Ledger", "1")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s want %d got %d %.100s", op, status, w.Code, w.Body.String())
		}
		var out fields
		if err = json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	for key, value := range map[string]string{"country": "Egypt", "language": "English, Arabic", "genre": "arabic pop", "name": "إذاعة مصر"} {
		if results := call("one", "radio", fields{"radio": fields{"action": "search", key: value}}, 200); len(results["stations"].([]any)) != 0 {
			t.Fatalf("excluded stations listed for %s", key)
		}
		call("one", "radio", fields{"radio": fields{"action": "save", key: value, "url": "https://example.org/radio.mp3"}}, 404)
	}
	pcm := make([]byte, appChunk+44)
	copy(pcm, "RIFF")
	copy(pcm[8:], "WAVEfmt ")
	for pos, n := range map[int]int{4: len(pcm) - 8, 16: 16, 20: 65537, 24: 44100, 28: 88200, 32: 16<<16 | 2, 40: appChunk} {
		binary.LittleEndian.PutUint32(pcm[pos:], uint32(n))
	}
	copy(pcm[36:], "data")
	copy(pcm[appChunk-5:], "unique-sample")
	fingerprint := fmt.Sprintf("%x", sha256.Sum256(pcm))
	params := fields{"name": "First Sonatina", "fingerprint": fingerprint, "size": len(pcm)}
	send := func(file string, offset, status int) {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/v1/music/chunk", bytes.NewReader(pcm[offset:min(len(pcm), offset+appChunk)]))
		r.Header.Set("X-Ledger", "1")
		r.Header.Set("Authorization", "Bearer one")
		r.Header.Set("X-Upload", file)
		r.Header.Set("X-Offset", fmt.Sprint(offset))
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("chunk %d %.120s", w.Code, w.Body.String())
		}
	}
	file := call("one", "begin", params, 200)["id"].(string)
	send(file, 0, 200)
	send(file, 0, 409)
	resume := call("one", "begin", params, 200)
	if resume["id"] != file || resume["received"] != float64(appChunk) {
		t.Fatal("upload lost")
	}
	send(file, appChunk, 200)
	call("one", "finish", fields{"id": file, "checksum": "bad"}, 400)
	id := call("one", "finish", fields{"id": file, "checksum": fingerprint}, 200)["id"].(string)
	second := call("one", "begin", params, 200)["id"].(string)
	send(second, 0, 200)
	send(second, appChunk, 200)
	if call("one", "finish", fields{"id": second}, 200)["duplicate"] != id {
		t.Fatal("duplicate not reported")
	}
	call("one", "cancel", fields{"id": second, "confirm": true}, 200)
	var payload, sealed []byte
	if err := db.QueryRow("SELECT payload,sealed FROM lifeos_item JOIN lifeos_file_part ON file_id=$2 AND part=0 WHERE id=$1", id, file).Scan(&payload, &sealed); err != nil || bytes.Contains(payload, []byte("Sonatina")) || bytes.Contains(sealed, pcm[:100]) {
		t.Fatal("encrypted storage", err)
	}
	items := call("one", "library", fields{}, 200)["items"].([]any)
	if len(items) != 1 || items[0].(fields)["data"].(fields)["lossless"] != true {
		t.Fatal("lost lossless metadata")
	}
	if len(call("two", "library", fields{}, 200)["items"].([]any)) != 0 {
		t.Fatal("private listing")
	}
	call("two", "stream", fields{"id": id}, 404)
	stream := func(actor, path string, status int) {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Authorization", "Bearer "+actor)
		r.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", appChunk-5, appChunk+7))
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		if w.Code != status || status == 206 && w.Body.String() != "unique-sample" {
			t.Fatalf("range %d %.60s", w.Code, w.Body.String())
		}
	}
	ticket := call("one", "stream", fields{"id": id, "offline": true}, 200)
	if ticket["key"] == nil {
		t.Fatal("no key")
	}
	path := ticket["path"].(string)
	stream("one", path, 206)
	stream("player", path, 404)
	// Radio playback autosaves a device queue. Never run it through shared
	// playlist rules, and drop stale IDs without changing the active entry.
	station := call("one", "radio", fields{"radio": fields{"action": "save", "name": "Wave", "url": "https://example.org/live.mp3"}}, 200)["id"].(string)
	queue := fields{"queue": fields{"ids": []string{"unavailable", id, station}, "index": 2, "repeat": "off"}}
	for range 2 {
		q := call("one", "queue", queue, 200)["data"].(fields)
		ids := q["ids"].([]any)
		if len(ids) != 2 || ids[0] != id || ids[1] != station || q["index"] != float64(1) {
			t.Fatal("station or position lost")
		}
	}
	qOther := call("two", "queue", queue, 200)["data"].(fields)
	if len(qOther["ids"].([]any)) != 0 || qOther["index"] != float64(0) {
		t.Fatal("private playback items leaked")
	}
	call("one", "playlist", fields{"mix": fields{"name": "Broadcast", "ids": []string{station}}, "audience": "household", "confirm": true}, 400)
	call("one", "radio", fields{"radio": fields{"action": "remove", "id": station}}, 200)
	qGone := call("one", "queue", queue, 200)["data"].(fields)
	if qGone["index"] != float64(0) || len(qGone["ids"].([]any)) != 1 {
		t.Fatal("missing station used by queue")
	}
	mix := fields{"mix": fields{"name": "Shared listening", "ids": []string{id}}, "confirm": true, "audience": "collaborative"}
	call("one", "playlist", mix, 400)
	edit := fields{"id": id, "version": items[0].(fields)["version"], "audience": "household", "confirm": true, "metadata": fields{"title": "New title", "artist": "Duet", "disc": 2, "track": 4}}
	changed := call("one", "edit", edit, 200)
	stream("one", path, 404)
	saved := call("one", "playlist", mix, 200)
	mix["id"] = saved["id"]
	mix["version"] = saved["version"]
	call("two", "playlist", mix, 200)
	call("one", "playlist", mix, 409)
	shared := call("two", "stream", fields{"id": id}, 200)["path"].(string)
	stream("two", shared, 206)
	edit["version"] = changed["version"]
	edit["audience"] = "private"
	call("one", "edit", edit, 200)
	stream("two", shared, 404)
	call("one", "devices", fields{}, 200)
	call("player", "devices", fields{}, 200)
	play := fields{"id": id, "event": "play", "seconds": 4, "progress": fields{"position": 4}}
	call("one", "claim", play, 200)
	call("one", "progress", play, 200)
	call("player", "claim", play, 409)
	play["device"] = call("player", "access", fields{}, 200)["device"]
	play["queue"] = fields{"ids": []string{"gone", id, id}, "index": 2, "repeat": "all", "shuffle": true}
	received := func(token string) bool {
		for _, item := range call(token, "devices", fields{"confirm": true}, 200)["devices"].([]any) {
			if item.(fields)["handoff"] == true {
				q, ok := item.(fields)["queue"].(fields)
				if !ok || q["position"] != float64(4) || q["index"] != float64(1) || q["repeat"] != "all" || q["shuffle"] != true || len(q["ids"].([]any)) != 2 {
					t.Fatal("handoff lost queue, duplicate index or playback settings")
				}
				return true
			}
		}
		return false
	}
	if received("one") {
		t.Fatal("idle tab must not steal a local stream")
	}
	// A paused player can explicitly send the queue after the lease expires.
	if _, err := db.Exec("UPDATE music_player SET touched=now()-interval '90 seconds' WHERE member='one'"); err != nil {
		t.Fatal(err)
	}
	play["confirm"] = true
	call("one", "handoff", play, 200)
	call("one", "handoff", play, 409)
	delete(play, "confirm")
	if received("one") || !received("player") || received("player") {
		t.Fatal("handoff must be claimed exactly once at destination")
	}
	call("one", "progress", play, 409)
	call("player", "progress", play, 200)
	if len(call("one", "history", fields{}, 200)["listens"].([]any)) != 1 {
		t.Fatal("history")
	}
	// An offer must leave the source active until the receiving player starts.
	call("one", "devices", fields{"relay": true}, 200)
	call("player", "devices", fields{"relay": true}, 200)
	target := call("one", "access", fields{}, 200)["device"]
	sent := call("player", "handoff", fields{"relay": true, "id": id, "device": target, "queue": play["queue"], "progress": play["progress"]}, 200)
	offer := sent["offer"]
	incoming := call("one", "devices", fields{"relay": true, "confirm": true}, 200)["incoming"].(fields)
	if offer == nil || incoming["offer"] != offer {
		t.Fatal("missing playback offer")
	}
	if call("one", "devices", fields{"relay": true, "confirm": true}, 200)["incoming"] != nil {
		t.Fatal("two tabs received transfer")
	}
	call("player", "progress", play, 200)
	call("player", "receive", fields{"offer": offer, "id": id, "event": "playing"}, 409)
	call("one", "receive", fields{"offer": offer, "id": id, "event": "playing"}, 200)
	call("player", "progress", play, 409)
	call("two", "remote", fields{"event": "pause", "device": target, "id": id}, 409)
	call("player", "remote", fields{"event": "pause", "device": target, "id": id}, 200)
	poll := func() any { return call("one", "devices", fields{"relay": true, "id": id}, 200)["command"] }
	if poll() != "pause" || poll() != nil {
		t.Fatal("remote command delivery")
	}
	call("one", "clear", fields{"confirm": true}, 200)
	if len(call("one", "history", fields{}, 200)["listens"].([]any)) != 0 {
		t.Fatal("history not cleared")
	}
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Header().Set("Content-Length", "1024")
		_, _ = w.Write([]byte("ID3"))
	}))
	defer mock.Close()
	t.Setenv("MUSIC_WORKER_KEY", randomID())
	t.Setenv("LIFEOS_MUSIC_WORKER", mock.URL)
	call("one", "render", fields{"id": id, "slot": "128"}, 200)
	var job string
	f := appStream{ctx: context.Background(), db: db, app: "music", index: -1}
	if err := db.QueryRow("UPDATE music_conversions SET status='working' WHERE item=$1 RETURNING id,session_key,ticket", id).Scan(&job, &f.session, &f.token); err != nil {
		t.Fatal(err)
	}
	if err := s.renderAudio(&f, job, id, "128"); err == nil {
		t.Fatal("truncated encoding accepted")
	}
	call("one", "stream", fields{"id": id, "slot": "128"}, 404)
	stream("one", call("one", "stream", fields{"id": id}, 200)["path"].(string), 206)
}

func TestMusicCatalogPages(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	a := appRequest{context.Background(), tx, appSession{member: member{ID: "one"}, App: "music"}}
	for i := range 501 {
		if _, err := a.save(appItem{Kind: "playlist", Audience: "private"}, fields{"title": fmt.Sprintf("Playlist %d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	previous, cursor := "", ""
	for page, want := range []int{100, 400, 1} {
		out, err := musicLibrary(a, musicInput{Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		data := out.(fields)
		items := data["items"].([]appItem)
		if len(items) != want {
			t.Fatalf("page %d got %d items, want %d", page, len(items), want)
		}
		if _, ok := data["used"]; ok != (page == 0) {
			t.Fatal("quota must be calculated once")
		}
		for _, x := range items {
			if x.ID <= previous {
				t.Fatal("repeated or unordered cursor")
			}
			previous = x.ID
		}
		cursor = data["nextCursor"].(string)
		if (page == 2 && cursor != "") || (page < 2 && cursor != previous) {
			t.Fatal("invalid continuation")
		}
	}

	for i := range 90 {
		if _, err := a.save(appItem{Kind: "episode", Audience: "private"}, fields{"title": fmt.Sprint(i)}); err != nil {
			t.Fatal(err)
		}
	}
	quick, err := musicLibrary(a, musicInput{Quick: true})
	if err != nil {
		t.Fatal(err)
	}
	data := quick.(fields)
	if data["partial"] != true || len(data["items"].([]appItem)) != 501+24 {
		t.Fatal("expected only a preview of the archive")
	}
	a.ID = "two"
	if result, _, err := musicStart(a); err != nil || len(result) > 0 {
		t.Fatal("private quick catalog isolation", err)
	}
	if items, _, err := a.itemPage([]string{"playlist"}, "", 400); err != nil || len(items) != 0 {
		t.Fatal("private catalog isolation", err)
	}
}

func TestPodcastPrivacyAndIdentity(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	a := appRequest{context.Background(), tx, appSession{member: member{ID: "one"}, App: "music"}}
	cfg := podcastConfig{Title: "Story time", Private: true}
	x, err := a.save(appItem{Kind: "feed", Audience: "private"}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	doc := `<rss><channel><title>Story time</title><item><guid>stable</guid><title>Moon</title><description>Title https://audio.example/test?private=hidden</description><enclosure url="https://audio.example/1.mp3?token=hidden"/></item></channel></rss>`
	for i := range 2 {
		var rss podcastRSS
		if err = xml.Unmarshal([]byte(doc), &rss); err != nil {
			t.Fatal(err)
		}
		out, err := storeEpisodes(a, x, cfg, rss)
		if err != nil || out.(fields)["new"] != 1-i {
			t.Fatal("unstable feed identity", err)
		}
		doc = strings.ReplaceAll(doc, "hidden", "renewed")
	}
	eps, _, err := a.items([]string{"episode"}, "")
	if err != nil || len(eps) != 1 || strings.Contains(string(eps[0].Data), "https://") {
		t.Fatal("feed redaction", err)
	}
	out, err := podcastOPML(a, "export", musicInput{})
	if err != nil || strings.Contains(out.(fields)["xml"].(string), "Story time") {
		t.Fatal("private OPML", err)
	}
	xmlText := `<opml><body><outline><outline xmlUrl="https://example.org/feed"/><outline xmlUrl="https://example.org/feed"/></outline></body></opml>`
	parsed, err := podcastOPML(a, "opml", musicInput{XML: xmlText})
	if err != nil {
		t.Fatal(err)
	}
	feeds := parsed.(fields)["feeds"].([]podcastConfig)
	if len(feeds) != 1 || !feeds[0].Private {
		t.Fatal("OPML duplicates")
	}
}
func TestPodcastBackground(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	s := server{db: db, zone: time.UTC}
	ctx := context.Background()
	tx, e := db.Begin()
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback()
	a := appRequest{ctx, tx, appSession{member: member{ID: "one"}, App: "music"}}
	cfg := podcastConfig{Title: "Sunday Test", Private: true, Notify: true, Background: true, QuietFrom: "22:00", QuietTo: "06:00"}
	feed, e := a.save(appItem{Kind: "feed", Audience: "private"}, cfg)
	if e != nil {
		t.Fatal(e)
	}
	follow, e := a.personal("following", feed.ID)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = a.save(follow, true); e != nil {
		t.Fatal(e)
	}
	origin, _, e := podcastAddress(a, feed.ID)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = a.save(origin, podcastOrigin{URL: "https://audio.example/show?private=hidden"}); e != nil {
		t.Fatal(e)
	}
	at := time.Date(2026, 12, 16, 5, 0, 0, 0, time.UTC)
	if e = a.schedulePodcast(feed.ID, true, at.Add(-time.Hour)); e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	call := settingsClient(t, &s)
	id := "one"
	count := 0
	var during func()
	read := func(_ context.Context, o *podcastOrigin) (podcastRSS, error) {
		count++
		if count > 1 && o.ETag != "known" {
			t.Fatal("validator was not reused")
		}
		if during != nil {
			during()
		}
		o.ETag = "known"
		ep := podcastEntry{ID: id, Title: "Test episode"}
		ep.Enclosure.URL = "https://audio.example/e.mp3?private=hidden"
		return podcastRSS{Entries: []podcastEntry{ep, ep}}, nil
	}
	check := func(d time.Duration, claimed bool) {
		t.Helper()
		got, err := s.pollPodcast(ctx, at.Add(d), read)
		if err != nil || got != claimed {
			t.Fatal("poll", d, got, err)
		}
	}
	totals := func(items, notices int) {
		t.Helper()
		var episodes, alerts int
		if e = db.QueryRow(`SELECT (SELECT count(*) FROM lifeos_item WHERE app='music' AND kind='episode'),
 (SELECT count(*) FROM lifeos_notice WHERE member='one' AND app='music' AND event='podcast-release')`).Scan(&episodes, &alerts); e != nil || episodes != items || alerts != notices {
			t.Fatal(episodes, alerts, e)
		}
	}
	check(-time.Minute, false)
	check(0, true)
	totals(1, 0)
	check(10*time.Minute, false)
	id = "two"
	check(time.Hour, true)
	totals(2, 1)
	check(2*time.Hour, true)
	totals(2, 1)
	if _, e = db.Exec("INSERT INTO lifeos_app_lock(member,app,verifier) VALUES('one','music','fixture')"); e != nil {
		t.Fatal(e)
	}
	check(3*time.Hour, false)
	if _, e = db.Exec("DELETE FROM lifeos_app_lock WHERE member='one' AND app='music'"); e != nil {
		t.Fatal(e)
	}
	change := func(op string, version int, background bool) {
		call("one", "v1/music/"+op, fields{"id": feed.ID, "version": version, "confirm": true, "feed": fields{"title": cfg.Title, "notify": true, "background": background, "private": true}}, 200)
	}
	id = "three"
	during = func() { change("subscribe", 4, false) }
	check(3*time.Hour, true)
	check(4*time.Hour, false)
	totals(2, 1)
	change("subscribe", 5, true)
	if _, e = db.Exec("UPDATE lifeos_podcast_due SET due=$1", at); e != nil {
		t.Fatal(e)
	}
	during = func() { change("unsubscribe", 6, false) }
	check(5*time.Hour, true)
	check(6*time.Hour, false)
	totals(2, 1)
	if count != 5 {
		t.Fatal(count)
	}
}

func TestPodcastCompactCatalog(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	a := appRequest{context.Background(), tx, appSession{member: member{ID: "one"}, App: "music"}}
	show, err := a.save(appItem{Kind: "feed", Audience: "private"}, podcastConfig{Title: "Morning"})
	if err != nil {
		t.Fatal(err)
	}
	var marked []string
	for i := range 65 {
		episode, err := a.save(appItem{Kind: "episode", Parent: show.ID, Audience: "private"}, fields{"title": fmt.Sprint(i), "published": fmt.Sprintf("%04d", i)})
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 || i == 64 {
			marked = append(marked, episode.ID)
		}
	}
	start := time.Now()
	got, err := musicLibrary(a, musicInput{Catalog: true})
	if err != nil {
		t.Fatal(err)
	}
	result := got.(fields)
	m := result["shows"].(fields)
	if len(result["items"].([]appItem)) != 0 || m["counts"].(map[string]int)[show.ID] != 65 || m["following"].(map[string]bool)[show.ID] {
		t.Fatal("catalog eagerly loads or follows shows")
	}
	t.Logf("catalog with 65 episodes: %v", time.Since(start))
	delta, err := musicShows(a, musicInput{Known: map[string]int{show.ID: show.Version}})
	if err != nil || len(delta["items"].([]appItem)) != 0 {
		t.Fatal("unchanged show transmitted", err)
	}
	for _, id := range marked {
		if _, err = a.save(appItem{Kind: "progress", Parent: id, Audience: "private"}, musicPosition{Position: 42, Duration: 123}); err != nil {
			t.Fatal(err)
		}
	}
	cursor := ""
	for _, size := range []int{60, 5} {
		page, err := episodePage(a, musicInput{ID: show.ID, Cursor: cursor})
		if err != nil || len(page["items"].([]appItem)) != size {
			t.Fatal("paging", err)
		}
		if len(page["progress"].(map[string]json.RawMessage)) != 1 {
			t.Fatal("expected only this page's saved progress")
		}
		cursor = page["nextCursor"].(string)
	}
	a.ID = "two"
	other, err := episodePage(a, musicInput{ID: show.ID})
	if err != nil || len(other["items"].([]appItem)) != 0 || len(other["progress"].(map[string]json.RawMessage)) != 0 {
		t.Fatal("private episodes accessible", err)
	}
}

// Thousands of unplayed episodes must stay off the startup hot path.
// Only the 90 authorized summaries should be opened, including during sync.
func TestPodcastCatalogScale(t *testing.T) {
	t.Setenv("LIFEOS_SECURITY_KEY", randomID())
	db := financeTestDatabase(t)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	a := appRequest{context.Background(), tx, appSession{member: member{ID: "one"}, App: "music"}}
	known := map[string]int{}
	for i := range 90 {
		feed, e := a.save(appItem{Kind: "feed", Audience: "private"}, podcastConfig{Title: fmt.Sprintf("Daily %d", i)})
		if e != nil {
			t.Fatal(e)
		}
		known[feed.ID] = feed.Version
	}
	// Marker ciphertext deliberately unreadable if a regression opens the archive.
	if _, err = tx.Exec("INSERT INTO lifeos_item(app,owner,id,kind,parent,payload) SELECT 'music',owner,id||'-'||n,'episode',id,'marker'::bytea FROM lifeos_item CROSS JOIN generate_series(1,100) AS n WHERE kind='feed'"); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec("INSERT INTO lifeos_podcast_due(item,due,state) SELECT id,now(),'running' FROM lifeos_item WHERE kind='feed'"); err != nil {
		t.Fatal(err)
	}
	for _, hot := range []bool{false, true} {
		req := musicInput{Catalog: true}
		if hot {
			req.Known = known
		}
		start := time.Now()
		result, e := musicLibrary(a, req)
		if e != nil {
			t.Fatal(e)
		}
		data := result.(fields)
		shows := data["shows"].(fields)
		summary := len(shows["items"].([]appItem))
		raw, _ := json.Marshal(result)
		t.Logf("warm=%v 9000 episodes, 90 syncing feeds: %v for 1 library request, %d bytes, %d summaries", hot, time.Since(start), len(raw), summary)
		if (hot && summary != 0) || (!hot && summary != 90) || len(data["items"].([]appItem)) != 0 || len(shows["states"].(map[string]string)) != 90 {
			t.Fatal("unexpected episode hydration or empty manifest")
		}
	}
}
