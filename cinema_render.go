package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

func cinemaWorkerEnabled() bool {
	addr, err := url.Parse(os.Getenv("LIFEOS_CINEMA_WORKER"))
	return err == nil && addr.Host != "" && addr.User == nil && addr.RawQuery == "" && addr.Fragment == "" &&
		(addr.Scheme == "https" || addr.Scheme == "http" && (addr.Hostname() == "encoder" || addr.Hostname() == "127.0.0.1")) && len(os.Getenv("CINEMA_WORKER_KEY")) >= 32
}

func cinemaQualities(ctx context.Context, tx *sql.Tx, items []cinemaTitle) error {
	ids := []string{}
	lookup := map[string]int{}
	for i, x := range items {
		if x.Purpose == "video" && x.State == "ready" {
			ids = append(ids, x.ID)
			lookup[x.ID] = i
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := tx.QueryContext(ctx, "SELECT object_id,profile,state FROM cinema_renders WHERE object_id=ANY($1)", ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, profile, state string
		if err = rows.Scan(&id, &profile, &state); err != nil {
			return err
		}
		x := &items[lookup[id]]
		if x.Quality == nil {
			x.Quality = map[string]string{}
		}
		x.Quality[profile] = state
	}
	return rows.Err()
}

var cinemaBandwidth = map[string]int{"360p": 1200000, "480p": 1800000, "720p": 3400000, "1080p": 6200000}

func cinemaRender(ctx context.Context, tx *sql.Tx, a cinemaActor, in cinemaInput) (any, error) {
	x, err := cinemaOne(ctx, tx, a, in.ID, in.Quality != "status")
	if err != nil {
		return nil, err
	}
	if !x.Owned || a.Restricted || x.Purpose != "video" || x.State != "ready" {
		return nil, missing
	}
	if in.Quality == "status" {
		items := []cinemaTitle{x}
		if err = cinemaQualities(ctx, tx, items); err != nil {
			return nil, err
		}
		return fields{"quality": items[0].Quality}, nil
	}
	if in.Quality == "discard" && in.Confirm {
		_, err = tx.ExecContext(ctx, "DELETE FROM cinema_renders WHERE object_id=$1", in.ID)
		return done, err
	}
	if !cinemaWorkerEnabled() {
		return nil, problem{503, "A private media worker is not configured"}
	}
	if x.Size > 1536<<20 {
		return nil, problem{413, "Worker source limit is 1.5 GB. Direct streaming remains available."}
	}
	profiles := []string{"copy"}
	if in.Quality == "adaptive" {
		profiles = []string{"360p", "720p"}
	} else if _, ok := cinemaBandwidth[in.Quality]; ok {
		profiles = []string{in.Quality}
	} else if in.Quality != "copy" {
		return nil, bad("Choose a playback quality")
	}
	ticket, err := cinemaTicket(ctx, tx, a, cinemaInput{ID: x.ID})
	if err != nil {
		return nil, err
	}
	token := digest(strings.TrimPrefix(ticket.(map[string]any)["path"].(string), cinemaRoot+"play/"))
	for _, profile := range profiles {
		if _, err = tx.ExecContext(ctx, "DELETE FROM cinema_renders WHERE object_id=$1 AND profile=$2 AND state='failed'", x.ID, profile); err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO cinema_renders(id,object_id,profile,state,ticket,session_key)
   VALUES($1,$2,$3,'queued',$4,$5) ON CONFLICT(object_id,profile) DO NOTHING`, randomID(), x.ID, profile, token, a.session); err != nil {
			return nil, err
		}
	}
	return done, nil
}
func (s *server) cinemaWorker(ctx context.Context) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		_, _ = s.db.ExecContext(ctx, `UPDATE cinema_renders SET state='failed',session_key='',ticket='',bytes=0 WHERE state='working' AND started<now()-interval '32 minutes'`)
		_, _ = s.db.ExecContext(ctx, `DELETE FROM cinema_segments WHERE render IN (SELECT id FROM cinema_renders WHERE state='failed')`)
		var id, profile string
		f := cinemaReader{db: s.db, part: -1}
		err := s.db.QueryRowContext(ctx, `UPDATE cinema_renders SET state='working',started=now() WHERE id=(
   SELECT id FROM cinema_renders WHERE state='queued' ORDER BY started,profile FOR UPDATE SKIP LOCKED LIMIT 1)
   RETURNING id,profile,session_key,ticket`).Scan(&id, &profile, &f.session, &f.token)
		if err != nil {
			continue
		}
		local, cancel := context.WithTimeout(ctx, 30*time.Minute)
		f.ctx = local
		if err = s.renderCinema(&f, id, profile); err != nil {
			_, _ = s.db.ExecContext(ctx, `UPDATE cinema_renders SET state='failed',ticket='',session_key='',bytes=0 WHERE id=$1 AND state='working'`, id)
		}
		cancel()
	}
}
func (s *server) renderCinema(f *cinemaReader, id, profile string) error {
	ctx := f.ctx
	if err := s.db.QueryRowContext(ctx, "SELECT f.owner,f.id,f.media_type,f.bytes,f.concealed"+strings.Replace(cinemaStreamSQL, "JOIN members author ON author.id=o.owner AND author.active", "JOIN members author ON author.id=o.owner AND author.active LEFT JOIN cinema_access cap ON cap.member=o.owner", 1), f.token, f.session).Scan(&f.owner, &f.id, &f.mime, &f.size, &f.hidden); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", strings.TrimSuffix(os.Getenv("LIFEOS_CINEMA_WORKER"), "/")+"/encode/"+profile, f)
	if err != nil {
		return err
	}
	req.ContentLength = f.size
	req.Header.Set("Authorization", "Bearer "+os.Getenv("CINEMA_WORKER_KEY"))
	client := http.Client{Transport: &http.Transport{DisableCompression: true, DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	count, _ := strconv.Atoi(res.Header.Get("X-Parts"))
	typ, args, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if res.StatusCode != 200 || err != nil || typ != "multipart/mixed" || args["boundary"] == "" || count < 1 || count > 12000 {
		return errors.New("invalid rendition")
	}
	reader := multipart.NewReader(res.Body, args["boundary"])
	for n := 0; n < count; n++ {
		part, e := reader.NextPart()
		if e != nil {
			return e
		}
		seconds, e := strconv.ParseFloat(part.Header.Get("X-Duration"), 64)
		if e != nil || seconds <= 0 || seconds > 60 || math.IsNaN(seconds) {
			return errors.New("bad segment duration")
		}
		data, e := io.ReadAll(io.LimitReader(part, (16<<20)+1))
		if e != nil || len(data) > 16<<20 || len(data) < 188 || len(data)%188 != 0 || data[0] != 0x47 {
			return errors.New("bad transport stream")
		}
		if err = s.storeSegment(f, id, n, seconds, data); err != nil {
			return err
		}
	}
	if _, err = reader.NextPart(); !errors.Is(err, io.EOF) {
		return errors.New("incomplete output")
	}
	_, err = s.db.ExecContext(ctx, "UPDATE cinema_renders SET state='ready',ticket='',session_key='' WHERE id=$1 AND state='working'", id)
	return err
}
func (s *server) storeSegment(f *cinemaReader, id string, n int, duration float64, raw []byte) error {
	ctx := f.ctx
	sealed, err := cinemaCrypt(f.owner, f.hidden, fmt.Sprintf("rendition/%s/%d", id, n), raw, true)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(42951083)"); err != nil {
		return err
	}
	var limit int64
	if err = tx.QueryRowContext(ctx, "SELECT CASE WHEN author.role='owner' THEN 0 ELSE coalesce((SELECT quota_mb FROM cinema_access WHERE member=author.id AND NOT unlimited),0) END"+cinemaStreamSQL, f.token, f.session).Scan(&limit); err != nil {
		return err
	}
	size := int64(len(sealed))
	if limit > 0 {
		var used int64
		if err = tx.QueryRowContext(ctx, "SELECT coalesce(sum(bytes),0) FROM cinema_storage WHERE owner=$1", f.owner).Scan(&used); err != nil {
			return err
		}
		if used+size > limit<<20 {
			return errors.New("storage full")
		}
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO cinema_segments VALUES($1,$2,$3,$4)", id, n, duration, sealed); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE cinema_renders SET bytes=bytes+$2 WHERE id=$1", id, size); err != nil {
		return err
	}
	return tx.Commit()
}

// All playlist paths are constructed here from a closed set of profiles.
// The worker cannot supply links, scripts, remote segments or key locations.
func (s *server) cinemaPlaylist(w http.ResponseWriter, r *http.Request) (any, error) {
	ctx := r.Context()
	file := r.PathValue("file")
	session, token := sessionDigest(r), digest(r.PathValue("token"))
	if session == "" {
		return nil, unauthenticated
	}
	if strings.HasPrefix(file, "compatible.") {
		return s.liveCinema(w, r, file, token, session)
	}
	var owner, id string
	var hidden bool
	if err := s.db.QueryRowContext(ctx, "SELECT o.owner,o.id,o.concealed"+cinemaStreamSQL+" AND f.id=o.id", token, session).Scan(&owner, &id, &hidden); err != nil {
		return nil, err
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	var out strings.Builder
	out.WriteString("#EXTM3U\n#EXT-X-VERSION:3\n")
	if file == "auto.m3u8" {
		rows, err := s.db.QueryContext(ctx, "SELECT profile FROM cinema_renders WHERE state='ready' AND object_id=$1 AND profile<>'copy' ORDER BY length(profile),profile", id)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		count := 0
		for rows.Next() {
			var p string
			if err = rows.Scan(&p); err != nil {
				return nil, err
			}
			fmt.Fprintf(&out, "#EXT-X-STREAM-INF:BANDWIDTH=%d\n%s.m3u8\n", cinemaBandwidth[p], p)
			count++
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
		if count == 0 {
			return nil, missing
		}
	} else {
		p, tail, ok := strings.Cut(file, ".")
		if !ok || (p != "copy" && cinemaBandwidth[p] == 0) {
			return nil, missing
		}
		var render string
		if err := s.db.QueryRowContext(ctx, "SELECT id FROM cinema_renders WHERE object_id=$1 AND profile=$2 AND state='ready'", id, p).Scan(&render); err != nil {
			return nil, err
		}
		if tail != "m3u8" {
			n, e := strconv.Atoi(strings.TrimSuffix(tail, ".ts"))
			if e != nil || n < 0 || tail != strconv.Itoa(n)+".ts" {
				return nil, missing
			}
			var sealed []byte
			if err := s.db.QueryRowContext(ctx, "SELECT data FROM cinema_segments WHERE render=$1 AND part=$2", render, n).Scan(&sealed); err != nil {
				return nil, err
			}
			raw, err := cinemaCrypt(owner, hidden, fmt.Sprintf("rendition/%s/%d", render, n), sealed, false)
			if err != nil {
				return nil, err
			}
			w.Header().Set("Content-Type", "video/mp2t")
			http.ServeContent(w, r, "segment.ts", time.Time{}, bytes.NewReader(raw))
			return nil, nil
		}
		rows, err := s.db.QueryContext(ctx, "SELECT seconds FROM cinema_segments WHERE render=$1 ORDER BY part", render)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var durations []float64
		maxDuration := 1
		for rows.Next() {
			var seconds float64
			if err = rows.Scan(&seconds); err != nil {
				return nil, err
			}
			durations = append(durations, seconds)
			maxDuration = max(maxDuration, int(math.Ceil(seconds)))
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
		if len(durations) == 0 {
			return nil, missing
		}
		fmt.Fprintf(&out, "#EXT-X-TARGETDURATION:%d\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-MEDIA-SEQUENCE:0\n", maxDuration)
		for i, d := range durations {
			fmt.Fprintf(&out, "#EXTINF:%.6f,\n%s.%d.ts\n", d, p, i)
		}
		out.WriteString("#EXT-X-ENDLIST\n")
	}
	_, _ = io.WriteString(w, out.String())
	return nil, nil
}
