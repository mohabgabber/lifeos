package music

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"lifeos/backend/cinema"
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	musicservice "lifeos/backend/music/service"
	"net/url"
	"time"
)

func MusicMatchWorker(s *platform.Server, ctx context.Context) {
	for ctx.Err() == nil {
		wait := 2 * time.Second
		worked, err := MusicMatchNext(s, ctx)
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

func MusicMatchNext(s *platform.Server, parent context.Context) (bool, error) {
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	var id, job, owner string
	var quota int
	e := s.Db.QueryRowContext(ctx, "SELECT i.id,j.id,i.owner,coalesce(p.quota_mb,2048)"+musicmodel.PendingMusicMatch+" ORDER BY j.changed LIMIT 1").Scan(&id, &job, &owner, &quota)
	if errors.Is(e, sql.ErrNoRows) {
		return false, nil
	}
	if e != nil {
		return false, e
	}
	tx, e := s.Db.BeginTx(ctx, nil)
	if e != nil {
		return true, e
	}
	a := platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: platform.AppSession{Member: platform.Member{ID: owner}, App: "music", Quota: quota}}
	x, e := a.Get(id, false)
	tx.Rollback()
	if e != nil {
		return true, e
	}
	var tags musicmodel.Recording
	if e = json.Unmarshal(x.Data, &tags); e != nil {
		return true, e
	}
	artist, title := musicmodel.MusicCandidate(tags.MusicTags)
	var image []byte
	matched := false
	if artist != "" {
		query := url.Values{"query": {fmt.Sprintf("recording:\"%s\" AND artist:\"%s\"", title, artist)}, "fmt": {"json"}, "limit": {"5"}}
		b, err := musicservice.MusicCatalogRead(ctx, "https://musicbrainz.org/ws/2/recording/?"+query.Encode(), "application/json")
		if err != nil {
			return true, err
		}
		var list struct{ Recordings []musicmodel.MbSong }
		if len(b) > 0 {
			if e = json.Unmarshal(b, &list); e != nil {
				return true, e
			}
		}
		release, album, date := musicmodel.MatchMusicRelease(tags.MusicTags, list.Recordings)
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
			raw, err := musicservice.MusicCatalogRead(ctx, "https://coverartarchive.org/release/"+release+"/front-500", "image/*")
			if err == nil && len(raw) > 0 {
				image, _ = cinema.CatalogPhoto(raw)
			}
		}
	}
	tx, e = s.Db.BeginTx(ctx, nil)
	if e != nil {
		return true, e
	}
	defer tx.Rollback()
	a.Tx = tx
	var eligible bool
	if e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1"+musicmodel.PendingMusicMatch+" AND j.id=$1 AND i.revision=$2)", job, x.Version).Scan(&eligible); e != nil {
		return true, e
	}
	if eligible && matched && tags.Valid() {
		current, err := a.Get(id, true)
		if err != nil {
			return true, err
		}
		if current.Version != x.Version {
			return true, nil
		}
		if !tags.Edited {
			if _, e = a.Save(current, tags); e != nil {
				return true, e
			}
		}
		var exists bool
		if e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM lifeos_file WHERE app='music' AND item=$1 AND slot='art')", id).Scan(&exists); e != nil {
			return true, e
		}
		if !exists && len(image) > 0 {
			art, err := a.BeginFile(id, "art", id+"/catalog", int64(len(image)))
			if err == nil {
				for art.Received < art.Size {
					next := min(art.Received+platform.AppChunk, art.Size)
					if err = a.WriteFile(art, image[art.Received:next]); err != nil {
						return true, err
					}
					art.Received = next
				}
				if err = a.PublishFile(art, musicmodel.MusicImage(image), fmt.Sprintf("%x", sha256.Sum256(image))); err != nil {
					return true, err
				}
			} else {
				var p platform.Problem
				if !errors.As(err, &p) || p.Code != 413 {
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
