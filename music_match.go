package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Only artist and track go to the public catalogue. Never send audio, paths,
// feed URLs, account identifiers, private notes or lyrics.
func musicCandidate(t musicTags) (string, string) {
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

func queueMusicMatch(a appRequest, id string) error {
	job, e := a.personal("artcheck", id)
	if e != nil {
		return e
	}
	_, e = a.save(job, fields{})
	return e
}

type mbSong struct {
	Title    string
	Score    int
	Artists  []struct{ Name string } `json:"artist-credit"`
	Releases []struct{ ID, Title, Status, Date string }
}

var mbRelease = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")

func matchMusicRelease(t musicTags, songs []mbSong) (string, string, string) {
	artist, title := musicCandidate(t)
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

func musicCatalogRead(ctx context.Context, uri, accept string) ([]byte, error) {
	var data []byte
	err := podcastRead(ctx, podcastOrigin{URL: uri}, http.Header{"User-Agent": {"LifeOS/2.8.0"}, "Accept": {accept}}, func(r *http.Response) error {
		if r.StatusCode == 404 {
			return nil
		}
		if r.StatusCode != 200 {
			return catalogDown
		}
		b, e := io.ReadAll(io.LimitReader(r.Body, (3<<20)+1))
		if e != nil || len(b) > 3<<20 {
			return catalogDown
		}
		data = b
		return nil
	})
	return data, err
}

const pendingMusicMatch = ` FROM lifeos_item j JOIN lifeos_item i ON i.id=j.parent AND i.app='music' AND i.owner=j.owner AND i.kind='track'
 JOIN members m ON m.id=i.owner AND m.active
 LEFT JOIN lifeos_access l ON l.member=i.owner
 LEFT JOIN lifeos_app_policy p ON p.app='music' AND p.member=i.owner
 WHERE j.kind='artcheck' AND j.app='music' AND NOT coalesce(l.restricted,false) AND (m.role='owner' OR coalesce(p.enabled,true))
 AND (NOT EXISTS(SELECT FROM lifeos_app_lock k WHERE k.member=i.owner AND k.app='music')
 OR EXISTS(SELECT FROM lifeos_app_grant g JOIN sessions s ON s.digest=g.session_key AND s.member=g.member
 WHERE g.app='music' AND g.member=i.owner AND g.expires>clock_timestamp() AND s.expires>clock_timestamp()))`

func (s *server) musicMatchWorker(ctx context.Context) {
	for ctx.Err() == nil {
		wait := 2 * time.Second
		worked, err := s.musicMatchNext(ctx)
		if !worked {
			wait = time.Minute
		}
		if err != nil {
			wait = 5 * time.Minute
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}
func (s *server) musicMatchNext(parent context.Context) (bool, error) {
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	var id, job, owner string
	var quota int
	e := s.db.QueryRowContext(ctx, "SELECT i.id,j.id,i.owner,coalesce(p.quota_mb,2048)"+pendingMusicMatch+" ORDER BY j.changed LIMIT 1").Scan(&id, &job, &owner, &quota)
	if errors.Is(e, sql.ErrNoRows) {
		return false, nil
	}
	if e != nil {
		return false, e
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return true, e
	}
	a := appRequest{ctx, tx, appSession{member: member{ID: owner}, App: "music", Quota: quota}}
	x, e := a.get(id, false)
	tx.Rollback()
	if e != nil {
		return true, e
	}
	var tags recording
	if e = json.Unmarshal(x.Data, &tags); e != nil {
		return true, e
	}
	artist, title := musicCandidate(tags.musicTags)
	var image []byte
	matched := false
	if artist != "" {
		query := url.Values{"query": {fmt.Sprintf("recording:\"%s\" AND artist:\"%s\"", title, artist)}, "fmt": {"json"}, "limit": {"5"}}
		b, err := musicCatalogRead(ctx, "https://musicbrainz.org/ws/2/recording/?"+query.Encode(), "application/json")
		if err != nil {
			return true, err
		}
		var list struct{ Recordings []mbSong }
		if len(b) > 0 {
			if e = json.Unmarshal(b, &list); e != nil {
				return true, e
			}
		}
		release, album, date := matchMusicRelease(tags.musicTags, list.Recordings)
		if release != "" {
			matched = true
			if !tags.Edited {
				if tags.Artist == "" {
					tags.Artist = artist
					tags.Title = title
				}
				if tags.Album == "" {
					tags.Album = album
				}
				if tags.Date == "" {
					tags.Date = date
				}
			}
			raw, err := musicCatalogRead(ctx, "https://coverartarchive.org/release/"+release+"/front-500", "image/*")
			if err == nil && len(raw) > 0 {
				image, _ = catalogPhoto(raw)
			}
		}
	}
	tx, e = s.db.BeginTx(ctx, nil)
	if e != nil {
		return true, e
	}
	defer tx.Rollback()
	a.tx = tx
	var eligible bool
	if e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1"+pendingMusicMatch+" AND j.id=$1 AND i.revision=$2)", job, x.Version).Scan(&eligible); e != nil {
		return true, e
	}
	if eligible && matched && tags.valid() {
		current, err := a.get(id, true)
		if err != nil {
			return true, err
		}
		if current.Version != x.Version {
			return true, nil
		}
		if !tags.Edited {
			if _, e = a.save(current, tags); e != nil {
				return true, e
			}
		}
		var exists bool
		if e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM lifeos_file WHERE app='music' AND item=$1 AND slot='art')", id).Scan(&exists); e != nil {
			return true, e
		}
		if !exists && len(image) > 0 {
			art, err := a.beginFile(id, "art", id+"/catalog", int64(len(image)))
			if err == nil {
				for art.Received < art.Size {
					next := min(art.Received+appChunk, art.Size)
					if err = a.writeFile(art, image[art.Received:next]); err != nil {
						return true, err
					}
					art.Received = next
				}
				if err = a.publishFile(art, musicImage(image), fmt.Sprintf("%x", sha256.Sum256(image))); err != nil {
					return true, err
				}
			} else {
				var p problem
				if !errors.As(err, &p) || p.code != 413 {
					return true, err
				}
			}
		}
	}
	if _, e = tx.ExecContext(ctx, "DELETE FROM lifeos_item WHERE app='music' AND owner=$1 AND kind='artcheck' AND id=$2", owner, job); e != nil {
		return true, e
	}
	return true, tx.Commit()
}
