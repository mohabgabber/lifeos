package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

type musicNote struct {
	ID   string  `json:"id,omitempty"`
	At   float64 `json:"at"`
	Text string  `json:"text"`
}
type recording struct {
	RadioLanguage string `json:"radioLanguage,omitempty"`
	musicTags
	Description string      `json:"description,omitempty"`
	Summary     string      `json:"summary,omitempty"`
	Transcript  []musicNote `json:"transcript,omitempty"`
	Chapters    []musicNote `json:"chapters,omitempty"`
	Published   string      `json:"published,omitempty"`
	Source      string      `json:"source,omitempty"`
	Edited      bool        `json:"edited,omitempty"`
	Peaks       []int       `json:"peaks,omitempty"`
}
type musicPosition struct {
	Position         float64     `json:"position"`
	Duration         float64     `json:"duration"`
	Favorite         bool        `json:"favorite"`
	Rating           int         `json:"rating"`
	Count            int         `json:"count"`
	PlayedAt         string      `json:"playedAt,omitempty"`
	Played           bool        `json:"played"`
	Archived         bool        `json:"archived"`
	Retain           bool        `json:"retain"`
	Bookmarks        []musicNote `json:"bookmarks,omitempty"`
	DeletedBookmarks []string    `json:"deletedBookmarks,omitempty"`
}
type musicConditions struct {
	Genre  string `json:"genre,omitempty"`
	Rating int    `json:"rating,omitempty"`
	Year   int    `json:"year,omitempty"`
	Days   int    `json:"days,omitempty"`
}
type musicMix struct {
	Conditions *musicConditions `json:"conditions,omitempty"`
	Name       string           `json:"name"`
	IDs        []string         `json:"ids"`
	Rule       string           `json:"rule,omitempty"`
	Match      string           `json:"match,omitempty"`
}
type musicQueue struct {
	Entries []string `json:"entries,omitempty"`

	IDs      []string `json:"ids"`
	Index    int      `json:"index"`
	Position float64  `json:"position"`
	Repeat   string   `json:"repeat"`
	Shuffle  bool     `json:"shuffle"`
}
type podcastOptions struct {
	SkipSilence bool `json:"skipSilence"`
	Enhance     bool `json:"enhance"`
	Normalize   bool `json:"normalize"`
	NoRewind    bool `json:"noRewind"`
}
type musicOptions struct {
	Podcasts    map[string]podcastOptions `json:"podcasts,omitempty"`
	NoRewind    bool                      `json:"noRewind"`
	ShowSpeeds  map[string]float64        `json:"showSpeeds,omitempty"`
	Wifi        string                    `json:"wifi"`
	Mobile      string                    `json:"mobile"`
	Download    string                    `json:"download"`
	WifiOnly    bool                      `json:"wifiOnly"`
	OfflineMB   int                       `json:"offlineMB"`
	History     bool                      `json:"history"`
	LockScreen  bool                      `json:"lockScreen"`
	Normalize   bool                      `json:"normalize"`
	Crossfade   int                       `json:"crossfade"`
	Back        int                       `json:"back"`
	Forward     int                       `json:"forward"`
	SkipSilence bool                      `json:"skipSilence"`
	Enhance     bool                      `json:"enhance"`
}
type musicInput struct {
	Connect     *connectInput  `json:"connect"`
	Catalog     bool           `json:"catalog"`
	Known       map[string]int `json:"known"`
	Relay       bool           `json:"relay"`
	Offer       string         `json:"offer"`
	IDs         []string       `json:"ids"`
	Radio       radioRequest   `json:"radio"`
	YouTube     youtubeInput   `json:"youtube"`
	ID          string         `json:"id"`
	Slot        string         `json:"slot"`
	Version     int            `json:"version"`
	Confirm     bool           `json:"confirm"`
	Audience    string         `json:"audience"`
	Name        string         `json:"name"`
	Size        int64          `json:"size"`
	Fingerprint string         `json:"fingerprint"`
	Checksum    string         `json:"checksum"`
	Metadata    recording      `json:"metadata"`
	Progress    musicPosition  `json:"progress"`
	Queue       musicQueue     `json:"queue"`
	Mix         musicMix       `json:"mix"`
	Options     musicOptions   `json:"options"`
	Cursor      string         `json:"cursor"`
	Quick       bool           `json:"quick"`
	Device      string         `json:"device"`
	Event       string         `json:"event"`
	Seconds     float64        `json:"seconds"`
	Year        int            `json:"year"`
	Offline     bool           `json:"offline"`
	Feed        podcastConfig  `json:"feed"`
	XML         string         `json:"xml"`
}

var musicProfiles = []string{"64", "128", "256", "320"}

func (s *server) musicRoutes(register func(string, endpoint)) {
	register("GET /api/v1/music/events", s.mediaEvents)
	register("GET "+cinemaRoot+"events", s.mediaEvents)
	s.registerApp(register, "music", strings.Fields("flow resume-queue room waveform identify library shows episodes follow youtube begin chunk finish edit erase cancel playlist progress queue devices remote receive claim handoff stop history clear settings stream render radio subscribe unsubscribe refresh opml export fetch discard"), musicAPI)
}
func musicAPI(a appRequest, action string, r *http.Request) (any, error) {
	if action == "room" {
		return musicRoom(a, r)
	}
	if action == "chunk" {
		return a.chunk(r)
	}
	var in musicInput
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	switch action {
	case "waveform":
		return musicWave(a, in.ID)
	case "remote", "receive":
		return musicRelay(a, action, in)
	case "flow":
		return mixFlow(a, in)
	case "resume-queue":
		return resumeQueue(a, in.ID)
	case "identify":
		if a.Restricted || len(in.IDs) > 100 {
			return nil, forbidden
		}
		for _, id := range in.IDs {
			x, e := a.get(id, false)
			if e != nil || !x.Owned || x.Kind != "track" {
				return nil, forbidden
			}
			if e = queueMusicMatch(a, id); e != nil {
				return nil, e
			}
		}
		return done, nil
	case "radio":
		return radioAPI(a, in.Radio)
	case "youtube":
		return manageYoutube(a, in.YouTube)
	case "episodes":
		return episodePage(a, in)
	case "shows", "follow":
		if action == "follow" {
			x, err := a.get(in.ID, false)
			if err != nil || x.Kind != "feed" || a.Restricted {
				return nil, forbidden
			}
			link, err := a.personal("following", x.ID)
			if err != nil {
				return nil, err
			}
			if in.Confirm && link.Version == 0 {
				_, err = a.save(link, true)
			}
			if !in.Confirm && link.Version > 0 {
				err = a.erase(link.ID, link.Version)
			}
			if err != nil {
				return nil, err
			}
		}
		return musicShows(a, in)
	case "library":
		return musicLibrary(a, in)
	case "begin":
		return musicBegin(a, in)
	case "finish":
		return musicFinish(a, in)
	case "cancel":
		f, e := a.file(in.ID)
		if e != nil {
			return nil, e
		}
		if f.Checksum != "" || !in.Confirm {
			return nil, bad("Confirm cancellation of an unfinished upload")
		}
		if f.Slot == "original" {
			x, e := a.get(f.item, true)
			if e != nil {
				return nil, e
			}
			if x.Kind == "upload" {
				return done, a.erase(x.ID, x.Version)
			}
		}
		_, e = a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_file WHERE app='music' AND id=$1 AND owner=$2", in.ID, a.ID)
		return done, e
	case "edit", "erase", "playlist":
		return musicEdit(a, action, in)
	case "stream":
		if in.Slot == "" {
			in.Slot = "original"
		}
		if in.Slot != "original" && in.Slot != "art" && !slices.Contains(musicProfiles, in.Slot) {
			return nil, bad("Choose a supported playback quality")
		}
		ticket, err := a.ticket(in.ID, in.Slot, in.Offline)
		if !in.Offline && !a.Restricted && errors.Is(err, sql.ErrNoRows) {
			return a.podcastTicket(in.ID, in.Slot)
		}
		if err == nil && in.Offline {
			var checksum string
			if err = a.tx.QueryRowContext(a.ctx, "SELECT checksum FROM lifeos_file WHERE app='music' AND id=$1 AND item=$2", ticket["file"], in.ID).Scan(&checksum); err != nil {
				return nil, err
			}
			if key, ok := ticket["key"].(string); ok && len(checksum) == 64 {
				ticket["verification"] = digest("offline-file/" + key + "/" + strings.ToLower(checksum))
			}
		}
		return ticket, err
	case "progress", "queue", "devices", "claim", "handoff", "stop", "history", "clear", "settings":
		return musicListen(a, action, in)
	case "render":
		return musicConvert(a, in)
	default:
		return musicPodcasts(a, action, in)
	}
}

func musicLibrary(a appRequest, in musicInput) (any, error) {
	if in.Event == "resolve" {
		if len(in.IDs) > 5000 {
			return nil, bad("Choose up to 5,000 recordings")
		}
		rs, err := a.tx.QueryContext(a.ctx, appItemQuery+" AND i.id=ANY($3) AND (i.kind IN ('track','episode') OR (i.owner=$2 AND i.kind='station' AND NOT $4))", a.App, a.ID, in.IDs, a.Restricted)
		if err != nil {
			return nil, err
		}
		items, _, err := a.scanPage(rs, 5000)
		return fields{"items": slices.DeleteFunc(items, unavailableStation)}, err
	}

	size := 100
	if in.Cursor != "" {
		size = 400
	}
	var list []appItem
	var cursor string
	var err error
	if in.Catalog {
		list, cursor, err = musicStart(a, in)
	} else if in.Quick && in.Cursor == "" {
		list, cursor, err = musicStart(a)
	} else {
		list, cursor, err = a.itemPage([]string{"track", "upload", "progress", "playlist", "episode", "feed", "settings", "station"}, in.Cursor, size)
	}
	if err != nil {
		return nil, err
	}
	list = slices.DeleteFunc(list, unavailableStation)
	if in.Cursor != "" {
		return fields{"items": list, "nextCursor": cursor}, nil
	}
	used, e := a.usage()
	if e != nil {
		return nil, e
	}
	result := fields{"items": list, "nextCursor": cursor, "used": used, "quotaMB": a.Quota, "encoder": audioEncoderAvailable()}
	if in.Quick && cursor == "background" {
		result["partial"] = true
		result["nextCursor"] = ""
	}
	states := map[string]string{}
	feeds, err := a.tx.QueryContext(a.ctx, "SELECT d.item,d.state FROM lifeos_podcast_due d JOIN lifeos_item i ON i.app='music' AND i.id=d.item WHERE i.owner=$1 AND d.state<>'complete'", a.ID)
	if err != nil {
		return nil, err
	}
	for feeds.Next() {
		var id, state string
		if err = feeds.Scan(&id, &state); err != nil {
			feeds.Close()
			return nil, err
		}
		states[id] = state
	}
	feeds.Close()
	if err = feeds.Err(); err != nil {
		return nil, err
	}
	result["feedStates"] = states
	if in.Catalog {
		shows, e := musicShows(a, in)
		if e != nil {
			return nil, e
		}
		result["shows"] = shows
	}
	q, e := a.personal("queue", deviceID(a.Session))
	if e != nil {
		return nil, e
	}
	if q.Version > 0 {
		result["queue"] = q.Data
	}
	jobs, e := a.tx.QueryContext(a.ctx, `SELECT j.item,j.profile,j.status FROM music_conversions j JOIN lifeos_item i ON i.app='music' AND i.id=j.item WHERE i.owner=$1`, a.ID)
	if e != nil {
		return nil, e
	}
	defer jobs.Close()
	conversions := map[string]map[string]string{}
	for jobs.Next() {
		var id, quality, status string
		if e = jobs.Scan(&id, &quality, &status); e != nil {
			return nil, e
		}
		if conversions[id] == nil {
			conversions[id] = map[string]string{}
		}
		conversions[id][quality] = status
	}
	if e = jobs.Err(); e != nil {
		return nil, e
	}
	result["conversions"] = conversions
	return result, nil
}

func musicBegin(a appRequest, in musicInput) (any, error) {
	slot := in.Slot
	if slot == "" {
		slot = "original"
	}
	if slot != "art" && slot != "original" {
		return nil, bad("Choose a track or cover image")
	}
	if len(in.Name) > 512 || strings.TrimSpace(in.Name) == "" || in.Size > 1024<<20 || slot == "art" && in.Size > 4<<20 {
		return nil, bad("Supply a track up to 1 GiB or cover up to 4 MiB")
	}
	var x appItem
	var err error
	if slot == "original" {
		x, err = a.save(appItem{Kind: "upload", Audience: "private"}, musicTags{Title: in.Name})
	} else {
		x, err = a.get(in.ID, true)
		if err == nil && (!x.Owned || !slices.Contains([]string{"track", "playlist", "episode"}, x.Kind)) {
			return nil, forbidden
		}
	}
	if err != nil {
		return nil, err
	}
	f, err := a.beginFile(x.ID, slot, in.Fingerprint+"/"+in.ID, in.Size)
	if err != nil {
		return nil, err
	}
	if f.item != x.ID {
		if slot != "original" {
			return nil, forbidden
		}
		if err = a.erase(x.ID, x.Version); err != nil {
			return nil, err
		}
	}
	return fields{"id": f.ID, "item": f.item, "received": f.Received, "chunkBytes": appChunk}, nil
}
func musicFinish(a appRequest, in musicInput) (any, error) {
	f, err := a.file(in.ID)
	if err != nil {
		return nil, err
	}
	x, err := a.get(f.item, true)
	if err != nil {
		return nil, err
	}
	if f.Checksum != "" {
		return fields{"id": x.ID, "checksum": f.Checksum}, nil
	}
	header, checksum, err := a.inspectFile(f, 8<<20)
	if err != nil {
		return nil, err
	}
	if in.Checksum != "" && checksum != in.Checksum {
		return nil, bad("Original checksum mismatch")
	}
	if f.Slot == "art" {
		if err = a.publishFile(f, musicImage(header), checksum); err != nil {
			return nil, err
		}
		return fields{"id": x.ID, "checksum": checksum}, nil
	}
	if f.Slot != "original" || x.Kind != "upload" {
		return nil, forbidden
	}
	if !in.Confirm {
		var id string
		err = a.tx.QueryRowContext(a.ctx, "SELECT item FROM lifeos_file WHERE owner=$1 AND app='music' AND slot='original' AND checksum=$2 LIMIT 1", a.ID, checksum).Scan(&id)
		if err == nil {
			return fields{"id": x.ID, "duplicate": id, "checksum": checksum}, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}
	tags, mime := inspectAudio(header, f.Size)
	if mime == "" {
		return nil, problem{415, "Choose MP3, FLAC, WAV, Ogg, M4A or AAC audio"}
	}
	var provided musicTags
	if err = json.Unmarshal(x.Data, &provided); err != nil {
		return nil, err
	}
	if tags.Title == "" {
		tags.Title = provided.Title
	}
	if !tags.valid() {
		return nil, bad("Check this recording’s title or tags")
	}
	if err = a.publishFile(f, mime, checksum); err != nil {
		return nil, err
	}
	if _, err = a.tx.ExecContext(a.ctx, "UPDATE lifeos_item SET kind='track' WHERE app='music' AND id=$1", x.ID); err != nil {
		return nil, err
	}
	x.Kind = "track"
	if _, err = a.save(x, tags); err != nil {
		return nil, err
	}
	if len(tags.cover) == 0 && !a.Restricted {
		if artist, _ := musicCandidate(tags); artist != "" {
			if e := queueMusicMatch(a, x.ID); e != nil {
				return nil, e
			}
		}
	}
	if len(tags.cover) > 0 {
		cover := tags.cover
		art, e := a.beginFile(x.ID, "art", x.ID+"/embedded", int64(len(cover)))
		if e != nil {
			var p problem
			if errors.As(e, &p) && p.code == 413 {
				return fields{"id": x.ID, "checksum": checksum, "artSkipped": true}, nil
			}
			return nil, e
		}
		for art.Received < art.Size {
			next := min(art.Size, art.Received+appChunk)
			if err = a.writeFile(art, cover[art.Received:next]); err != nil {
				return nil, err
			}
			art.Received = next
		}
		if err = a.publishFile(art, musicImage(cover), fmt.Sprintf("%x", sha256.Sum256(cover))); err != nil {
			return nil, err
		}
	}
	return fields{"id": x.ID, "checksum": checksum}, nil
}

// Supply a usable first view before paging through large podcast archives.
// The queue and manual playlists resolve to complete sets, subject to the same
// ownership checks as normal library pages. No audio bytes are transferred.
func musicStart(a appRequest, options ...musicInput) ([]appItem, string, error) {
	fetch := func(where string, args ...any) ([]appItem, error) {
		rows, err := a.tx.QueryContext(a.ctx, appItemQuery+" AND "+where, append([]any{a.App, a.ID}, args...)...)
		if err != nil {
			return nil, err
		}
		data, _, err := a.scanPage(rows, 1<<30)
		return data, err
	}
	kinds := []string{"settings", "playlist", "station", "upload"}
	if len(options) == 0 {
		kinds = append(kinds, "feed")
	}
	base, err := fetch("i.kind=ANY($3) ORDER BY i.id", kinds)
	if err != nil {
		return nil, "", err
	}
	// Read the queue under the device lock used by musicLibrary.
	q, err := a.personal("queue", deviceID(a.Session))
	if err != nil {
		return nil, "", err
	}
	var queue musicQueue
	if q.Version > 0 {
		if err = json.Unmarshal(q.Data, &queue); err != nil {
			return nil, "", err
		}
	}
	want := map[string]bool{}
	for _, id := range queue.IDs {
		want[id] = true
	}
	for _, item := range base {
		if item.Kind == "playlist" {
			var mix musicMix
			if err = json.Unmarshal(item.Data, &mix); err != nil {
				return nil, "", err
			}
			for _, id := range mix.IDs {
				want[id] = true
			}
		}
	}
	if len(options) > 0 {
		in := options[0]
		if len(in.IDs) > 20000 {
			return nil, "", bad("Too many episode IDs")
		}
		for _, id := range in.IDs {
			want[id] = true
		}
		rows, e := a.tx.QueryContext(a.ctx, `SELECT i.id FROM lifeos_item i JOIN members m ON m.id=i.owner AND m.active WHERE i.app=$1 AND (i.owner=$2 OR i.audience<>'private') AND (i.kind='track' OR (i.kind='episode' AND (
  EXISTS(SELECT 1 FROM lifeos_item p WHERE p.app=i.app AND p.owner=$2 AND p.parent=i.id AND p.kind='progress')
  OR EXISTS(SELECT 1 FROM lifeos_file f WHERE f.app=i.app AND f.item=i.id AND f.slot='original')
  OR NOT EXISTS(SELECT 1 FROM lifeos_item p WHERE p.app=i.app AND p.id=i.parent AND p.kind='feed'))))`, a.App, a.ID)
		if e != nil {
			return nil, "", e
		}
		for rows.Next() {
			var id string
			if e = rows.Scan(&id); e != nil {
				rows.Close()
				return nil, "", e
			}
			want[id] = true
		}
		rows.Close()
		if e = rows.Err(); e != nil {
			return nil, "", e
		}
	} else {
		for _, kind := range []string{"track", "episode"} {
			limit := 180
			if kind == "episode" {
				limit = 24
			}
			rows, err := a.tx.QueryContext(a.ctx, "SELECT i.id FROM lifeos_item i JOIN members m ON m.id=i.owner AND m.active WHERE i.app=$1 AND (i.owner=$2 OR i.audience<>'private') AND i.kind=$3 ORDER BY i.changed DESC,i.id LIMIT $4", a.App, a.ID, kind, limit+1)
			if err != nil {
				return nil, "", err
			}
			for rows.Next() {
				var id string
				if err = rows.Scan(&id); err != nil {
					rows.Close()
					return nil, "", err
				}
				if limit == 0 {
					break
				}
				want[id] = true
				limit--
			}
			rows.Close()
			if err = rows.Err(); err != nil {
				return nil, "", err
			}
		}
	}
	ids := make([]string, 0, len(want))
	for id := range want {
		ids = append(ids, id)
	}
	media, err := fetch("i.kind IN ('track','episode') AND i.id=ANY($3) ORDER BY i.id", ids)
	if err != nil {
		return nil, "", err
	}
	for _, v := range base {
		if v.Kind == "station" {
			ids = append(ids, v.ID)
		}
	}
	progress, err := fetch("i.kind='progress' AND i.parent=ANY($3)", ids)
	if err != nil {
		return nil, "", err
	}
	if len(options) > 0 {
		return append(append(base, media...), progress...), "", nil
	}
	var more bool
	err = a.tx.QueryRowContext(a.ctx, "SELECT EXISTS(SELECT 1 FROM lifeos_item i JOIN members m ON m.id=i.owner AND m.active WHERE i.app=$1 AND (i.owner=$2 OR i.audience<>'private') AND i.kind IN ('track','episode') AND NOT(i.id=ANY($3)))", a.App, a.ID, ids).Scan(&more)
	cursor := ""
	if more {
		cursor = "background"
	}
	return append(append(base, media...), progress...), cursor, err
}
