package service

import (
	"encoding/json"
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	"slices"
	"strings"
)

func MusicEdit(a platform.AppRequest, op string, in MusicInput) (any, error) {
	x := platform.AppItem{Kind: "playlist", Audience: "private", Owned: true}
	if in.ID != "" {
		var err error
		x, err = a.Get(in.ID, true)
		if err != nil {
			return nil, err
		}
		if x.Version != in.Version {
			return nil, platform.Problem{Code: 409, Text: "Edited on another device. Reload to see the latest version."}
		}
	} else if op != "playlist" {
		return nil, platform.Missing
	}
	if !x.Owned && !(op == "playlist" && x.Audience == "collaborative" && !a.Restricted) {
		return nil, platform.Forbidden
	}
	if op == "erase" {
		if !x.Owned || !in.Confirm || !slices.Contains([]string{"playlist", "track", "episode", "upload"}, x.Kind) {
			return nil, platform.Forbidden
		}
		if err := a.PreviousVersion(x, true); err != nil {
			return nil, err
		}
		return platform.Done, a.Erase(x.ID, x.Version)
	}
	if in.Audience == "" {
		in.Audience = x.Audience
	}
	if in.Audience != x.Audience && (!x.Owned || a.Restricted || in.Audience != "private" && !in.Confirm) {
		return nil, platform.Forbidden
	}
	if in.Audience != "private" && in.Audience != "household" && !(op == "playlist" && in.Audience == "collaborative") {
		return nil, platform.Bad("Choose a valid audience")
	}
	if op == "playlist" {
		mix := in.Mix
		if x.Kind != "playlist" || strings.TrimSpace(mix.Name) == "" || len(mix.Name) > 300 || len(mix.Match) > 150 || !slices.Contains([]string{"", "favorite", "genre", "added", "rating", "plays", "last", "blend"}, mix.Rule) {
			return nil, platform.Bad("Check the playlist name and rule")
		}
		if mix.Rule == "blend" {
			b := mix.Conditions
			if b == nil || len(b.Genre) > 100 || b.Rating < 0 || b.Rating > 5 || b.Year < 0 || b.Year > 9999 || b.Days < 0 || b.Days > 36500 {
				return nil, platform.Bad("Check the playlist filters")
			}
			b.Genre = strings.TrimSpace(b.Genre)
			if *b == (musicmodel.MusicConditions{}) {
				return nil, platform.Bad("Add at least one playlist filter")
			}
		} else {
			mix.Conditions = nil
		}
		if mix.Rule != "" && in.Audience != "private" {
			return nil, platform.Bad("Keep listening rules private. Share a fixed list of tracks instead.")
		}
		if err := musicmodel.PlaylistIDs(a, mix.IDs, in.Audience != "private"); err != nil {
			return nil, err
		}
		x.Audience = in.Audience
		return a.Save(x, mix)
	}
	if x.Kind != "track" && x.Kind != "episode" || x.Kind == "episode" && in.Audience != "private" {
		return nil, platform.Forbidden
	}
	var old musicmodel.Recording
	if err := json.Unmarshal(x.Data, &old); err != nil {
		return nil, err
	}
	m := in.Metadata
	if !m.Valid() || !musicmodel.CheckTimes(m.Transcript, 15000) || !musicmodel.CheckTimes(m.Chapters, 500) || len(m.Description) > 64000 || len(m.Summary) > 128<<10 {
		return nil, platform.Bad("Check recording details and timestamp order")
	}
	m.Lossless, m.Bitrate, m.Duration, m.Gain = old.Lossless, old.Bitrate, old.Duration, old.Gain
	m.Peak, m.AlbumGain, m.AlbumPeak = old.Peak, old.AlbumGain, old.AlbumPeak
	m.Published, m.Source, m.Edited, m.Peaks = old.Published, old.Source, true, old.Peaks
	if x.Audience != in.Audience {
		if _, err := a.Tx.ExecContext(a.Ctx, "DELETE FROM lifeos_file_ticket WHERE app='music' AND file_id IN (SELECT id FROM lifeos_file WHERE app='music' AND item=$1)", x.ID); err != nil {
			return nil, err
		}
	}
	x.Audience = in.Audience
	return a.Save(x, m)
}
