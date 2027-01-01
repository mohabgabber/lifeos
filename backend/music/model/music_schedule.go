package model

import (
	"encoding/xml"
	"io"
	"lifeos/backend/internal/platform"
	"strings"
	"time"
)

// Decode one RSS/Atom entry at a time. The publisher can send an archive of
// any length. Only the current batch of entries is held in memory.
func DecodePodcast(r io.Reader, accept func(PodcastRSS) error) error {
	dec := xml.NewDecoder(r)
	var feed PodcastRSS
	var stack []string
	for {
		token, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return platform.Bad("Expected a valid RSS or Atom feed")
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
						feed.Creator = PodcastText(author.Text, 512)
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
						if _, err := PodcastURL(candidate); err == nil && (feed.Artwork == "" || art.Href != "") {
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
				var entry PodcastEntry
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
		return platform.Bad("Choose an RSS or Atom podcast")
	}
	return accept(feed)
}

func SchedulePodcast(a platform.AppRequest, id string, on bool, now time.Time) error {
	if !on {
		_, err := a.Tx.ExecContext(a.Ctx, "DELETE FROM lifeos_podcast_due WHERE item=$1", id)
		return err
	}
	_, err := a.Tx.ExecContext(a.Ctx, `INSERT INTO lifeos_podcast_due(item,due) VALUES($1,$2)
 ON CONFLICT(item) DO UPDATE SET due=excluded.due,state='complete'`, id, now.Add(time.Hour))
	return err
}

func (c PodcastConfig) Quiet(t time.Time) bool {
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
const PodcastEligible = `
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
