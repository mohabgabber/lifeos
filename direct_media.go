package main

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Direct URLs never cross the YouTube worker boundary. Only the sealed queue
// entry retains the original URL for retries, and only until publication.
func directMediaJob(app string, in youtubeInput) (youtubeJob, error) {
	raw := strings.TrimSpace(in.URL)
	u, e := podcastURL(raw)
	invalid := bad("Use a direct public HTTPS file link without login credentials")
	if e != nil || strings.ContainsAny(raw, "\\#\r\n\t ") || strings.HasSuffix(u.Host, ":") || strings.HasSuffix(strings.ToLower(u.Hostname()), ".localhost") {
		return youtubeJob{}, invalid
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil && !publicMediaIP(ip) {
		return youtubeJob{}, invalid
	}
	title := strings.TrimSpace(in.Title)
	if len(title) > 512 || utf8.RuneCountInString(title) > 200 || strings.IndexFunc(title, unicode.IsControl) >= 0 {
		return youtubeJob{}, bad("Use a shorter media title without control characters")
	}
	if title == "" {
		title = "Imported video"
		if app == "music" {
			title = "Imported audio"
		}
		file := path.Base(u.Path)
		ext := path.Ext(file)
		switch strings.ToLower(ext) {
		case ".mp3", ".wav", ".flac", ".aac", ".ogg", ".m4a", ".opus", ".webm", ".mp4", ".mov", ".mkv", ".avi", ".m4v", ".ogv":
			name := strings.TrimSpace(strings.TrimSuffix(file, ext))
			if name != "" && len(name) <= 512 && utf8.ValidString(name) && strings.IndexFunc(name, unicode.IsControl) < 0 && !strings.ContainsAny(name, "?&=#\\") {
				title = name
			}
		}
	}
	return youtubeJob{Direct: true, ExplicitTitle: strings.TrimSpace(in.Title) != "", Title: title, Source: raw, IDs: []string{"direct"}, Items: []string{""}}, nil
}

// Bound a single transfer independently of cumulative library storage.
func cinemaTransferSize(quota int) int64 {
	if quota == 0 {
		return 16 << 30
	}
	return min(int64(quota)<<20, 16<<30)
}
func directMediaLimit(a appRequest) (int64, error) {
	if a.App == "cinema" && a.Quota == 0 {
		return cinemaTransferSize(0), nil
	}
	limit := int64(16) << 30
	query := "SELECT coalesce(sum(bytes),0),coalesce(sum(bytes) FILTER(WHERE owner=$1),0) FROM cinema_storage"
	if a.App == "music" {
		limit = 1 << 30
		query = "SELECT coalesce(sum(total),0),coalesce(sum(total) FILTER(WHERE owner=$1),0) FROM lifeos_file WHERE app='music'"
	}
	var used, total int64
	if e := a.tx.QueryRowContext(a.ctx, query, a.ID).Scan(&total, &used); e != nil {
		return 0, e
	}
	if a.App == "cinema" {
		return min(limit, (int64(a.Quota)<<20)-used), nil
	}
	mb, ok := storageLimitMB(a.ctx, a.tx, a.App)
	if !ok {
		return 0, youtubeError("quota")
	}
	return min(limit, (int64(a.Quota)<<20)-used, (mb<<20)-total), nil
}

// Bound both known-size and chunked responses. Never accept a partial response,
// playlist, login page or a filename/content type as proof of media.
func readDirectMedia(app string, res *http.Response, limit int64, store func([]byte, int64) error) (int64, error) {
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Range") != "" || res.Header.Get("Content-Encoding") != "" {
		return 0, youtubeError("unavailable")
	}
	if res.ContentLength == 0 || res.ContentLength > limit || limit < 1 {
		return 0, youtubeError("size")
	}
	mime, _, _ := strings.Cut(strings.ToLower(res.Header.Get("Content-Type")), ";")
	if strings.HasPrefix(mime, "text/") || strings.Contains(mime, "mpegurl") || strings.Contains(mime, "json") || strings.Contains(mime, "xml") || app == "music" && strings.HasPrefix(mime, "video/") || app == "cinema" && strings.HasPrefix(mime, "audio/") {
		return 0, youtubeError("format")
	}
	bound := limit
	if res.ContentLength > 0 {
		bound = res.ContentLength
	}
	reader := io.LimitReader(res.Body, bound+1)
	buf := make([]byte, appChunk)
	var size int64
	for {
		n, e := io.ReadFull(reader, buf)
		if e != nil && e != io.ErrUnexpectedEOF && e != io.EOF {
			return 0, youtubeError("unavailable")
		}
		if size+int64(n) > bound {
			return 0, youtubeError("size")
		}
		if n > 0 {
			if size == 0 {
				head := buf[:min(n, 4096)]
				if app == "cinema" && cinemaType("video", head, bound) == "" {
					return 0, youtubeError("format")
				}
				if app == "music" && len(head) < 5 {
					return 0, youtubeError("format")
				}
				if app == "music" && string(head[:3]) != "ID3" && cinemaType("audio", head, bound) == "" && !(len(head) > 12 && string(head[4:8]) == "ftyp") {
					return 0, youtubeError("format")
				}
			}
			if err := store(buf[:n], size); err != nil {
				return 0, err
			}
			size += int64(n)
		}
		if e != nil {
			break
		}
	}
	if size == 0 || res.ContentLength >= 0 && size != res.ContentLength {
		return 0, youtubeError("unavailable")
	}
	return size, nil
}

// The server filesystem may be read-only. Use a session-local PostgreSQL
// staging table, sealed per chunk, without holding quota locks or a database
// transaction while waiting on an external origin.
type directReader struct {
	ctx  context.Context
	tx   *sql.Tx
	task *youtubeTask
	part int64
}

func (r *directReader) Read(p []byte) (int, error) {
	var encrypted []byte
	if e := r.tx.QueryRowContext(r.ctx, "SELECT data FROM pg_temp.direct_parts WHERE part=$1", r.part).Scan(&encrypted); e != nil {
		return 0, e
	}
	data, e := r.task.crypt(fileAAD("direct/"+r.task.id, r.part), encrypted, false)
	if e != nil {
		return 0, e
	}
	if len(data) != len(p) {
		return 0, io.ErrUnexpectedEOF
	}
	r.part++
	return copy(p, data), nil
}

type directFetch func(context.Context, podcastOrigin, http.Header, func(*http.Response) error) error

func (s *server) processDirect(ctx context.Context, t *youtubeTask, limit int64, fetch directFetch) error {
	if limit <= 0 {
		return youtubeError("quota")
	}
	conn, e := s.db.Conn(ctx)
	if e != nil {
		return e
	}
	defer conn.Close()
	if _, e = conn.ExecContext(ctx, "CREATE TEMP TABLE direct_parts(part bigint PRIMARY KEY,data bytea NOT NULL)"); e != nil {
		return e
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = conn.ExecContext(cleanup, "DROP TABLE IF EXISTS pg_temp.direct_parts")
	}()
	accept := "video/*"
	if t.app == "music" {
		accept = "audio/*"
	}
	headers := http.Header{"Accept": {accept}, "User-Agent": {"LifeOS Media Import"}}
	j := &t.job
	j.Bytes, j.TotalBytes, j.Rate = 0, 0, 0
	ctx, cancelRead := context.WithCancel(ctx)
	defer cancelRead()
	e = followDirect(ctx, t.app, j.Source, headers, fetch, func(res *http.Response) error {
		idle := time.AfterFunc(90*time.Second, cancelRead)
		defer idle.Stop()
		last := time.Now()
		var previous int64
		j.TotalBytes = max(0, res.ContentLength)
		size, err := readDirectMedia(t.app, res, limit, func(part []byte, offset int64) error {
			idle.Reset(90 * time.Second)
			n := offset / appChunk
			data, err := t.crypt(fileAAD("direct/"+t.id, n), part, true)
			if err != nil {
				return err
			}
			if _, err = conn.ExecContext(ctx, "INSERT INTO pg_temp.direct_parts VALUES($1,$2)", n, data); err != nil {
				return err
			}
			j.Bytes = offset + int64(len(part))
			if elapsed := time.Since(last); elapsed >= 2*time.Second || j.Bytes == j.TotalBytes {
				j.Rate = int(float64(j.Bytes-previous) / elapsed.Seconds())
				previous, last = j.Bytes, time.Now()
				raw, err := t.seal()
				if err != nil {
					return err
				}
				result, err := conn.ExecContext(ctx, "UPDATE media_imports SET payload=$3 WHERE id=$1 AND lease=$2 AND state='running'", t.id, t.lease, raw)
				if err != nil {
					return err
				}
				if changed, _ := result.RowsAffected(); changed != 1 {
					return context.Canceled
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		j.Bytes, j.TotalBytes, j.Rate = size, size, 0
		return nil
	})
	if e != nil {
		var reason youtubeError
		if errors.As(e, &reason) {
			return e
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return youtubeError("unavailable")
	}
	tx, e := conn.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	a, e := t.access(ctx, tx)
	if e != nil {
		return e
	}
	response := &http.Response{ContentLength: j.Bytes, Body: io.NopCloser(&directReader{ctx: ctx, tx: tx, task: t})}
	meta := youtubeMeta{Title: j.Title, direct: true, explicit: j.ExplicitTitle, concealed: t.concealed}
	var id string
	if t.app == "music" {
		id, e = importSong(a, meta, response)
	} else {
		id, e = importVideo(a, meta, response)
	}
	if e != nil {
		var p problem
		if errors.As(e, &p) && (p.code == 415 || p.code == 400) {
			return youtubeError("format")
		}
		return e
	}
	j.Items[0] = id
	j.Source = ""
	j.advance()
	return t.publish(ctx, tx)
}

const directQueueLimit = 100

// Called with the per-owner queue lock held. Report positions only. Source
// links (including signed query strings) stay inside individually sealed jobs.
func queueDirectBatch(a appRequest, t youtubeTask, links []string, active int) (any, error) {
	if len(links) == 0 || len(links) > directQueueLimit {
		return nil, bad("Paste between 1 and 100 links at a time")
	}
	seen := make(map[string]bool)
	rejected := []int{}
	accepted := 0
	full := false
	for i, raw := range links {
		raw = strings.TrimSpace(raw)
		if seen[raw] {
			continue
		}
		seen[raw] = true
		j, err := directMediaJob(a.App, youtubeInput{URL: raw})
		if err != nil {
			rejected = append(rejected, i)
			continue
		}
		if active+accepted >= directQueueLimit {
			full = true
			rejected = append(rejected, i)
			continue
		}
		if accepted == 0 {
			if err = pruneImports(a, t.concealed); err != nil {
				return nil, err
			}
		}
		if _, err = enqueueImport(a, t, j); err != nil {
			return nil, err
		}
		accepted++
	}
	return fields{"accepted": accepted, "rejected": rejected, "full": full}, nil
}
