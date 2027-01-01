package main

import (
	"encoding/json"
	"testing"
	"time"
)

func TestMusicIdentification(t *testing.T) {
	var songs []mbSong
	if err := json.Unmarshal([]byte(`[{"title":"Example","score":99,"artist-credit":[{"name":"Artist"}],"releases":[{"id":"11111111-2222-3333-4444-555555555555","status":"Official","title":"Album","date":"2019"}]}]`), &songs); err != nil {
		t.Fatal(err)
	}
	track := musicTags{Title: "Artist - Example.MP3"}
	if id, album, _ := matchMusicRelease(track, songs); id == "" || album != "Album" {
		t.Fatal("filename did not match")
	}
	track.Album = "Custom"
	if id, _, _ := matchMusicRelease(track, songs); id != "" {
		t.Fatal("replaced chosen album")
	}
	for _, title := range []string{"audio.mp3", "person@example.org - private", "folder/file - song"} {
		if a, _ := musicCandidate(musicTags{Title: title}); a != "" {
			t.Fatal("ambiguous metadata")
		}
	}
}
func TestDailyLatestReading(t *testing.T) {
	date := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	r := dailyRecord{Kind: "measurement", Category: "heart", Value: 73, Start: date.UnixMilli(), Source: "watch", Unit: "bpm"}
	old := r
	old.Start--
	old.Value = 47
	for _, x := range dailyReadings(date, 2, []dailyRecord{r, old}) {
		if x["name"] == "Heart rate" {
			if x["value"] != "73 bpm" || x["source"] != "watch" {
				t.Fatal(x)
			}
			return
		}
	}
	t.Fatal("missing reading")
}
