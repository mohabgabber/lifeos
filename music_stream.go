package main

import (
	"context"

	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Podcast tickets refer to an owned item. No URL or publisher credential
// ever enters the player, and streaming never creates a library file.
func (a appRequest) podcastTicket(id, slot string) (fields, error) {
	x, err := a.get(id, false)
	if err != nil {
		return nil, err
	}
	art := x.Kind == "feed" && slot == "art"
	if !x.Owned || unavailableStation(x) || !art && ((x.Kind != "episode" && x.Kind != "station") || slot != "original") {
		return nil, missing
	}
	until := time.Now().UTC().Add(4 * time.Hour)
	if a.Until.Before(until) {
		until = a.Until
	}
	token := randomID()
	if _, err = a.tx.ExecContext(a.ctx, "DELETE FROM lifeos_podcast_ticket WHERE expires<now()"); err != nil {
		return nil, err
	}
	if _, err = a.tx.ExecContext(a.ctx, "INSERT INTO lifeos_podcast_ticket(session_key,item,token,expires) VALUES($1,$2,$3,$4)", a.Session, id, digest(token), until); err != nil {
		return nil, err
	}
	return fields{"path": "/api/v1/music/file/" + token, "expiresAt": until, "file": id, "size": 0, "mime": map[bool]string{true: "image/*", false: "audio/*"}[art]}, nil
}

const podcastACL = ` FROM lifeos_podcast_ticket t
 JOIN sessions s ON s.digest=t.session_key AND s.expires>clock_timestamp()
 JOIN members m ON m.id=s.member AND m.active
 JOIN lifeos_item i ON i.app='music' AND i.id=t.item AND i.owner=m.id AND i.kind IN ('episode','feed','station')
 LEFT JOIN lifeos_access l ON l.member=m.id
 LEFT JOIN lifeos_app_policy p ON p.app='music' AND p.member=m.id
 WHERE t.token=$1 AND t.session_key=$2 AND t.expires>clock_timestamp()
 AND NOT coalesce(l.restricted,false) AND (m.role='owner' OR coalesce(p.enabled,true))
 AND (NOT EXISTS(SELECT FROM lifeos_app_lock WHERE app='music' AND member=m.id)
 OR EXISTS(SELECT FROM lifeos_app_grant WHERE app='music' AND member=m.id AND session_key=s.digest AND expires>clock_timestamp()))`

func (s *server) podcastSource(ctx context.Context, token, key string) (string, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", false, err
	}
	defer tx.Rollback()
	var owner, id, kind string
	if err = tx.QueryRowContext(ctx, "SELECT m.id,i.id,i.kind"+podcastACL, token, key).Scan(&owner, &id, &kind); err != nil {
		return "", false, err
	}
	a := appRequest{ctx, tx, appSession{member: member{ID: owner}, App: "music"}}
	if kind == "station" {
		x, e := a.get(id, false)
		if e != nil || unavailableStation(x) {
			return "", false, missing
		}
	}
	_, origin, err := podcastAddress(a, id)
	if err != nil {
		return "", false, err
	}
	if kind == "feed" {
		return origin.Artwork, true, nil
	}
	return origin.URL, false, nil
}

var podcastRange = regexp.MustCompile("^bytes=([0-9]+-[0-9]*|-[0-9]+)$")

func (s *server) servePodcast(w http.ResponseWriter, r *http.Request, token, key string) error {
	raw, art, err := s.podcastSource(r.Context(), token, key)
	if err != nil {
		return err
	}
	if raw == "" {
		return missing
	}
	if art {
		return s.podcastCover(w, r, token, key, raw)
	}
	var station string
	_ = s.db.QueryRowContext(r.Context(), "SELECT i.id"+podcastACL+" AND i.kind='station'", token, key).Scan(&station)
	headers := http.Header{"Accept": {"audio/*"}}
	if station != "" {
		headers.Set("Icy-MetaData", "1")
	} else if value := r.Header.Get("Range"); value != "" {
		if !podcastRange.MatchString(value) {
			return bad("Request one byte range at a time")
		}
		headers.Set("Range", value)
	}
	return podcastRead(r.Context(), podcastOrigin{URL: raw}, headers, func(res *http.Response) error {
		if station != "" {
			if e := tuneRadio(res, station); e != nil {
				return e
			}
		}
		return relayPodcast(w, r, res, art, func() bool {
			var ok bool
			return s.db.QueryRowContext(r.Context(), "SELECT true"+podcastACL, token, key).Scan(&ok) == nil && ok
		})
	})
}
func relayPodcast(w http.ResponseWriter, r *http.Request, res *http.Response, art bool, authorized func() bool) error {
	if res.StatusCode != 200 && res.StatusCode != 206 {
		return podcastUnavailable
	}
	mime := strings.ToLower(strings.TrimSpace(strings.Split(res.Header.Get("Content-Type"), ";")[0]))
	if art {
		switch mime {
		case "image/jpeg", "image/png", "image/webp", "image/gif", "image/avif":
		default:
			return podcastUnavailable
		}
	} else {
		switch mime {
		case "audio/mpeg", "audio/mp4", "audio/aac", "audio/wav", "audio/x-wav", "audio/ogg", "audio/opus", "audio/flac", "audio/webm", "audio/x-m4a", "audio/aacp":
		case "video/mp4":
			mime = "audio/mp4"
		case "application/ogg":
			mime = "audio/ogg"
		case "", "audio/mp3", "binary/octet-stream", "application/octet-stream":
			mime = "audio/mpeg"
		default:
			return podcastUnavailable
		}
	}
	if !authorized() {
		return forbidden
	}
	h := w.Header()
	h.Set("Content-Type", mime)
	h.Set("Cache-Control", "private, no-store")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Accel-Buffering", "no")
	if res.ContentLength >= 0 {
		h.Set("Content-Length", strconv.FormatInt(res.ContentLength, 10))
	}
	if res.Header.Get("Accept-Ranges") == "bytes" || res.StatusCode == 206 {
		h.Set("Accept-Ranges", "bytes")
	}
	if res.StatusCode == 206 {
		h.Set("Content-Range", res.Header.Get("Content-Range"))
	}
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})
	w.WriteHeader(res.StatusCode)
	if r.Method == "HEAD" {
		return nil
	}
	buf := make([]byte, 32<<10)
	first := true
	next := time.Now().Add(5 * time.Second)
	for {
		n, err := res.Body.Read(buf)
		if time.Now().After(next) {
			if !authorized() {
				return nil
			}
			next = time.Now().Add(5 * time.Second)
		}
		if n > 0 {
			if _, e := w.Write(buf[:n]); e != nil {
				return nil
			}
			if first {
				_ = rc.Flush()
				first = false
			}
		}
		if err != nil || r.Context().Err() != nil {
			return nil
		}
	}
}
