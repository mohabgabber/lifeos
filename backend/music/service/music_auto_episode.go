package service

import (
	"context"
	"database/sql"
	"errors"
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	"strings"
	"time"
)

// One download worker for the server. A turn fetches one bounded segment
// through the regular publisher, access and quota checks. Verified chunks
// survive restarts. Deleting a subscription cancels its pending downloads.
func episodeWorker(s *platform.Server, ctx context.Context) {
	wait := time.Second
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		deadline, cancel := context.WithTimeout(ctx, 80*time.Second)
		worked, err := episodeTurn(s, deadline)
		cancel()
		if err != nil || !worked {
			wait = 25 * time.Second
		} else {
			wait = time.Second
		}
	}
}

func episodeTurn(s *platform.Server, ctx context.Context) (bool, error) {
	tx, e := s.Db.BeginTx(ctx, nil)
	if e != nil {
		return false, e
	}
	defer tx.Rollback()
	var feed, id, owner string
	var quota int
	e = tx.QueryRowContext(ctx, "SELECT i.id,j.episode,i.owner,coalesce(p.quota_mb,2048)"+strings.Replace(musicmodel.PodcastEligible, "FROM lifeos_podcast_due d", "FROM lifeos_podcast_due d JOIN music_auto_episode j ON j.feed=d.item", 1)+
		" AND j.feed=i.id AND j.available<=now() AND j.retry<5 ORDER BY j.available LIMIT 1 FOR UPDATE OF j SKIP LOCKED").Scan(&feed, &id, &owner, &quota)
	if errors.Is(e, sql.ErrNoRows) {
		return false, nil
	}
	if e != nil {
		return false, e
	}
	a := platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: platform.AppSession{Member: platform.Member{ID: owner}, App: "music", Quota: quota}}
	result, e := podcastFile(a, "fetch", MusicInput{ID: id})
	if e != nil {
		tx.Rollback()
		_, _ = s.Db.ExecContext(ctx, "UPDATE music_auto_episode SET retry=retry+1,available=now()+interval '5 minutes'*(retry+1) WHERE episode=$1 AND feed=$2", id, feed)
		return true, e
	}
	var authorized bool
	if e = tx.QueryRowContext(ctx, "SELECT true"+musicmodel.PodcastEligible+" AND i.id=$1 AND i.owner=$2", feed, owner).Scan(&authorized); e != nil {
		return true, e
	}
	if result.(platform.Fields)["ready"] == true {
		_, e = tx.ExecContext(ctx, "DELETE FROM music_auto_episode WHERE episode=$1", id)
	} else {
		_, e = tx.ExecContext(ctx, "UPDATE music_auto_episode SET available=clock_timestamp(),retry=0 WHERE episode=$1", id)
	}
	if e != nil {
		return true, e
	}
	return true, tx.Commit()
}
