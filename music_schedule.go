package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

// Decode one RSS/Atom entry at a time. The publisher can send an archive of
// any length. Only the current batch of entries is held in memory.
func decodePodcast(r io.Reader, accept func(podcastRSS) error) error {
	dec := xml.NewDecoder(r)
	var feed podcastRSS
	var stack []string
	for {
		token, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return bad("Expected a valid RSS or Atom feed")
		}
		switch token := token.(type) {
		case xml.StartElement:
			name := token.Name.Local
			parent := ""
			if len(stack) > 0 {
				parent = stack[len(stack)-1]
			}
			if parent == "channel" || parent == "feed" {
				switch name {
				case "author", "creator", "managingEditor":
					var author struct {
						Text string `xml:",chardata"`
						Name string `xml:"name"`
					}
					if err = dec.DecodeElement(&author, &token); err != nil {
						return err
					}
					if author.Name != "" {
						author.Text = author.Name
					}
					if feed.Creator == "" || name == "author" {
						feed.Creator = podcastText(author.Text, 512)
					}
					continue
				case "image", "logo", "icon", "thumbnail":
					var art struct {
						Href string `xml:"href,attr"`
						URL  string `xml:"url"`
						Text string `xml:",chardata"`
					}
					if err = dec.DecodeElement(&art, &token); err != nil {
						return err
					}
					for _, candidate := range []string{art.Href, art.URL, art.Text} {
						candidate = strings.TrimSpace(candidate)
						if _, err := podcastURL(candidate); err == nil && (feed.Artwork == "" || art.Href != "") {
							feed.Artwork = candidate
							break
						}
					}
					continue
				}
			}
			if (parent == "channel" || parent == "feed") && name == "title" {
				if err = dec.DecodeElement(&feed.Title, &token); err != nil {
					return err
				}
				continue
			}
			if parent == "channel" && name == "item" || parent == "feed" && name == "entry" || parent == "RDF" && name == "item" {
				var entry podcastEntry
				if err = dec.DecodeElement(&entry, &token); err != nil {
					return err
				}
				feed.Entries = append(feed.Entries, entry)
				if len(feed.Entries) >= 64 {
					if err = accept(feed); err != nil {
						return err
					}
					feed.Entries = nil
				}
				continue
			}
			stack = append(stack, name)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		}
	}
	if feed.Title == "" {
		return bad("Choose an RSS or Atom podcast")
	}
	return accept(feed)
}
func readPodcastFeed(ctx context.Context, origin *podcastOrigin, accept func(podcastRSS) error) error {
	return podcastRead(ctx, *origin, nil, func(res *http.Response) error {
		if res.StatusCode == http.StatusNotModified {
			return nil
		}
		if err := decodePodcast(res.Body, accept); err != nil {
			return err
		}
		origin.ETag = res.Header.Get("ETag")
		origin.LastModified = res.Header.Get("Last-Modified")
		return nil
	})
}
func (a appRequest) schedulePodcast(id string, on bool, now time.Time) error {
	if !on {
		_, err := a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_podcast_due WHERE item=$1", id)
		return err
	}
	_, err := a.tx.ExecContext(a.ctx, `INSERT INTO lifeos_podcast_due(item,due) VALUES($1,$2)
 ON CONFLICT(item) DO UPDATE SET due=excluded.due,state='complete'`, id, now.Add(time.Hour))
	return err
}

func (s *server) podcastWorker(ctx context.Context) {
	go s.episodeWorker(ctx)
	for ctx.Err() == nil {
		local, cancel := context.WithTimeout(ctx, 15*time.Minute)
		claimed, _ := s.pollPodcast(local, time.Now().UTC(), nil)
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

func (c podcastConfig) quiet(t time.Time) bool {
	from, to := c.QuietFrom, c.QuietTo
	if from == "" || to == "" || from == to {
		return false
	}
	clock := t.Format("15:04")
	if from > to {
		return clock >= from || clock < to
	}
	return clock >= from && clock < to
}

// No grant is issued by the worker. Re-check subscriptions and permissions
// before committing any data from the network.
const podcastEligible = `
 FROM lifeos_podcast_due d
 JOIN lifeos_item i ON i.app=d.app AND i.id=d.item AND i.kind='feed' AND i.audience='private'
 JOIN members m ON m.id=i.owner AND m.active
 LEFT JOIN lifeos_access l ON l.member=i.owner
 LEFT JOIN lifeos_app_policy p ON p.member=i.owner AND p.app='music'
 WHERE NOT coalesce(l.restricted,false) AND (m.role='owner' OR coalesce(p.enabled,true))
 AND (NOT EXISTS(SELECT FROM lifeos_app_lock k WHERE k.member=i.owner AND k.app='music')
 OR EXISTS(SELECT FROM lifeos_app_grant g JOIN sessions s ON s.digest=g.session_key AND s.member=g.member
 WHERE g.app='music' AND g.member=i.owner AND g.expires>clock_timestamp() AND s.expires>clock_timestamp()))
 `

// Claim one due job. The reserved deadline also bounds retries after an
// interruption. Release all database locks before contacting the publisher.
func (s *server) pollPodcast(ctx context.Context, now time.Time, read func(context.Context, *podcastOrigin) (podcastRSS, error)) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var owner, id string
	err = tx.QueryRowContext(ctx, "SELECT i.owner,i.id"+podcastEligible+" AND d.due<=$1 ORDER BY d.due LIMIT 1 FOR UPDATE OF i,d SKIP LOCKED", now).Scan(&owner, &id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	a := appRequest{ctx, tx, appSession{member: member{ID: owner}, App: "music"}}
	item, err := a.get(id, false)
	if err != nil {
		return false, err
	}
	var cfg podcastConfig
	if err = json.Unmarshal(item.Data, &cfg); err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE lifeos_podcast_due SET due=$2,state='running' WHERE item=$1", id, now.Add(time.Hour)); err != nil {
		return false, err
	}
	link, origin, err := podcastAddress(a, id)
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
		return true, missing
	}

	added := 0
	cfg.Background = true
	cfg.Wifi = false
	cfg.RemovePlayed = false
	cfg.Keep = 0
	// A batch commits only if both the subscription and its grants are still
	// current. Duplicates are keyed by episode identity across batches/retries.
	applyBatch := func(feed podcastRSS, final bool) error {
		apply, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer apply.Rollback()
		a.tx = apply
		var valid bool
		err = apply.QueryRowContext(ctx, "SELECT true"+podcastEligible+" AND i.id=$1 AND i.owner=$2 AND i.revision=$3 FOR UPDATE OF i,d", id, owner, item.Version).Scan(&valid)
		if err != nil {
			return err
		}
		if cfg.Title == "" {
			cfg.Title = podcastText(feed.Channel.Title+feed.Title, 512)
		}
		if !final {
			if feed.Creator != "" {
				cfg.Creator = feed.Creator
			}
			if feed.Artwork != "" {
				if cfg.ArtStamp == "" || origin.Artwork != feed.Artwork {
					cfg.ArtStamp = randomID()
				}
				origin.Artwork = feed.Artwork
				cfg.Artwork = true
			}
			out, err := storeEpisodes(a, item, cfg, feed)
			if err != nil {
				return err
			}
			added += out.(fields)["new"].(int)
		} else {
			cfg.Metadata = true
			cfg.Checked = now.Format(time.RFC3339)
			if _, err = a.save(link, origin); err != nil {
				return err
			}
			if _, err = a.save(item, cfg); err != nil {
				return err
			}
			if _, err = apply.ExecContext(ctx, "UPDATE lifeos_podcast_due SET state='complete' WHERE item=$1", item.ID); err != nil {
				return err
			}
			if added > 0 && !cfg.quiet(now.In(s.zone)) {
				_, err = apply.ExecContext(ctx, `INSERT INTO lifeos_notice(member,app,event,subject)
    SELECT p.owner,'music','podcast-release',$2 FROM lifeos_item p JOIN lifeos_item f ON f.app=p.app AND f.id=p.parent
    WHERE p.app='music' AND p.kind='following' AND p.parent=$1 AND (p.owner=f.owner OR f.audience<>'private') ON CONFLICT DO NOTHING`, item.ID, digest(now.UTC().Truncate(time.Hour).Format(time.RFC3339)))
				if err != nil {
					return err
				}
			}
		}
		return apply.Commit()
	}
	if read == nil {
		err = readPodcastFeed(ctx, &origin, func(batch podcastRSS) error { return applyBatch(batch, false) })
	} else {
		var feed podcastRSS
		feed, err = read(ctx, &origin)
		if err == nil {
			err = applyBatch(feed, false)
		}
	}
	if err == nil {
		err = applyBatch(podcastRSS{}, true)
	}
	if errors.Is(err, sql.ErrNoRows) {
		_, _ = s.db.ExecContext(ctx, "UPDATE lifeos_podcast_due SET state='queued',due=now() WHERE item=$1 AND state='running'", id)
		return true, nil
	}
	if err != nil {
		_, _ = s.db.ExecContext(ctx, "UPDATE lifeos_podcast_due SET state='failed' WHERE item=$1 AND state='running'", id)
		return true, err
	}
	return true, nil
}
