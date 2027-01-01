package main

import (
	"encoding/json"
	"slices"
	"strings"
)

func checkTimes(notes []musicNote, max int) bool {
	if len(notes) > max {
		return false
	}
	previous := -1.0
	for _, n := range notes {
		if n.At < 0 || n.At < previous || n.At > 864000 || strings.TrimSpace(n.Text) == "" || len(n.Text) > 8000 {
			return false
		}
		previous = n.At
	}
	return true
}
func playlistIDs(a appRequest, ids []string, shared bool) error {
	if len(ids) > 5000 {
		return bad("Choose up to 5,000 recordings")
	}
	var valid bool
	if err := a.tx.QueryRowContext(a.ctx, `SELECT NOT EXISTS(
  SELECT FROM unnest($2::text[]) AS t(id)
  WHERE NOT EXISTS(SELECT FROM lifeos_item i JOIN members m ON m.id=i.owner AND m.active
    WHERE i.app='music' AND i.kind IN ('track','episode') AND i.id=t.id
    AND ((NOT $3 AND i.owner=$1) OR i.audience='household')))`, a.ID, ids, shared).Scan(&valid); err != nil {
		return err
	}
	if !valid {
		return bad("One or more tracks are unavailable for this playlist.")
	}
	return nil
}
func musicEdit(a appRequest, op string, in musicInput) (any, error) {
	x := appItem{Kind: "playlist", Audience: "private", Owned: true}
	if in.ID != "" {
		var err error
		x, err = a.get(in.ID, true)
		if err != nil {
			return nil, err
		}
		if x.Version != in.Version {
			return nil, problem{409, "Edited on another device. Reload to see the latest version."}
		}
	} else if op != "playlist" {
		return nil, missing
	}
	if !x.Owned && !(op == "playlist" && x.Audience == "collaborative" && !a.Restricted) {
		return nil, forbidden
	}
	if op == "erase" {
		if !x.Owned || !in.Confirm || !slices.Contains([]string{"playlist", "track", "episode", "upload"}, x.Kind) {
			return nil, forbidden
		}
		if err := a.previousVersion(x, true); err != nil {
			return nil, err
		}
		return done, a.erase(x.ID, x.Version)
	}
	if in.Audience == "" {
		in.Audience = x.Audience
	}
	if in.Audience != x.Audience && (!x.Owned || a.Restricted || in.Audience != "private" && !in.Confirm) {
		return nil, forbidden
	}
	if in.Audience != "private" && in.Audience != "household" && !(op == "playlist" && in.Audience == "collaborative") {
		return nil, bad("Choose a valid audience")
	}
	if op == "playlist" {
		mix := in.Mix
		if x.Kind != "playlist" || strings.TrimSpace(mix.Name) == "" || len(mix.Name) > 300 || len(mix.Match) > 150 || !slices.Contains([]string{"", "favorite", "genre", "added", "rating", "plays", "last", "blend"}, mix.Rule) {
			return nil, bad("Check the playlist name and rule")
		}
		if mix.Rule == "blend" {
			b := mix.Conditions
			if b == nil || len(b.Genre) > 100 || b.Rating < 0 || b.Rating > 5 || b.Year < 0 || b.Year > 9999 || b.Days < 0 || b.Days > 36500 {
				return nil, bad("Check the playlist filters")
			}
			b.Genre = strings.TrimSpace(b.Genre)
			if *b == (musicConditions{}) {
				return nil, bad("Add at least one playlist filter")
			}
		} else {
			mix.Conditions = nil
		}
		if mix.Rule != "" && in.Audience != "private" {
			return nil, bad("Keep listening rules private. Share a fixed list of tracks instead.")
		}
		if err := playlistIDs(a, mix.IDs, in.Audience != "private"); err != nil {
			return nil, err
		}
		x.Audience = in.Audience
		return a.save(x, mix)
	}
	if x.Kind != "track" && x.Kind != "episode" || x.Kind == "episode" && in.Audience != "private" {
		return nil, forbidden
	}
	var old recording
	if err := json.Unmarshal(x.Data, &old); err != nil {
		return nil, err
	}
	m := in.Metadata
	if !m.valid() || !checkTimes(m.Transcript, 15000) || !checkTimes(m.Chapters, 500) || len(m.Description) > 64000 || len(m.Summary) > 128<<10 {
		return nil, bad("Check recording details and timestamp order")
	}
	m.Lossless, m.Bitrate, m.Duration, m.Gain = old.Lossless, old.Bitrate, old.Duration, old.Gain
	m.Peak, m.AlbumGain, m.AlbumPeak = old.Peak, old.AlbumGain, old.AlbumPeak
	m.Published, m.Source, m.Edited, m.Peaks = old.Published, old.Source, true, old.Peaks
	if x.Audience != in.Audience {
		if _, err := a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_file_ticket WHERE app='music' AND file_id IN (SELECT id FROM lifeos_file WHERE app='music' AND item=$1)", x.ID); err != nil {
			return nil, err
		}
	}
	x.Audience = in.Audience
	return a.save(x, m)
}
