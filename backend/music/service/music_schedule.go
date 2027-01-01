package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	"net/http"
	"time"
)

func readPodcastFeed(ctx context.Context, origin *musicmodel.PodcastOrigin, accept func(musicmodel.PodcastRSS) error) error {
	return PodcastRead(ctx, *origin, nil, func(res *http.Response) error {
		if res.StatusCode == http.StatusNotModified {
			return nil
		}
		if err := musicmodel.DecodePodcast(res.Body, accept); err != nil {
			return err
		}
		origin.ETag = res.Header.Get("ETag")
		origin.LastModified = res.Header.Get("Last-Modified")
		return nil
	})
}

func PodcastWorker(s *platform.Server, ctx context.Context) {
	go episodeWorker(s, ctx)
	for ctx.Err() == nil {
		local, cancel := context.WithTimeout(ctx, 15*time.Minute)
		claimed, _ := PollPodcast(s, local, time.Now().UTC(), nil)
		cancel()
		wait := 10 * time.Second
		if claimed {
			wait = time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// Claim one due job. The reserved deadline also bounds retries after an
// interruption. Release all database locks before contacting the publisher.
func PollPodcast(s *platform.Server, ctx context.Context, now time.Time, read func(context.Context, *musicmodel.PodcastOrigin) (musicmodel.PodcastRSS, error)) (bool, error) {
	tx, err := s.Db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var owner, id string
	err = tx.QueryRowContext(ctx, "SELECT i.owner,i.id"+musicmodel.PodcastEligible+" AND d.due<=$1 ORDER BY d.due LIMIT 1 FOR UPDATE OF i,d SKIP LOCKED", now).Scan(&owner, &id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	a := platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: platform.AppSession{Member: platform.Member{ID: owner}, App: "music"}}
	item, err := a.Get(id, false)
	if err != nil {
		return false, err
	}
	var cfg musicmodel.PodcastConfig
	if err = json.Unmarshal(item.Data, &cfg); err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE lifeos_podcast_due SET due=$2,state='running' WHERE item=$1", id, now.Add(time.Hour)); err != nil {
		return false, err
	}
	link, origin, err := musicmodel.PodcastAddress(a, id)
	if err != nil {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	if cfg.Checked != "" && cfg.Creator == "" && !cfg.Artwork && !cfg.Metadata {
		origin.ETag = ""
		origin.LastModified = ""
	}
	if link.Version == 0 {
		return true, platform.Missing
	}

	added := 0
	cfg.Background = true
	cfg.Wifi = false
	cfg.RemovePlayed = false
	cfg.Keep = 0
	// A batch commits only if both the subscription and its grants are still
	// current. Duplicates are keyed by episode identity across batches/retries.
	applyBatch := func(feed musicmodel.PodcastRSS, final bool) error {
		apply, err := s.Db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer apply.Rollback()
		a.Tx = apply
		var valid bool
		err = apply.QueryRowContext(ctx, "SELECT true"+musicmodel.PodcastEligible+" AND i.id=$1 AND i.owner=$2 AND i.revision=$3 FOR UPDATE OF i,d", id, owner, item.Version).Scan(&valid)
		if err != nil {
			return err
		}
		if cfg.Title == "" {
			cfg.Title = musicmodel.PodcastText(feed.Channel.Title+feed.Title, 512)
		}
		if !final {
			if feed.Creator != "" {
				cfg.Creator = feed.Creator
			}
			if feed.Artwork != "" {
				if cfg.ArtStamp == "" || origin.Artwork != feed.Artwork {
					cfg.ArtStamp = platform.RandomID()
				}
				origin.Artwork = feed.Artwork
				cfg.Artwork = true
			}
			out, err := musicmodel.StoreEpisodes(a, item, cfg, feed)
			if err != nil {
				return err
			}
			added += out.(platform.Fields)["new"].(int)
		} else {
			cfg.Metadata = true
			cfg.Checked = now.Format(time.RFC3339)
			if _, err = a.Save(link, origin); err != nil {
				return err
			}
			if _, err = a.Save(item, cfg); err != nil {
				return err
			}
			if _, err = apply.ExecContext(ctx, "UPDATE lifeos_podcast_due SET state='complete' WHERE item=$1", item.ID); err != nil {
				return err
			}
			if added > 0 && !cfg.Quiet(now.In(s.Zone)) {
				_, err = apply.ExecContext(ctx, `INSERT INTO lifeos_notice(member,app,event,subject)
    SELECT p.owner,'music','podcast-release',$2 FROM lifeos_item p JOIN lifeos_item f ON f.app=p.app AND f.id=p.parent
    WHERE p.app='music' AND p.kind='following' AND p.parent=$1 AND (p.owner=f.owner OR f.audience<>'private') ON CONFLICT DO NOTHING`, item.ID, platform.Digest(now.UTC().Truncate(time.Hour).Format(time.RFC3339)))
				if err != nil {
					return err
				}
			}
		}
		return apply.Commit()
	}
	if read == nil {
		err = readPodcastFeed(ctx, &origin, func(batch musicmodel.PodcastRSS) error { return applyBatch(batch, false) })
	} else {
		var feed musicmodel.PodcastRSS
		feed, err = read(ctx, &origin)
		if err == nil {
			err = applyBatch(feed, false)
		}
	}
	if err == nil {
		err = applyBatch(musicmodel.PodcastRSS{}, true)
	}
	if errors.Is(err, sql.ErrNoRows) {
		_, _ = s.Db.ExecContext(ctx, "UPDATE lifeos_podcast_due SET state='queued',due=now() WHERE item=$1 AND state='running'", id)
		return true, nil
	}
	if err != nil {
		_, _ = s.Db.ExecContext(ctx, "UPDATE lifeos_podcast_due SET state='failed' WHERE item=$1 AND state='running'", id)
		return true, err
	}
	return true, nil
}
