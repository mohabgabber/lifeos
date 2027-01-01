package model

import (
	"lifeos/backend/internal/platform"
	"path/filepath"
	"regexp"
	"strings"
)

// Only artist and track go to the public catalogue. Never send audio, paths,
// feed URLs, account identifiers, private notes or lyrics.
func MusicCandidate(t MusicTags) (string, string) {
	title := strings.TrimSpace(t.Title)
	if ext := filepath.Ext(title); ext != "" && strings.Contains(" .flac .wav .m4a .aac .mp3 .ogg .opus ", " "+strings.ToLower(ext)+" ") {
		title = strings.TrimSuffix(title, ext)
	}
	artist := strings.TrimSpace(t.Artist)
	if a, b, ok := strings.Cut(title, " - "); ok && (artist == "" || strings.EqualFold(artist, a)) {
		artist, title = strings.TrimSpace(a), strings.TrimSpace(b)
	}
	if artist == "" || title == "" || len(artist) > 128 || len(title) > 192 || strings.ContainsAny(artist+title, "@/\\\r\n\t\"") || strings.EqualFold(artist, "unknown artist") {
		return "", ""
	}
	return artist, title
}

func QueueMusicMatch(a platform.AppRequest, id string) error {
	job, e := a.Personal("artcheck", id)
	if e != nil {
		return e
	}
	_, e = a.Save(job, platform.Fields{})
	return e
}

type MbSong struct {
	Title    string
	Score    int
	Artists  []struct{ Name string } `json:"artist-credit"`
	Releases []struct{ ID, Title, Status, Date string }
}

var mbRelease = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")

func MatchMusicRelease(t MusicTags, songs []MbSong) (string, string, string) {
	artist, title := MusicCandidate(t)
	for _, song := range songs {
		if artist == "" || song.Score < 95 || !strings.EqualFold(song.Title, title) || len(song.Artists) != 1 || !strings.EqualFold(song.Artists[0].Name, artist) {
			continue
		}
		for _, r := range song.Releases {
			if r.Status == "Official" && mbRelease.MatchString(r.ID) && r.Title != "" && (t.Album == "" || strings.EqualFold(r.Title, t.Album)) {
				return r.ID, r.Title, r.Date
			}
		}
	}
	return "", "", ""
}

const PendingMusicMatch = ` FROM lifeos_item j JOIN lifeos_item i ON i.id=j.parent AND i.app='music' AND i.owner=j.owner AND i.kind='track'
 JOIN members m ON m.id=i.owner AND m.active
 LEFT JOIN lifeos_access l ON l.member=i.owner
 LEFT JOIN lifeos_app_policy p ON p.app='music' AND p.member=i.owner
 WHERE j.kind='artcheck' AND j.app='music' AND NOT coalesce(l.restricted,false) AND (m.role='owner' OR coalesce(p.enabled,true))
 AND (NOT EXISTS(SELECT FROM lifeos_app_lock k WHERE k.member=i.owner AND k.app='music')
 OR EXISTS(SELECT FROM lifeos_app_grant g JOIN sessions s ON s.digest=g.session_key AND s.member=g.member
 WHERE g.app='music' AND g.member=i.owner AND g.expires>clock_timestamp() AND s.expires>clock_timestamp()))`
