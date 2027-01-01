package model

import (
	"database/sql"
	"encoding/json"
	"encoding/xml"
	"errors"
	"html"
	"lifeos/backend/internal/platform"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type PodcastConfig struct {
	Metadata     bool      `json:"metadata,omitempty"`
	Creator      string    `json:"creator,omitempty"`
	ArtStamp     string    `json:"artStamp,omitempty"`
	Artwork      bool      `json:"artwork,omitempty"`
	Background   bool      `json:"background,omitempty"`
	URL          string    `json:"url,omitempty"`
	Title        string    `json:"title"`
	Private      bool      `json:"private"`
	Notify       bool      `json:"notify"`
	Auto         bool      `json:"auto"`
	AutoSince    time.Time `json:"autoSince,omitzero"`
	Wifi         bool      `json:"wifiOnly"`
	Keep         int       `json:"keep"`
	RemovePlayed bool      `json:"removePlayed"`
	Checked      string    `json:"checked,omitempty"`
	QuietFrom    string    `json:"quietFrom,omitempty"`
	QuietTo      string    `json:"quietTo,omitempty"`
}

type PodcastOrigin struct {
	URL          string
	Artwork      string
	ETag         string
	LastModified string
}

type PodcastRSS struct {
	Creator, Artwork string
	Title            string `xml:"title"`
	Channel          struct {
		Title string         `xml:"title"`
		Items []PodcastEntry `xml:"item"`
	} `xml:"channel"`
	Entries []PodcastEntry `xml:"entry"`
}

type PodcastEntry struct {
	ID          string `xml:"guid"`
	AtomID      string `xml:"id"`
	Title       string `xml:"title"`
	Description string `xml:"description"`
	Summary     string `xml:"summary"`
	Published   string `xml:"pubDate"`
	Date        string `xml:"published"`
	Duration    string `xml:"duration"`
	Enclosure   struct {
		URL string `xml:"url,attr"`
	} `xml:"enclosure"`
	Links []struct {
		Rel  string `xml:"rel,attr"`
		Href string `xml:"href,attr"`
	} `xml:"link"`
}

type Outline struct {
	Title    string    `xml:"text,attr"`
	Type     string    `xml:"type,attr,omitempty"`
	URL      string    `xml:"xmlUrl,attr,omitempty"`
	Children []Outline `xml:"outline"`
}

type OpmlDocument struct {
	XMLName xml.Name  `xml:"opml"`
	Version string    `xml:"version,attr"`
	Title   string    `xml:"head>title"`
	Feeds   []Outline `xml:"body>outline"`
}

var PodcastUnavailable = platform.Problem{Code: 502, Text: "The podcast source could not be reached securely. Check the subscription and try again."}

var podcastLinks = regexp.MustCompile(`(?i)https?://[^\s<>]+`)

var podcastMarkup = regexp.MustCompile(`<[^>]*>`)

var PodcastSlots = make(chan bool, 3)

var PodcastAudioSlots = make(chan bool, 32)

var PodcastArtSlots = make(chan bool, 12)

func PodcastText(raw string, n int) string {
	plain := strings.Join(strings.Fields(podcastLinks.ReplaceAllString(podcastMarkup.ReplaceAllString(html.UnescapeString(raw), " "), "")), " ")
	if len(plain) > n {
		plain = strings.ToValidUTF8(plain[:n], "")
	}
	return plain
}

func PodcastURL(raw string) (*url.URL, error) {
	u, e := url.Parse(raw)
	if e != nil || len(raw) > 4096 || u.Scheme != "https" || u.User != nil || u.Fragment != "" || u.Port() != "" && u.Port() != "443" || !strings.Contains(u.Hostname(), ".") {
		return nil, platform.Bad("Use a public HTTPS feed address without embedded login credentials")
	}
	return u, nil
}

func PodcastAddress(a platform.AppRequest, id string) (platform.AppItem, PodcastOrigin, error) {
	x, err := a.Personal("origin", id)
	var origin PodcastOrigin
	if err == nil && x.Version > 0 {
		err = json.Unmarshal(x.Data, &origin)
	}
	return x, origin, err
}

func StoreEpisodes(a platform.AppRequest, x platform.AppItem, cfg PodcastConfig, feed PodcastRSS) (any, error) {
	var err error
	count := 0
	entries := append(feed.Channel.Items, feed.Entries...)
	for _, entry := range entries {
		raw := entry.Enclosure.URL
		if raw == "" {
			for _, l := range entry.Links {
				if l.Rel == "enclosure" {
					raw = l.Href
					break
				}
			}
		}
		media, e := PodcastURL(raw)
		if e != nil {
			continue
		}
		identity := entry.ID
		if identity == "" {
			identity = entry.AtomID
		}
		if identity == "" {
			identity = media.Hostname() + media.EscapedPath()
		}
		key, e := platform.AppProof("music", a.ID, "episode", x.ID+"\x00"+identity)
		if e != nil {
			return nil, e
		}
		id := platform.Digest(key)
		episode, e := a.Get(id, true)
		fresh := errors.Is(e, sql.ErrNoRows)
		if e != nil && !fresh {
			return nil, e
		}
		if fresh {
			episode = platform.AppItem{ID: id, Kind: "episode", Parent: x.ID, Audience: "private"}
			count++
		}
		ref, source, e := PodcastAddress(a, id)
		if e != nil {
			return nil, e
		}
		if source.URL != raw {
			if _, err = a.Save(ref, PodcastOrigin{URL: raw}); err != nil {
				return nil, err
			}
		}
		var record Recording
		if !fresh {
			if err = json.Unmarshal(episode.Data, &record); err != nil {
				return nil, err
			}
		}
		if record.Edited {
			continue
		}
		record.Title = PodcastText(entry.Title, 512)
		if record.Title == "" {
			record.Title = "Untitled episode"
		}
		record.Artist = cfg.Title
		record.Album = cfg.Title
		record.Description = PodcastText(entry.Description, 24000)
		record.Summary = PodcastText(entry.Summary, 24000)
		record.Published = entry.Published
		if record.Published == "" {
			record.Published = entry.Date
		}
		record.Published = PodcastText(record.Published, 120)
		for _, layout := range []string{time.RFC1123Z, time.RFC1123, time.RFC822Z, time.RFC3339, "Mon, 2 Jan 2006 15:04:05 -0700"} {
			if date, e := time.Parse(layout, record.Published); e == nil {
				record.Published = date.UTC().Format(time.RFC3339)
				break
			}
		}
		if !fresh {
			if raw, e := json.Marshal(record); e == nil && string(raw) == string(episode.Data) {
				continue
			}
		}
		if _, err = a.Save(episode, record); err != nil {
			return nil, err
		}
		if fresh && shouldKeepRelease(cfg, record.Published) {
			if _, err = a.Tx.ExecContext(a.Ctx, "INSERT INTO music_auto_episode(feed,episode) VALUES($1,$2) ON CONFLICT DO NOTHING", x.ID, id); err != nil {
				return nil, err
			}
		}
	}
	return platform.Fields{"id": x.ID, "new": count, "version": x.Version}, nil
}
