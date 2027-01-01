package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

type podcastConfig struct {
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
type podcastOrigin struct {
	URL          string
	Artwork      string
	ETag         string
	LastModified string
}
type podcastRSS struct {
	Creator, Artwork string
	Title            string `xml:"title"`
	Channel          struct {
		Title string         `xml:"title"`
		Items []podcastEntry `xml:"item"`
	} `xml:"channel"`
	Entries []podcastEntry `xml:"entry"`
}
type podcastEntry struct {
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
type outline struct {
	Title    string    `xml:"text,attr"`
	Type     string    `xml:"type,attr,omitempty"`
	URL      string    `xml:"xmlUrl,attr,omitempty"`
	Children []outline `xml:"outline"`
}
type opmlDocument struct {
	XMLName xml.Name  `xml:"opml"`
	Version string    `xml:"version,attr"`
	Title   string    `xml:"head>title"`
	Feeds   []outline `xml:"body>outline"`
}

var podcastUnavailable = problem{502, "The podcast source could not be reached securely. Check the subscription and try again."}
var podcastLinks = regexp.MustCompile(`(?i)https?://[^\s<>]+`)
var podcastMarkup = regexp.MustCompile(`<[^>]*>`)
var podcastSlots = make(chan bool, 3)
var podcastAudioSlots = make(chan bool, 32)
var podcastArtSlots = make(chan bool, 12)

func podcastText(raw string, n int) string {
	plain := strings.Join(strings.Fields(podcastLinks.ReplaceAllString(podcastMarkup.ReplaceAllString(html.UnescapeString(raw), " "), "")), " ")
	if len(plain) > n {
		plain = strings.ToValidUTF8(plain[:n], "")
	}
	return plain
}
func podcastURL(raw string) (*url.URL, error) {
	u, e := url.Parse(raw)
	if e != nil || len(raw) > 4096 || u.Scheme != "https" || u.User != nil || u.Fragment != "" || u.Port() != "" && u.Port() != "443" || !strings.Contains(u.Hostname(), ".") {
		return nil, bad("Use a public HTTPS feed address without embedded login credentials")
	}
	return u, nil
}

// Pin each hop separately to a public address. No cookies, ambient proxy,
// browser credentials or referrer are forwarded to podcast publishers.
func podcastRead(ctx context.Context, origin podcastOrigin, headers http.Header, read func(*http.Response) error) error {
	pool := podcastSlots
	deadline := 14 * time.Minute
	if headers != nil {
		deadline = 2 * time.Minute
		switch headers.Get("Accept") {
		case "audio/*", "video/*":
			pool = podcastAudioSlots
			deadline = 4 * time.Hour
		case "image/*":
			pool = podcastArtSlots
		}
	}
	select {
	case pool <- true:
		defer func() { <-pool }()
	default:
		return problem{429, "Podcast imports are busy. Try again shortly."}
	}
	ctx, cancel := context.WithTimeout(ctx, deadline)
	defer cancel()
	raw := origin.URL
	for range 5 {
		u, e := podcastURL(raw)
		if e != nil {
			return e
		}
		addresses, e := net.DefaultResolver.LookupNetIP(ctx, "ip", u.Hostname())
		if e != nil || len(addresses) == 0 {
			return podcastUnavailable
		}
		for _, ip := range addresses {
			if !publicMediaIP(ip) {
				return podcastUnavailable
			}
		}
		dial := net.Dialer{Timeout: 6 * time.Second}
		tr := &http.Transport{ResponseHeaderTimeout: 20 * time.Second, DisableCompression: headers != nil, DisableKeepAlives: true, MaxResponseHeaderBytes: 32768, DialContext: func(c context.Context, network, _ string) (net.Conn, error) {
			return dial.DialContext(c, "tcp", net.JoinHostPort(addresses[0].String(), "443"))
		}}
		client := http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		req, e := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
		if e != nil {
			return podcastUnavailable
		}
		if headers.Get("User-Agent") == "" {
			req.Header.Set("User-Agent", "LifeOS Podcast Reader")
		}
		if origin.ETag != "" {
			req.Header.Set("If-None-Match", origin.ETag)
		}
		if origin.LastModified != "" {
			req.Header.Set("If-Modified-Since", origin.LastModified)
		}
		for name, values := range headers {
			for _, value := range values {
				req.Header.Add(name, value)
			}
		}
		res, e := client.Do(req)
		if e != nil {
			return podcastUnavailable
		}
		if slices.Contains([]int{301, 302, 303, 307, 308}, res.StatusCode) {
			location, e := res.Location()
			res.Body.Close()
			if e != nil {
				return podcastUnavailable
			}
			if !strings.EqualFold(location.Hostname(), u.Hostname()) {
				origin.ETag = ""
				origin.LastModified = ""
			}
			raw = location.String()
			continue
		}
		defer res.Body.Close()
		if res.StatusCode != 200 && res.StatusCode != 206 && res.StatusCode != 304 || res.Header.Get("Content-Encoding") != "" {
			return podcastUnavailable
		}
		return read(res)
	}
	return podcastUnavailable
}

func podcastAddress(a appRequest, id string) (appItem, podcastOrigin, error) {
	x, err := a.personal("origin", id)
	var origin podcastOrigin
	if err == nil && x.Version > 0 {
		err = json.Unmarshal(x.Data, &origin)
	}
	return x, origin, err
}

func musicPodcasts(a appRequest, op string, in musicInput) (any, error) {
	if a.Restricted {
		return nil, forbidden
	}
	if op == "export" || op == "opml" {
		return podcastOPML(a, op, in)
	}
	if op == "fetch" || op == "discard" {
		return podcastFile(a, op, in)
	}
	var x appItem
	var err error
	cfg := in.Feed
	address := strings.TrimSpace(cfg.URL)
	cfg.URL = ""
	if in.ID == "" {
		if op != "subscribe" {
			return nil, missing
		}
		if _, err = podcastURL(address); err != nil {
			return nil, err
		}
		fingerprint, e := appProof("music", a.ID, "feed", address)
		if e != nil {
			return nil, e
		}
		x, err = a.personal("feed", fingerprint)
		if err != nil {
			return nil, err
		}
		if x.Version > 0 {
			return fields{"id": x.ID, "existing": true}, nil
		}
	} else {
		x, err = a.get(in.ID, true)
		if err != nil {
			return nil, err
		}
		if !x.Owned || x.Kind != "feed" {
			return nil, missing
		}
		if in.Version != x.Version {
			return nil, problem{409, "Refresh the subscription first"}
		}
		if op == "unsubscribe" {
			if !in.Confirm {
				return nil, bad("Confirm unsubscribing. Imported episodes will stay in your library.")
			}
			if _, err = a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_item WHERE app='music' AND owner=$1 AND parent=$2 AND kind='origin'", a.ID, x.ID); err != nil {
				return nil, err
			}
			return done, a.erase(x.ID, x.Version)
		}
		if op == "refresh" {
			cfg = podcastConfig{}
			if err = json.Unmarshal(x.Data, &cfg); err != nil {
				return nil, err
			}
		}
	}
	if x.Version == 0 {
		cfg.Checked = ""
		cfg.Notify = false
		cfg.Artwork = false
		cfg.Creator = ""
	}
	cfg.Background = true
	if !cfg.Auto || x.Version == 0 {
		cfg.Auto = false
		cfg.AutoSince = time.Time{}
	}
	cfg.Wifi = false
	cfg.Keep = 0
	cfg.RemovePlayed = false
	if len(cfg.Title) > 512 {
		return nil, bad("Check the subscription name")
	}
	if cfg.QuietFrom != "" || cfg.QuietTo != "" {
		for _, clock := range []string{cfg.QuietFrom, cfg.QuietTo} {
			if _, e := time.Parse("15:04", clock); e != nil {
				return nil, bad("Use HH:mm for quiet hours")
			}
		}
	}
	link, origin, err := podcastAddress(a, x.ID)
	if err != nil {
		return nil, err
	}
	if address != "" {
		origin = podcastOrigin{URL: address}
	}
	u, err := podcastURL(origin.URL)
	if err != nil {
		return nil, err
	}
	if u.RawQuery != "" {
		cfg.Private = true
	}
	if cfg.Title != "" {
		cfg.Title = podcastText(cfg.Title, 512)
	}
	// Editing an existing subscription never depends on the publisher being online.
	if x.Version > 0 && op == "subscribe" && address == "" {
		var old podcastConfig
		if err = json.Unmarshal(x.Data, &old); err != nil {
			return nil, err
		}
		if cfg.Auto {
			cfg.AutoSince = old.AutoSince
			if !old.Auto || cfg.AutoSince.IsZero() {
				cfg.AutoSince = time.Now().UTC()
			}
		} else if old.Auto {
			if _, err = a.tx.ExecContext(a.ctx, "DELETE FROM music_auto_episode WHERE feed=$1", x.ID); err != nil {
				return nil, err
			}
		}
		cfg.Checked = old.Checked
		cfg.Artwork = old.Artwork
		cfg.ArtStamp = old.ArtStamp
		cfg.Creator = old.Creator
		cfg.Metadata = old.Metadata
		if cfg.Title == "" {
			cfg.Title = old.Title
		}
		saved, e := a.save(x, cfg)
		if e != nil {
			return nil, e
		}
		return fields{"id": saved.ID, "version": saved.Version, "new": 0}, a.schedulePodcast(saved.ID, cfg.Background, time.Now())
	}
	if x.Version == 0 {
		if _, err = a.save(link, origin); err != nil {
			return nil, err
		}
		if x, err = a.save(x, cfg); err != nil {
			return nil, err
		}
	}
	_, err = a.tx.ExecContext(a.ctx, "INSERT INTO lifeos_podcast_due(item,due,state) VALUES($1,now(),'queued') ON CONFLICT(item) DO UPDATE SET due=now(),state='queued'", x.ID)
	return fields{"id": x.ID, "version": x.Version, "new": 0, "queued": true}, err
}
func storeEpisodes(a appRequest, x appItem, cfg podcastConfig, feed podcastRSS) (any, error) {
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
		media, e := podcastURL(raw)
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
		key, e := appProof("music", a.ID, "episode", x.ID+"\x00"+identity)
		if e != nil {
			return nil, e
		}
		id := digest(key)
		episode, e := a.get(id, true)
		fresh := errors.Is(e, sql.ErrNoRows)
		if e != nil && !fresh {
			return nil, e
		}
		if fresh {
			episode = appItem{ID: id, Kind: "episode", Parent: x.ID, Audience: "private"}
			count++
		}
		ref, source, e := podcastAddress(a, id)
		if e != nil {
			return nil, e
		}
		if source.URL != raw {
			if _, err = a.save(ref, podcastOrigin{URL: raw}); err != nil {
				return nil, err
			}
		}
		var record recording
		if !fresh {
			if err = json.Unmarshal(episode.Data, &record); err != nil {
				return nil, err
			}
		}
		if record.Edited {
			continue
		}
		record.Title = podcastText(entry.Title, 512)
		if record.Title == "" {
			record.Title = "Untitled episode"
		}
		record.Artist = cfg.Title
		record.Album = cfg.Title
		record.Description = podcastText(entry.Description, 24000)
		record.Summary = podcastText(entry.Summary, 24000)
		record.Published = entry.Published
		if record.Published == "" {
			record.Published = entry.Date
		}
		record.Published = podcastText(record.Published, 120)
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
		if _, err = a.save(episode, record); err != nil {
			return nil, err
		}
		if fresh && shouldKeepRelease(cfg, record.Published) {
			if _, err = a.tx.ExecContext(a.ctx, "INSERT INTO music_auto_episode(feed,episode) VALUES($1,$2) ON CONFLICT DO NOTHING", x.ID, id); err != nil {
				return nil, err
			}
		}
	}
	return fields{"id": x.ID, "new": count, "version": x.Version}, nil
}

func podcastOPML(a appRequest, op string, in musicInput) (any, error) {
	if op == "opml" {
		var doc opmlDocument
		if xml.Unmarshal([]byte(in.XML), &doc) != nil {
			return nil, bad("Choose a valid OPML document")
		}
		list := []podcastConfig{}
		seen := map[string]bool{}
		queue := doc.Feeds
		for len(queue) > 0 {
			item := queue[0]
			queue = append(queue[1:], item.Children...)
			if _, err := podcastURL(item.URL); err != nil || seen[item.URL] {
				continue
			}
			seen[item.URL] = true
			list = append(list, podcastConfig{URL: item.URL, Title: podcastText(item.Title, 512), Private: true, Wifi: true})

		}
		return fields{"feeds": list}, nil
	}
	doc := opmlDocument{Version: "2.0", Title: "LifeOS podcasts"}
	cursor := ""
	for {
		items, next, err := a.items([]string{"feed"}, cursor)
		if err != nil {
			return nil, err
		}
		for _, x := range items {
			var cfg podcastConfig
			if err = json.Unmarshal(x.Data, &cfg); err != nil {
				return nil, err
			}
			if cfg.Private || !x.Owned {
				continue
			}
			_, origin, e := podcastAddress(a, x.ID)
			if e != nil {
				return nil, e
			}
			doc.Feeds = append(doc.Feeds, outline{Title: cfg.Title, Type: "rss", URL: origin.URL})
		}
		cursor = next
		if cursor == "" {
			break
		}
	}
	raw, err := xml.MarshalIndent(doc, "", "  ")
	return fields{"xml": xml.Header + string(raw)}, err
}

func podcastFile(a appRequest, op string, in musicInput) (any, error) {
	x, err := a.get(in.ID, true)
	if err != nil {
		return nil, err
	}
	if !x.Owned || x.Kind != "episode" {
		return nil, missing
	}
	if op == "discard" {
		if _, err = a.tx.ExecContext(a.ctx, "DELETE FROM music_auto_episode WHERE episode=$1", x.ID); err != nil {
			return nil, err
		}
		if !in.Confirm {
			pos, e := a.personal("progress", x.ID)
			if e != nil {
				return nil, e
			}
			var p musicPosition
			if pos.Version > 0 {
				if e = json.Unmarshal(pos.Data, &p); e != nil {
					return nil, e
				}
			}
			if p.Retain {
				return nil, bad("This episode is marked Keep")
			}
		}
		if _, err = a.tx.ExecContext(a.ctx, "DELETE FROM music_conversions WHERE item=$1", x.ID); err != nil {
			return nil, err
		}
		_, err = a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_file WHERE app='music' AND owner=$1 AND item=$2 AND slot<>'art'", a.ID, x.ID)
		return done, err
	}
	_, origin, err := podcastAddress(a, x.ID)
	if err != nil {
		return nil, err
	}
	var pending appFile
	err = a.tx.QueryRowContext(a.ctx, "SELECT id,total,received,checksum FROM lifeos_file WHERE app='music' AND owner=$1 AND item=$2 AND slot='original' ORDER BY created DESC LIMIT 1 FOR UPDATE", a.ID, x.ID).Scan(&pending.ID, &pending.Size, &pending.Received, &pending.Checksum)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if pending.Checksum != "" {
		return fields{"ready": true}, nil
	}
	if pending.ID != "" && pending.Size == pending.Received {
		pending.item = x.ID
		pending.Slot = "original"
		head, checksum, e := a.inspectFile(pending, 8<<20)
		if e != nil {
			return nil, e
		}
		tags, mime := inspectAudio(head, pending.Size)
		if mime == "" {
			return nil, problem{415, "This episode has an unsupported format. Discard the incomplete copy."}
		}
		if err = a.publishFile(pending, mime, checksum); err != nil {
			return nil, err
		}
		var m recording
		if err = json.Unmarshal(x.Data, &m); err != nil {
			return nil, err
		}
		m.Bitrate, m.Duration, m.Lossless = tags.Bitrate, tags.Duration, tags.Lossless
		_, err = a.save(x, m)
		return fields{"ready": true, "size": pending.Size}, err
	}
	start := pending.Received
	headers := http.Header{"Range": []string{fmt.Sprintf("bytes=%d-%d", start, start+4*appChunk-1)}}
	err = podcastRead(a.ctx, origin, headers, func(res *http.Response) error {
		var first, last, total int64
		if res.StatusCode == 200 && start == 0 && res.ContentLength > 0 && res.ContentLength <= int64(a.Quota)<<20 {
			total = res.ContentLength
			last = total - 1
		} else {
			_, err := fmt.Sscanf(res.Header.Get("Content-Range"), "bytes %d-%d/%d", &first, &last, &total)
			if err != nil || res.StatusCode != 206 || first != start || first > last || last != min(start+4*appChunk, total)-1 {
				return problem{502, "Choose an episode with byte range support"}
			}
		}
		if total <= 0 {
			return bad("The publisher did not provide a valid episode size")
		}
		f, e := a.beginFile(x.ID, "original", x.ID+"/"+res.Header.Get("ETag")+"/"+res.Header.Get("Last-Modified"), total)
		if e != nil {
			return e
		}
		if f.item != x.ID || pending.ID != "" && f.ID != pending.ID {
			return problem{409, "Source changed. Discard the partial copy before restarting."}
		}
		for f.Received <= last {
			data := make([]byte, min(appChunk, total-f.Received))
			if _, e = io.ReadFull(res.Body, data); e != nil {
				return podcastUnavailable
			}
			if e = a.writeFile(f, data); e != nil {
				return e
			}
			f.Received += int64(len(data))
		}
		pending = f
		return nil
	})
	return fields{"received": pending.Received, "size": pending.Size, "ready": false}, err
}
