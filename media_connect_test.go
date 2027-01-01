package main

import (
	"testing"
	"time"
)

func demoConnect(now time.Time) (*connectHub, connectState) {
	h := &connectHub{devices: map[string]connectedDevice{"pc": {"Windows PC", now}, "phone": {"Android", now}}, receipts: map[string]string{}}
	s := connectState{Queue: musicQueue{IDs: []string{"same", "same", "last"}, Entries: []string{"first", "second", "third"}, Repeat: "off", Position: 15}, Speed: 1, Volume: .5, Duration: 120}
	h.publish("pc", s, now)
	return h, s
}

func TestConnectOrderAndOccurrence(t *testing.T) {
	now := time.Now()
	h, s := demoConnect(now)
	cmd := connectInput{Session: h.session, Item: h.item, Occurrence: h.occurrence, Action: "seek", Value: 30, Nonce: "one"}
	if err := h.enqueue(cmd, "phone", now); err != nil {
		t.Fatal(err)
	}
	if err := h.enqueue(cmd, "phone", now); err != nil || len(h.commands) != 1 {
		t.Fatal("duplicated request", err)
	}
	cmd.Nonce = "two"
	cmd.Value = 31
	if err := h.enqueue(cmd, "phone", now); err != nil || len(h.commands) != 1 || h.receipts["one"] != "superseded" {
		t.Fatal("coalescing", err)
	}
	cmd.Action = "pause"
	cmd.Nonce = "three"
	if err := h.enqueue(cmd, "phone", now); err != nil || len(h.commands) != 2 {
		t.Fatal("ordering", err)
	}
	s.Queue.Index = 1
	h.publish("pc", s, now)
	if len(h.commands) > 0 || h.session == cmd.Session || h.receipts["three"] != "expired" {
		t.Fatal("prior occurrence leaked")
	}
	cmd.Nonce = "stale"
	if err := h.enqueue(cmd, "phone", now); err == nil {
		t.Fatal("late command affected a repeated track")
	}
	s.Queue.Entries = []string{"one", "one", "other"}
	if s.valid() {
		t.Fatal("ambiguous occurrences")
	}
}
func TestConnectReadinessAndFailure(t *testing.T) {
	now := time.Now()
	h, s := demoConnect(now)
	cmd := connectInput{Session: h.session, Item: h.item, Occurrence: h.occurrence, Action: "move", Nonce: "one", Target: "phone"}
	if err := h.enqueue(cmd, "pc", now.Add(7*time.Second)); err == nil {
		t.Fatal("sleeping receiver")
	}
	if err := h.enqueue(cmd, "pc", now); err != nil || h.owner != "pc" || h.move.stage != "prepare" {
		t.Fatal("premature transfer", err)
	}
	cmd.Nonce = "two"
	if err := h.enqueue(cmd, "pc", now); err == nil {
		t.Fatal("simultaneous moves")
	}
	s.Queue.Index = 2
	h.publish("pc", s, now)
	if h.move != nil || h.receipts["one"] != "expired" || h.owner != "pc" {
		t.Fatal("track change must abandon move")
	}
}

func TestConnectRejectsStaleEditsAndLiveSeek(t *testing.T) {
	now := time.Now()
	h, s := demoConnect(now)
	cmd := connectInput{Session: h.session, Item: h.item, Occurrence: h.occurrence, Action: "queue", Nonce: "queue", State: &s}
	if err := h.enqueue(cmd, "phone", now); err == nil {
		t.Fatal("unversioned queue edit")
	}
	s.Live = true
	h.publish("pc", s, now)
	cmd.Action = "seek"
	if err := h.enqueue(cmd, "phone", now); err == nil {
		t.Fatal("live seek")
	}
	cmd.Action = "volume"
	cmd.Value = 1.1
	if err := h.enqueue(cmd, "phone", now); err == nil {
		t.Fatal("invalid volume")
	}
}

func TestRoomHostWithoutCodeAndRecoverAfterRetry(t *testing.T) {
	call := func(q roomCommand) fields {
		t.Helper()
		v, e := mediaRoom("cinema", "m1", "Guest", "host1", q, func(id string) bool { return id == "film" || id == "film2" })
		if e != nil {
			t.Fatal(e)
		}
		return v.(fields)
	}
	begin := roomCommand{Action: "start", Item: "film", Ready: true, Speed: 1.5}
	state := call(begin)
	code := state["code"].(string)
	defer func() {
		reply, err := mediaRoom("cinema", "m1", "Guest", "host1", roomCommand{Action: "leave", Code: code}, func(id string) bool { return id == "film" || id == "film2" })
		ack, ok := reply.(map[string]bool)
		if err != nil || !ok || !ack["ok"] {
			t.Errorf("leave room: %v, %v", reply, err)
		}
	}()
	if code == "" || call(begin)["code"] != code || state["reactions"].([]string) == nil || len(state["ready"].([]string)) != 1 {
		t.Fatal(state)
	}
	v := call(roomCommand{Action: "publish", Item: "film2", Code: code, Speed: 1.5})
	if v["revision"] != int64(1) || v["speed"] != 1.5 {
		t.Fatal(v)
	}
	_, err := mediaRoom("cinema", "m2", "Two", "guest2", roomCommand{Action: "join", Code: code}, func(id string) bool { return id == "film" })
	if err == nil {
		t.Fatal("access was not rechecked for the second film")
	}
}

func TestSeriesDoubleEpisodeKeepsOneFile(t *testing.T) {
	slot, _ := inferSlot(cinemaMeta{Title: "Fixture S02E03-E04"})
	if slot.Season != 2 || slot.Episode != 3 || slot.Through != 4 {
		t.Fatal(slot)
	}
	single, _ := inferSlot(cinemaMeta{Title: "Fixture S02E03 1080p"})
	if single.Through != 0 {
		t.Fatal(single)
	}
}

func TestCompactUpdatesAreScopedToOneOutputAndRevision(t *testing.T) {
	h, _ := demoConnect(time.Now())
	delta := connectInput{Action: "poll", Compact: true, Session: h.session, Revision: h.queueRevision, State: &connectState{Speed: 1, Queue: musicQueue{Repeat: "off", Index: 1}}}
	if err := h.expand(delta, "phone"); err == nil {
		t.Fatal("reader borrowed the owner's sequence")
	}
	if err := h.expand(delta, "pc"); err != nil || delta.State.occurrence() != "second" {
		t.Fatal("lost occurrence", err)
	}
	delta.Revision++
	if err := h.expand(delta, "pc"); err == nil {
		t.Fatal("accepted a stale revision")
	}
	h.state.Live = true
	for _, capability := range h.capabilities(false) {
		if capability == "seek" {
			t.Fatal("live seek advertised")
		}
	}
	for _, capability := range h.capabilities(true) {
		if capability == "timer" {
			t.Fatal("unsupported timer advertised")
		}
	}
}

func TestBookmarkDeleteWinsOverLostAcknowledgement(t *testing.T) {
	var current musicPosition
	p := musicPosition{Bookmarks: []musicNote{{ID: "client-1", At: 20.1, Text: "A"}}}
	for _, op := range []string{"add-bookmark", "delete-bookmark", "add-bookmark", "rename-bookmark", "bookmarks"} {
		if err := editMusicBookmarks(&current, p, op); err != nil {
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
	h := connectHub{watchers: map[chan struct{}]string{source: "pc", destination: "phone"}}
	h.notifyExcept("pc")
	h.notifyExcept("pc")
	if len(source) != 0 || len(destination) != 1 {
		t.Fatal("incorrect playback notification routing")
	}
}

func TestReplayGainAlbumTrackAndInvalidMetadata(t *testing.T) {
	var m musicTags
	m.field("replaygain_track_gain", "+0.00 dB")
	m.field("REPLAYGAIN_ALBUM_GAIN", "-5.42 dB")
	m.field("REPLAYGAIN_TRACK_PEAK", "0.820")
	m.field("REPLAYGAIN_ALBUM_PEAK", "1.03")
	for _, value := range []string{"", "NaN", "Infinity", "-400", "123"} {
		m.field("REPLAYGAIN_TRACK_GAIN", value)
		m.field("REPLAYGAIN_ALBUM_PEAK", value)
	}
	if m.Gain == nil || *m.Gain != 0 || m.AlbumGain == nil || *m.AlbumGain != -5.42 || m.Peak != .82 || m.AlbumPeak != 1.03 {
		t.Fatal("track and album normalization must remain independent")
	}
}

func TestTransferredOutputRequiresPlaybackAndExplicitRollback(t *testing.T) {
	now := time.Now()
	h, s := demoConnect(now)
	s.Playing = true
	h.receipts["move"] = "pending"
	transfer := &connectMove{"pc", "phone", "move", "commit", now.Add(time.Second), s}
	h.accept(transfer, now, true)
	if h.owner != "phone" || h.move != transfer || h.state.Playing || h.receipts["move"] != "pending" {
		t.Fatal("destination must first verify playback")
	}
	in := connectInput{Action: "stopped", Nonce: "move", Session: h.session}
	if h.settle("pc", in, now) == nil || h.settle("phone", in, now.Add(time.Minute)) == nil {
		t.Fatal("a stale or untrusted source cannot demand recovery")
	}
	if err := h.settle("phone", in, now); err != nil || h.owner != "phone" || transfer.stage != "recover" {
		t.Fatal("a stop permits reauthorization, not immediate ownership")
	}
	if h.settle("phone", in, now) == nil {
		t.Fatal("a repeated stop must not extend recovery")
	}
	h.accept(transfer, now, true)
	in.Action = "confirmed"
	in.Session = h.session
	in.State = &s
	s.Queue.Index = 1
	if h.settle("phone", in, now) == nil {
		t.Fatal("duplicate track occurrence changed")
	}
	s.Queue.Index = 0
	if err := h.settle("phone", in, now); err != nil || h.move != nil || !h.state.Playing || h.receipts["move"] != "applied" {
		t.Fatal("healthy output not confirmed")
	}
}
