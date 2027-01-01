package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"lifeos/backend/internal/platform"
	mediamodel "lifeos/backend/media/model"
	musicmodel "lifeos/backend/music/model"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Pin each hop separately to a public address. No cookies, ambient proxy,
// browser credentials or referrer are forwarded to podcast publishers.
func PodcastRead(ctx context.Context, origin musicmodel.PodcastOrigin, headers http.Header, read func(*http.Response) error) error {
	pool := musicmodel.PodcastSlots
	deadline := 14 * time.Minute
	if headers != nil {
		deadline = 2 * time.Minute
		switch headers.Get("Accept") {
		case "audio/*", "video/*":
			pool = musicmodel.PodcastAudioSlots
			deadline = 4 * time.Hour
		case "image/*":
			pool = musicmodel.PodcastArtSlots
		}
	}
	select {
	case pool <- true:
		defer func() { <-pool }()
	default:
		return platform.Problem{Code: 429, Text: "Podcast imports are busy. Try again shortly."}
	}
	ctx, cancel := context.WithTimeout(ctx, deadline)
	defer cancel()
	raw := origin.URL
	for range 5 {
		u, e := musicmodel.PodcastURL(raw)
		if e != nil {
			return e
		}
		addresses, e := net.DefaultResolver.LookupNetIP(ctx, "ip", u.Hostname())
		if e != nil || len(addresses) == 0 {
			return musicmodel.PodcastUnavailable
		}
		for _, ip := range addresses {
			if !mediamodel.PublicMediaIP(ip) {
				return musicmodel.PodcastUnavailable
			}
		}
		dial := net.Dialer{Timeout: 6 * time.Second}
		tr := &http.Transport{ResponseHeaderTimeout: 20 * time.Second, DisableCompression: headers != nil, DisableKeepAlives: true, MaxResponseHeaderBytes: 32768, DialContext: func(c context.Context, network, _ string) (net.Conn, error) {
			return dial.DialContext(c, "tcp", net.JoinHostPort(addresses[0].String(), "443"))
		}}
		client := http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		req, e := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
		if e != nil {
			return musicmodel.PodcastUnavailable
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
			return musicmodel.PodcastUnavailable
		}
		if slices.Contains([]int{301, 302, 303, 307, 308}, res.StatusCode) {
			location, e := res.Location()
			res.Body.Close()
			if e != nil {
				return musicmodel.PodcastUnavailable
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
			return musicmodel.PodcastUnavailable
		}
		return read(res)
	}
	return musicmodel.PodcastUnavailable
}

func MusicPodcasts(a platform.AppRequest, op string, in MusicInput) (any, error) {
	if a.Restricted {
		return nil, platform.Forbidden
	}
	if op == "export" || op == "opml" {
		return PodcastOPML(a, op, in)
	}
	if op == "fetch" || op == "discard" {
		return podcastFile(a, op, in)
	}
	var x platform.AppItem
	var err error
	cfg := in.Feed
	address := strings.TrimSpace(cfg.URL)
	cfg.URL = ""
	if in.ID == "" {
		if op != "subscribe" {
			return nil, platform.Missing
		}
		if _, err = musicmodel.PodcastURL(address); err != nil {
			return nil, err
		}
		fingerprint, e := platform.AppProof("music", a.ID, "feed", address)
		if e != nil {
			return nil, e
		}
		x, err = a.Personal("feed", fingerprint)
		if err != nil {
			return nil, err
		}
		if x.Version > 0 {
			return platform.Fields{"id": x.ID, "existing": true}, nil
		}
	} else {
		x, err = a.Get(in.ID, true)
		if err != nil {
			return nil, err
		}
		if !x.Owned || x.Kind != "feed" {
			return nil, platform.Missing
		}
		if in.Version != x.Version {
			return nil, platform.Problem{Code: 409, Text: "Refresh the subscription first"}
		}
		if op == "unsubscribe" {
			if !in.Confirm {
				return nil, platform.Bad("Confirm unsubscribing. Imported episodes will stay in your library.")
			}
			if _, err = a.Tx.ExecContext(a.Ctx, "DELETE FROM lifeos_item WHERE app='music' AND owner=$1 AND parent=$2 AND kind='origin'", a.ID, x.ID); err != nil {
				return nil, err
			}
			return platform.Done, a.Erase(x.ID, x.Version)
		}
		if op == "refresh" {
			cfg = musicmodel.PodcastConfig{}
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
		return nil, platform.Bad("Check the subscription name")
	}
	if cfg.QuietFrom != "" || cfg.QuietTo != "" {
		for _, clock := range []string{cfg.QuietFrom, cfg.QuietTo} {
			if _, e := time.Parse("15:04", clock); e != nil {
				return nil, platform.Bad("Use HH:mm for quiet hours")
			}
		}
	}
	link, origin, err := musicmodel.PodcastAddress(a, x.ID)
	if err != nil {
		return nil, err
	}
	if address != "" {
		origin = musicmodel.PodcastOrigin{URL: address}
	}
	u, err := musicmodel.PodcastURL(origin.URL)
	if err != nil {
		return nil, err
	}
	if u.RawQuery != "" {
		cfg.Private = true
	}
	if cfg.Title != "" {
		cfg.Title = musicmodel.PodcastText(cfg.Title, 512)
	}
	// Editing an existing subscription never depends on the publisher being online.
	if x.Version > 0 && op == "subscribe" && address == "" {
		var old musicmodel.PodcastConfig
		if err = json.Unmarshal(x.Data, &old); err != nil {
			return nil, err
		}
		if cfg.Auto {
			cfg.AutoSince = old.AutoSince
			if !old.Auto || cfg.AutoSince.IsZero() {
				cfg.AutoSince = time.Now().UTC()
			}
		} else if old.Auto {
			if _, err = a.Tx.ExecContext(a.Ctx, "DELETE FROM music_auto_episode WHERE feed=$1", x.ID); err != nil {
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
		saved, e := a.Save(x, cfg)
		if e != nil {
			return nil, e
		}
		return platform.Fields{"id": saved.ID, "version": saved.Version, "new": 0}, musicmodel.SchedulePodcast(a, saved.ID, cfg.Background, time.Now())
	}
	if x.Version == 0 {
		if _, err = a.Save(link, origin); err != nil {
			return nil, err
		}
		if x, err = a.Save(x, cfg); err != nil {
			return nil, err
		}
	}
	_, err = a.Tx.ExecContext(a.Ctx, "INSERT INTO lifeos_podcast_due(item,due,state) VALUES($1,now(),'queued') ON CONFLICT(item) DO UPDATE SET due=now(),state='queued'", x.ID)
	return platform.Fields{"id": x.ID, "version": x.Version, "new": 0, "queued": true}, err
}

func PodcastOPML(a platform.AppRequest, op string, in MusicInput) (any, error) {
	if op == "opml" {
		var doc musicmodel.OpmlDocument
		if xml.Unmarshal([]byte(in.XML), &doc) != nil {
			return nil, platform.Bad("Choose a valid OPML document")
		}
		list := []musicmodel.PodcastConfig{}
		seen := map[string]bool{}
		queue := doc.Feeds
		for len(queue) > 0 {
			item := queue[0]
			queue = append(queue[1:], item.Children...)
			if _, err := musicmodel.PodcastURL(item.URL); err != nil || seen[item.URL] {
				continue
			}
			seen[item.URL] = true
			list = append(list, musicmodel.PodcastConfig{URL: item.URL, Title: musicmodel.PodcastText(item.Title, 512), Private: true, Wifi: true})

		}
		return platform.Fields{"feeds": list}, nil
	}
	doc := musicmodel.OpmlDocument{Version: "2.0", Title: "LifeOS podcasts"}
	cursor := ""
	for {
		items, next, err := a.Items([]string{"feed"}, cursor)
		if err != nil {
			return nil, err
		}
		for _, x := range items {
			var cfg musicmodel.PodcastConfig
			if err = json.Unmarshal(x.Data, &cfg); err != nil {
				return nil, err
			}
			if cfg.Private || !x.Owned {
				continue
			}
			_, origin, e := musicmodel.PodcastAddress(a, x.ID)
			if e != nil {
				return nil, e
			}
			doc.Feeds = append(doc.Feeds, musicmodel.Outline{Title: cfg.Title, Type: "rss", URL: origin.URL})
		}
		cursor = next
		if cursor == "" {
			break
		}
	}
	raw, err := xml.MarshalIndent(doc, "", "  ")
	return platform.Fields{"xml": xml.Header + string(raw)}, err
}

func podcastFile(a platform.AppRequest, op string, in MusicInput) (any, error) {
	x, err := a.Get(in.ID, true)
	if err != nil {
		return nil, err
	}
	if !x.Owned || x.Kind != "episode" {
		return nil, platform.Missing
	}
	if op == "discard" {
		if _, err = a.Tx.ExecContext(a.Ctx, "DELETE FROM music_auto_episode WHERE episode=$1", x.ID); err != nil {
			return nil, err
		}
		if !in.Confirm {
			pos, e := a.Personal("progress", x.ID)
			if e != nil {
				return nil, e
			}
			var p musicmodel.MusicPosition
			if pos.Version > 0 {
				if e = json.Unmarshal(pos.Data, &p); e != nil {
					return nil, e
				}
			}
			if p.Retain {
				return nil, platform.Bad("This episode is marked Keep")
			}
		}
		if _, err = a.Tx.ExecContext(a.Ctx, "DELETE FROM music_conversions WHERE item=$1", x.ID); err != nil {
			return nil, err
		}
		_, err = a.Tx.ExecContext(a.Ctx, "DELETE FROM lifeos_file WHERE app='music' AND owner=$1 AND item=$2 AND slot<>'art'", a.ID, x.ID)
		return platform.Done, err
	}
	_, origin, err := musicmodel.PodcastAddress(a, x.ID)
	if err != nil {
		return nil, err
	}
	var pending platform.AppFile
	err = a.Tx.QueryRowContext(a.Ctx, "SELECT id,total,received,checksum FROM lifeos_file WHERE app='music' AND owner=$1 AND item=$2 AND slot='original' ORDER BY created DESC LIMIT 1 FOR UPDATE", a.ID, x.ID).Scan(&pending.ID, &pending.Size, &pending.Received, &pending.Checksum)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if pending.Checksum != "" {
		return platform.Fields{"ready": true}, nil
	}
	if pending.ID != "" && pending.Size == pending.Received {
		pending.Item = x.ID
		pending.Slot = "original"
		head, checksum, e := a.InspectFile(pending, 8<<20)
		if e != nil {
			return nil, e
		}
		tags, mime := musicmodel.InspectAudio(head, pending.Size)
		if mime == "" {
			return nil, platform.Problem{Code: 415, Text: "This episode has an unsupported format. Discard the incomplete copy."}
		}
		if err = a.PublishFile(pending, mime, checksum); err != nil {
			return nil, err
		}
		var m musicmodel.Recording
		if err = json.Unmarshal(x.Data, &m); err != nil {
			return nil, err
		}
		m.Bitrate, m.Duration, m.Lossless = tags.Bitrate, tags.Duration, tags.Lossless
		_, err = a.Save(x, m)
		return platform.Fields{"ready": true, "size": pending.Size}, err
	}
	start := pending.Received
	headers := http.Header{"Range": []string{fmt.Sprintf("bytes=%d-%d", start, start+4*platform.AppChunk-1)}}
	err = PodcastRead(a.Ctx, origin, headers, func(res *http.Response) error {
		var first, last, total int64
		if res.StatusCode == 200 && start == 0 && res.ContentLength > 0 && res.ContentLength <= int64(a.Quota)<<20 {
			total = res.ContentLength
			last = total - 1
		} else {
			_, err := fmt.Sscanf(res.Header.Get("Content-Range"), "bytes %d-%d/%d", &first, &last, &total)
			if err != nil || res.StatusCode != 206 || first != start || first > last || last != min(start+4*platform.AppChunk, total)-1 {
				return platform.Problem{Code: 502, Text: "Choose an episode with byte range support"}
			}
		}
		if total <= 0 {
			return platform.Bad("The publisher did not provide a valid episode size")
		}
		f, e := a.BeginFile(x.ID, "original", x.ID+"/"+res.Header.Get("ETag")+"/"+res.Header.Get("Last-Modified"), total)
		if e != nil {
			return e
		}
		if f.Item != x.ID || pending.ID != "" && f.ID != pending.ID {
			return platform.Problem{Code: 409, Text: "Source changed. Discard the partial copy before restarting."}
		}
		for f.Received <= last {
			data := make([]byte, min(platform.AppChunk, total-f.Received))
			if _, e = io.ReadFull(res.Body, data); e != nil {
				return musicmodel.PodcastUnavailable
			}
			if e = a.WriteFile(f, data); e != nil {
				return e
			}
			f.Received += int64(len(data))
		}
		pending = f
		return nil
	})
	return platform.Fields{"received": pending.Received, "size": pending.Size, "ready": false}, err
}
