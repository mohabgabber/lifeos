package main

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

func shouldKeepRelease(cfg podcastConfig, published string) bool {
	if !cfg.Auto || cfg.AutoSince.IsZero() || cfg.Checked == "" {
		return false
	}
	t, err := time.Parse(time.RFC3339, published)
	return err == nil && !t.Before(cfg.AutoSince)
}

// One download worker for the server. A turn fetches one bounded segment
// through the regular publisher, access and quota checks. Verified chunks
// survive restarts. Deleting a subscription cancels its pending downloads.
func (s *server) episodeWorker(ctx context.Context) {
	wait := time.Second
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		deadline, cancel := context.WithTimeout(ctx, 80*time.Second)
		worked, err := s.episodeTurn(deadline)
		cancel()
		if err != nil || !worked {
			wait = 25 * time.Second
		} else {
			wait = time.Second
		}
	}
}

func (s *server) episodeTurn(ctx context.Context) (bool, error) {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return false, e
	}
	defer tx.Rollback()
	var feed, id, owner string
	var quota int
	e = tx.QueryRowContext(ctx, "SELECT i.id,j.episode,i.owner,coalesce(p.quota_mb,2048)"+strings.Replace(podcastEligible, "FROM lifeos_podcast_due d", "FROM lifeos_podcast_due d JOIN music_auto_episode j ON j.feed=d.item", 1)+
		" AND j.feed=i.id AND j.available<=now() AND j.retry<5 ORDER BY j.available LIMIT 1 FOR UPDATE OF j SKIP LOCKED").Scan(&feed, &id, &owner, &quota)
	if errors.Is(e, sql.ErrNoRows) {
		return false, nil
	}
	if e != nil {
		return false, e
	}
	a := appRequest{ctx, tx, appSession{member: member{ID: owner}, App: "music", Quota: quota}}
	result, e := podcastFile(a, "fetch", musicInput{ID: id})
	if e != nil {
		tx.Rollback()
		_, _ = s.db.ExecContext(ctx, "UPDATE music_auto_episode SET retry=retry+1,available=now()+interval '5 minutes'*(retry+1) WHERE episode=$1 AND feed=$2", id, feed)
		return true, e
	}
	var authorized bool
	if e = tx.QueryRowContext(ctx, "SELECT true"+podcastEligible+" AND i.id=$1 AND i.owner=$2", feed, owner).Scan(&authorized); e != nil {
		return true, e
	}
	if result.(fields)["ready"] == true {
		_, e = tx.ExecContext(ctx, "DELETE FROM music_auto_episode WHERE episode=$1", id)
	} else {
		_, e = tx.ExecContext(ctx, "UPDATE music_auto_episode SET available=clock_timestamp(),retry=0 WHERE episode=$1", id)
	}
	if e != nil {
		return true, e
	}
	return true, tx.Commit()
}
