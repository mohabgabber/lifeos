package service

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"lifeos/backend/internal/platform"
	mediamodel "lifeos/backend/media/model"
	musicmodel "lifeos/backend/music/model"
	"net/http"
	"slices"
	"strings"
)

type MusicInput struct {
	Connect     *musicmodel.ConnectInput `json:"connect"`
	Catalog     bool                     `json:"catalog"`
	Known       map[string]int           `json:"known"`
	Relay       bool                     `json:"relay"`
	Offer       string                   `json:"offer"`
	IDs         []string                 `json:"ids"`
	Radio       musicmodel.RadioRequest  `json:"radio"`
	YouTube     mediamodel.YoutubeInput  `json:"youtube"`
	ID          string                   `json:"id"`
	Slot        string                   `json:"slot"`
	Version     int                      `json:"version"`
	Confirm     bool                     `json:"confirm"`
	Audience    string                   `json:"audience"`
	Name        string                   `json:"name"`
	Size        int64                    `json:"size"`
	Fingerprint string                   `json:"fingerprint"`
	Checksum    string                   `json:"checksum"`
	Metadata    musicmodel.Recording     `json:"metadata"`
	Progress    musicmodel.MusicPosition `json:"progress"`
	Queue       musicmodel.MusicQueue    `json:"queue"`
	Mix         musicmodel.MusicMix      `json:"mix"`
	Options     musicmodel.MusicOptions  `json:"options"`
	Cursor      string                   `json:"cursor"`
	Quick       bool                     `json:"quick"`
	Device      string                   `json:"device"`
	Event       string                   `json:"event"`
	Seconds     float64                  `json:"seconds"`
	Year        int                      `json:"year"`
	Offline     bool                     `json:"offline"`
	Feed        musicmodel.PodcastConfig `json:"feed"`
	XML         string                   `json:"xml"`
}

func MusicAPI(a platform.AppRequest, action string, r *http.Request) (any, error) {
	if action == "room" {
		return mediamodel.MusicRoom(a, r)
	}
	if action == "chunk" {
		return a.Chunk(r)
	}
	var in MusicInput
	if err := platform.Decode(r, &in); err != nil {
		return nil, err
	}
	switch action {
	case "waveform":
		return musicmodel.MusicWave(a, in.ID)
	case "remote", "receive":
		return musicRelay(a, action, in)
	case "flow":
		return mixFlow(a, in)
	case "resume-queue":
		return musicmodel.ResumeQueue(a, in.ID)
	case "identify":
		if a.Restricted || len(in.IDs) > 100 {
			return nil, platform.Forbidden
		}
		for _, id := range in.IDs {
			x, e := a.Get(id, false)
			if e != nil || !x.Owned || x.Kind != "track" {
				return nil, platform.Forbidden
			}
			if e = musicmodel.QueueMusicMatch(a, id); e != nil {
				return nil, e
			}
		}
		return platform.Done, nil
	case "radio":
		return RadioAPI(a, in.Radio)
	case "youtube":
		return mediamodel.ManageYoutube(a, in.YouTube)
	case "episodes":
		return EpisodePage(a, in)
	case "shows", "follow":
		if action == "follow" {
			x, err := a.Get(in.ID, false)
			if err != nil || x.Kind != "feed" || a.Restricted {
				return nil, platform.Forbidden
			}
			link, err := a.Personal("following", x.ID)
			if err != nil {
				return nil, err
			}
			if in.Confirm && link.Version == 0 {
				_, err = a.Save(link, true)
			}
			if !in.Confirm && link.Version > 0 {
				err = a.Erase(link.ID, link.Version)
			}
			if err != nil {
				return nil, err
			}
		}
		return MusicShows(a, in)
	case "library":
		return MusicLibrary(a, in)
	case "begin":
		return MusicBegin(a, in)
	case "finish":
		return MusicFinish(a, in)
	case "cancel":
		f, e := a.File(in.ID)
		if e != nil {
			return nil, e
		}
		if f.Checksum != "" || !in.Confirm {
			return nil, platform.Bad("Confirm cancellation of an unfinished upload")
		}
		if f.Slot == "original" {
			x, e := a.Get(f.Item, true)
			if e != nil {
				return nil, e
			}
			if x.Kind == "upload" {
				return platform.Done, a.Erase(x.ID, x.Version)
			}
		}
		_, e = a.Tx.ExecContext(a.Ctx, "DELETE FROM lifeos_file WHERE app='music' AND id=$1 AND owner=$2", in.ID, a.ID)
		return platform.Done, e
	case "edit", "erase", "playlist":
		return MusicEdit(a, action, in)
	case "stream":
		if in.Slot == "" {
			in.Slot = "original"
		}
		if in.Slot != "original" && in.Slot != "art" && !slices.Contains(musicmodel.MusicProfiles, in.Slot) {
			return nil, platform.Bad("Choose a supported playback quality")
		}
		ticket, err := a.Ticket(in.ID, in.Slot, in.Offline)
		if !in.Offline && !a.Restricted && errors.Is(err, sql.ErrNoRows) {
			return musicmodel.PodcastTicket(a, in.ID, in.Slot)
		}
		if err == nil && in.Offline {
			var checksum string
			if err = a.Tx.QueryRowContext(a.Ctx, "SELECT checksum FROM lifeos_file WHERE app='music' AND id=$1 AND item=$2", ticket["file"], in.ID).Scan(&checksum); err != nil {
				return nil, err
			}
			if key, ok := ticket["key"].(string); ok && len(checksum) == 64 {
				ticket["verification"] = platform.Digest("offline-file/" + key + "/" + strings.ToLower(checksum))
			}
		}
		return ticket, err
	case "progress", "queue", "devices", "claim", "handoff", "stop", "history", "clear", "settings":
		return musicListen(a, action, in)
	case "render":
		return musicConvert(a, in)
	default:
		return MusicPodcasts(a, action, in)
	}
}

func MusicLibrary(a platform.AppRequest, in MusicInput) (any, error) {
	if in.Event == "resolve" {
		if len(in.IDs) > 5000 {
			return nil, platform.Bad("Choose up to 5,000 recordings")
		}
		rs, err := a.Tx.QueryContext(a.Ctx, platform.AppItemQuery+" AND i.id=ANY($3) AND (i.kind IN ('track','episode') OR (i.owner=$2 AND i.kind='station' AND NOT $4))", a.App, a.ID, in.IDs, a.Restricted)
		if err != nil {
			return nil, err
		}
		items, _, err := a.ScanPage(rs, 5000)
		return platform.Fields{"items": slices.DeleteFunc(items, musicmodel.UnavailableStation)}, err
	}

	size := 100
	if in.Cursor != "" {
		size = 400
	}
	var list []platform.AppItem
	var cursor string
	var err error
	if in.Catalog {
		list, cursor, err = MusicStart(a, in)
	} else if in.Quick && in.Cursor == "" {
		list, cursor, err = MusicStart(a)
	} else {
		list, cursor, err = a.ItemPage([]string{"track", "upload", "progress", "playlist", "episode", "feed", "settings", "station"}, in.Cursor, size)
	}
	if err != nil {
		return nil, err
	}
	list = slices.DeleteFunc(list, musicmodel.UnavailableStation)
	if in.Cursor != "" {
		return platform.Fields{"items": list, "nextCursor": cursor}, nil
	}
	used, e := a.Usage()
	if e != nil {
		return nil, e
	}
	result := platform.Fields{"items": list, "nextCursor": cursor, "used": used, "quotaMB": a.Quota, "encoder": musicmodel.AudioEncoderAvailable()}
	if in.Quick && cursor == "background" {
		result["partial"] = true
		result["nextCursor"] = ""
	}
	states := map[string]string{}
	feeds, err := a.Tx.QueryContext(a.Ctx, "SELECT d.item,d.state FROM lifeos_podcast_due d JOIN lifeos_item i ON i.app='music' AND i.id=d.item WHERE i.owner=$1 AND d.state<>'complete'", a.ID)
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
		shows, e := MusicShows(a, in)
		if e != nil {
			return nil, e
		}
		result["shows"] = shows
	}
	q, e := a.Personal("queue", platform.DeviceID(a.Session))
	if e != nil {
		return nil, e
	}
	if q.Version > 0 {
		result["queue"] = q.Data
	}
	jobs, e := a.Tx.QueryContext(a.Ctx, `SELECT j.item,j.profile,j.status FROM music_conversions j JOIN lifeos_item i ON i.app='music' AND i.id=j.item WHERE i.owner=$1`, a.ID)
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

func MusicBegin(a platform.AppRequest, in MusicInput) (any, error) {
	slot := in.Slot
	if slot == "" {
		slot = "original"
	}
	if slot != "art" && slot != "original" {
		return nil, platform.Bad("Choose a track or cover image")
	}
	if len(in.Name) > 512 || strings.TrimSpace(in.Name) == "" || in.Size > 1024<<20 || slot == "art" && in.Size > 4<<20 {
		return nil, platform.Bad("Supply a track up to 1 GiB or cover up to 4 MiB")
	}
	var x platform.AppItem
	var err error
	if slot == "original" {
		x, err = a.Save(platform.AppItem{Kind: "upload", Audience: "private"}, musicmodel.MusicTags{Title: in.Name})
	} else {
		x, err = a.Get(in.ID, true)
		if err == nil && (!x.Owned || !slices.Contains([]string{"track", "playlist", "episode"}, x.Kind)) {
			return nil, platform.Forbidden
		}
	}
	if err != nil {
		return nil, err
	}
	f, err := a.BeginFile(x.ID, slot, in.Fingerprint+"/"+in.ID, in.Size)
	if err != nil {
		return nil, err
	}
	if f.Item != x.ID {
		if slot != "original" {
			return nil, platform.Forbidden
		}
		if err = a.Erase(x.ID, x.Version); err != nil {
			return nil, err
		}
	}
	return platform.Fields{"id": f.ID, "item": f.Item, "received": f.Received, "chunkBytes": platform.AppChunk}, nil
}

func MusicFinish(a platform.AppRequest, in MusicInput) (any, error) {
	f, err := a.File(in.ID)
	if err != nil {
		return nil, err
	}
	x, err := a.Get(f.Item, true)
	if err != nil {
		return nil, err
	}
	if f.Checksum != "" {
		return platform.Fields{"id": x.ID, "checksum": f.Checksum}, nil
	}
	header, checksum, err := a.InspectFile(f, 8<<20)
	if err != nil {
		return nil, err
	}
	if in.Checksum != "" && checksum != in.Checksum {
		return nil, platform.Bad("Original checksum mismatch")
	}
	if f.Slot == "art" {
		if err = a.PublishFile(f, musicmodel.MusicImage(header), checksum); err != nil {
			return nil, err
		}
		return platform.Fields{"id": x.ID, "checksum": checksum}, nil
	}
	if f.Slot != "original" || x.Kind != "upload" {
		return nil, platform.Forbidden
	}
	if !in.Confirm {
		var id string
		err = a.Tx.QueryRowContext(a.Ctx, "SELECT item FROM lifeos_file WHERE owner=$1 AND app='music' AND slot='original' AND checksum=$2 LIMIT 1", a.ID, checksum).Scan(&id)
		if err == nil {
			return platform.Fields{"id": x.ID, "duplicate": id, "checksum": checksum}, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}
	tags, mime := musicmodel.InspectAudio(header, f.Size)
	if mime == "" {
		return nil, platform.Problem{Code: 415, Text: "Choose MP3, FLAC, WAV, Ogg, M4A or AAC audio"}
	}
	var provided musicmodel.MusicTags
	if err = json.Unmarshal(x.Data, &provided); err != nil {
		return nil, err
	}
	if tags.Title == "" {
		tags.Title = provided.Title
	}
	if !tags.Valid() {
		return nil, platform.Bad("Check this recording’s title or tags")
	}
	if err = a.PublishFile(f, mime, checksum); err != nil {
		return nil, err
	}
	if _, err = a.Tx.ExecContext(a.Ctx, "UPDATE lifeos_item SET kind='track' WHERE app='music' AND id=$1", x.ID); err != nil {
		return nil, err
	}
	x.Kind = "track"
	if _, err = a.Save(x, tags); err != nil {
		return nil, err
	}
	if len(tags.Cover) == 0 && !a.Restricted {
		if artist, _ := musicmodel.MusicCandidate(tags); artist != "" {
			if e := musicmodel.QueueMusicMatch(a, x.ID); e != nil {
				return nil, e
			}
		}
	}
	if len(tags.Cover) > 0 {
		cover := tags.Cover
		art, e := a.BeginFile(x.ID, "art", x.ID+"/embedded", int64(len(cover)))
		if e != nil {
			var p platform.Problem
			if errors.As(e, &p) && p.Code == 413 {
				return platform.Fields{"id": x.ID, "checksum": checksum, "artSkipped": true}, nil
			}
			return nil, e
		}
		for art.Received < art.Size {
			next := min(art.Size, art.Received+platform.AppChunk)
			if err = a.WriteFile(art, cover[art.Received:next]); err != nil {
				return nil, err
			}
			art.Received = next
		}
		if err = a.PublishFile(art, musicmodel.MusicImage(cover), fmt.Sprintf("%x", sha256.Sum256(cover))); err != nil {
			return nil, err
		}
	}
	return platform.Fields{"id": x.ID, "checksum": checksum}, nil
}

// Supply a usable first view before paging through large podcast archives.
// The queue and manual playlists resolve to complete sets, subject to the same
// ownership checks as normal library pages. No audio bytes are transferred.
func MusicStart(a platform.AppRequest, options ...MusicInput) ([]platform.AppItem, string, error) {
	fetch := func(where string, args ...any) ([]platform.AppItem, error) {
		rows, err := a.Tx.QueryContext(a.Ctx, platform.AppItemQuery+" AND "+where, append([]any{a.App, a.ID}, args...)...)
		if err != nil {
			return nil, err
		}
		data, _, err := a.ScanPage(rows, 1<<30)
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
	q, err := a.Personal("queue", platform.DeviceID(a.Session))
	if err != nil {
		return nil, "", err
	}
	var queue musicmodel.MusicQueue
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
			var mix musicmodel.MusicMix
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
			return nil, "", platform.Bad("Too many episode IDs")
		}
		for _, id := range in.IDs {
			want[id] = true
		}
		rows, e := a.Tx.QueryContext(a.Ctx, `SELECT i.id FROM lifeos_item i JOIN members m ON m.id=i.owner AND m.active WHERE i.app=$1 AND (i.owner=$2 OR i.audience<>'private') AND (i.kind='track' OR (i.kind='episode' AND (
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
			rows, err := a.Tx.QueryContext(a.Ctx, "SELECT i.id FROM lifeos_item i JOIN members m ON m.id=i.owner AND m.active WHERE i.app=$1 AND (i.owner=$2 OR i.audience<>'private') AND i.kind=$3 ORDER BY i.changed DESC,i.id LIMIT $4", a.App, a.ID, kind, limit+1)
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
	err = a.Tx.QueryRowContext(a.Ctx, "SELECT EXISTS(SELECT 1 FROM lifeos_item i JOIN members m ON m.id=i.owner AND m.active WHERE i.app=$1 AND (i.owner=$2 OR i.audience<>'private') AND i.kind IN ('track','episode') AND NOT(i.id=ANY($3)))", a.App, a.ID, ids).Scan(&more)
	cursor := ""
	if more {
		cursor = "background"
	}
	return append(append(base, media...), progress...), cursor, err
}
