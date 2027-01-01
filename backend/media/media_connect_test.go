package media

import (
	cinemamodel "lifeos/backend/cinema/model"
	"lifeos/backend/internal/platform"
	mediamodel "lifeos/backend/media/model"
	musicmodel "lifeos/backend/music/model"
	"testing"
)

func TestRoomHostWithoutCodeAndRecoverAfterRetry(t *testing.T) {
	call := func(q mediamodel.RoomCommand) platform.Fields {
		t.Helper()
		v, e := mediamodel.MediaRoom("cinema", "m1", "Guest", "host1", q, func(id string) bool { return id == "film" || id == "film2" })
		if e != nil {
			t.Fatal(e)
		}
		return v.(platform.Fields)
	}
	begin := mediamodel.RoomCommand{Action: "start", Item: "film", Ready: true, Speed: 1.5}
	state := call(begin)
	code := state["code"].(string)
	defer func() {
		reply, err := mediamodel.MediaRoom("cinema", "m1", "Guest", "host1", mediamodel.RoomCommand{Action: "leave", Code: code}, func(id string) bool { return id == "film" || id == "film2" })
		ack, ok := reply.(map[string]bool)
		if err != nil || !ok || !ack["ok"] {
			t.Errorf("leave room: %v, %v", reply, err)
		}
	}()
	if code == "" || call(begin)["code"] != code || state["reactions"].([]string) == nil || len(state["ready"].([]string)) != 1 {
		t.Fatal(state)
	}
	v := call(mediamodel.RoomCommand{Action: "publish", Item: "film2", Code: code, Speed: 1.5})
	if v["revision"] != int64(1) || v["speed"] != 1.5 {
		t.Fatal(v)
	}
	_, err := mediamodel.MediaRoom("cinema", "m2", "Two", "guest2", mediamodel.RoomCommand{Action: "join", Code: code}, func(id string) bool { return id == "film" })
	if err == nil {
		t.Fatal("access was not rechecked for the second film")
	}
}

func TestSeriesDoubleEpisodeKeepsOneFile(t *testing.T) {
	slot, _ := cinemamodel.InferSlot(cinemamodel.CinemaMeta{Title: "Fixture S02E03-E04"})
	if slot.Season != 2 || slot.Episode != 3 || slot.Through != 4 {
		t.Fatal(slot)
	}
	single, _ := cinemamodel.InferSlot(cinemamodel.CinemaMeta{Title: "Fixture S02E03 1080p"})
	if single.Through != 0 {
		t.Fatal(single)
	}
}

func TestBookmarkDeleteWinsOverLostAcknowledgement(t *testing.T) {
	var current musicmodel.MusicPosition
	p := musicmodel.MusicPosition{Bookmarks: []musicmodel.MusicNote{{ID: "client-1", At: 20.1, Text: "A"}}}
	for _, op := range []string{"add-bookmark", "delete-bookmark", "add-bookmark", "rename-bookmark", "bookmarks"} {
		if err := musicmodel.EditMusicBookmarks(&current, p, op); err != nil {
			t.Fatal(err)
		}
	}
	if len(current.Bookmarks) != 0 || len(current.DeletedBookmarks) != 1 {
		t.Fatal(current)
	}
}

func TestPlaybackEventsCoalesceAndExcludeSender(t *testing.T) {
	source := make(chan struct{}, 1)
	destination := make(chan struct{}, 1)
	h := musicmodel.ConnectHub{Watchers: map[chan struct{}]string{source: "pc", destination: "phone"}}
	h.NotifyExcept("pc")
	h.NotifyExcept("pc")
	if len(source) != 0 || len(destination) != 1 {
		t.Fatal("incorrect playback notification routing")
	}
}

func TestReplayGainAlbumTrackAndInvalidMetadata(t *testing.T) {
	var m musicmodel.MusicTags
	m.Field("replaygain_track_gain", "+0.00 dB")
	m.Field("REPLAYGAIN_ALBUM_GAIN", "-5.42 dB")
	m.Field("REPLAYGAIN_TRACK_PEAK", "0.820")
	m.Field("REPLAYGAIN_ALBUM_PEAK", "1.03")
	for _, value := range []string{"", "NaN", "Infinity", "-400", "123"} {
		m.Field("REPLAYGAIN_TRACK_GAIN", value)
		m.Field("REPLAYGAIN_ALBUM_PEAK", value)
	}
	if m.Gain == nil || *m.Gain != 0 || m.AlbumGain == nil || *m.AlbumGain != -5.42 || m.Peak != .82 || m.AlbumPeak != 1.03 {
		t.Fatal("track and album normalization must remain independent")
	}
}
