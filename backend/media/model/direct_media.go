package model

import (
	"context"
	"database/sql"
	"io"
	cinemamodel "lifeos/backend/cinema/model"
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	"net/http"
	"net/netip"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Direct URLs never cross the YouTube worker boundary. Only the sealed queue
// entry retains the original URL for retries, and only until publication.
func DirectMediaJob(app string, in YoutubeInput) (youtubeJob, error) {
	raw := strings.TrimSpace(in.URL)
	u, e := musicmodel.PodcastURL(raw)
	invalid := platform.Bad("Use a direct public HTTPS file link without login credentials")
	if e != nil || strings.ContainsAny(raw, "\\#\r\n\t ") || strings.HasSuffix(u.Host, ":") || strings.HasSuffix(strings.ToLower(u.Hostname()), ".localhost") {
		return youtubeJob{}, invalid
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil && !PublicMediaIP(ip) {
		return youtubeJob{}, invalid
	}
	title := strings.TrimSpace(in.Title)
	if len(title) > 512 || utf8.RuneCountInString(title) > 200 || strings.IndexFunc(title, unicode.IsControl) >= 0 {
		return youtubeJob{}, platform.Bad("Use a shorter media title without control characters")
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
func CinemaTransferSize(quota int) int64 {
	if quota == 0 {
		return 16 << 30
	}
	return min(int64(quota)<<20, 16<<30)
}

func DirectMediaLimit(a platform.AppRequest) (int64, error) {
	if a.App == "cinema" && a.Quota == 0 {
		return CinemaTransferSize(0), nil
	}
	limit := int64(16) << 30
	query := "SELECT coalesce(sum(bytes),0),coalesce(sum(bytes) FILTER(WHERE owner=$1),0) FROM cinema_storage"
	if a.App == "music" {
		limit = 1 << 30
		query = "SELECT coalesce(sum(total),0),coalesce(sum(total) FILTER(WHERE owner=$1),0) FROM lifeos_file WHERE app='music'"
	}
	var used, total int64
	if e := a.Tx.QueryRowContext(a.Ctx, query, a.ID).Scan(&total, &used); e != nil {
		return 0, e
	}
	if a.App == "cinema" {
		return min(limit, (int64(a.Quota)<<20)-used), nil
	}
	mb, ok := platform.StorageLimitMB(a.Ctx, a.Tx, a.App)
	if !ok {
		return 0, YoutubeError("quota")
	}
	return min(limit, (int64(a.Quota)<<20)-used, (mb<<20)-total), nil
}

// Bound both known-size and chunked responses. Never accept a partial response,
// playlist, login page or a filename/content type as proof of media.
func ReadDirectMedia(app string, res *http.Response, limit int64, store func([]byte, int64) error) (int64, error) {
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Range") != "" || res.Header.Get("Content-Encoding") != "" {
		return 0, YoutubeError("unavailable")
	}
	if res.ContentLength == 0 || res.ContentLength > limit || limit < 1 {
		return 0, YoutubeError("size")
	}
	mime, _, _ := strings.Cut(strings.ToLower(res.Header.Get("Content-Type")), ";")
	if strings.HasPrefix(mime, "text/") || strings.Contains(mime, "mpegurl") || strings.Contains(mime, "json") || strings.Contains(mime, "xml") || app == "music" && strings.HasPrefix(mime, "video/") || app == "cinema" && strings.HasPrefix(mime, "audio/") {
		return 0, YoutubeError("format")
	}
	bound := limit
	if res.ContentLength > 0 {
		bound = res.ContentLength
	}
	reader := io.LimitReader(res.Body, bound+1)
	buf := make([]byte, platform.AppChunk)
	var size int64
	for {
		n, e := io.ReadFull(reader, buf)
		if e != nil && e != io.ErrUnexpectedEOF && e != io.EOF {
			return 0, YoutubeError("unavailable")
		}
		if size+int64(n) > bound {
			return 0, YoutubeError("size")
		}
		if n > 0 {
			if size == 0 {
				head := buf[:min(n, 4096)]
				if app == "cinema" && cinemamodel.CinemaType("video", head, bound) == "" {
					return 0, YoutubeError("format")
				}
				if app == "music" && len(head) < 5 {
					return 0, YoutubeError("format")
				}
				if app == "music" && string(head[:3]) != "ID3" && cinemamodel.CinemaType("audio", head, bound) == "" && !(len(head) > 12 && string(head[4:8]) == "ftyp") {
					return 0, YoutubeError("format")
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
		return 0, YoutubeError("unavailable")
	}
	return size, nil
}

// The server filesystem may be read-only. Use a session-local PostgreSQL
// staging table, sealed per chunk, without holding quota locks or a database
// transaction while waiting on an external origin.
type DirectReader struct {
	Ctx  context.Context `json:"-"`
	Tx   *sql.Tx         `json:"-"`
	Task *YoutubeTask    `json:"-"`
	part int64
}

func (r *DirectReader) Read(p []byte) (int, error) {
	var encrypted []byte
	if e := r.Tx.QueryRowContext(r.Ctx, "SELECT data FROM pg_temp.direct_parts WHERE part=$1", r.part).Scan(&encrypted); e != nil {
		return 0, e
	}
	data, e := r.Task.Crypt(platform.FileAAD("direct/"+r.Task.Id, r.part), encrypted, false)
	if e != nil {
		return 0, e
	}
	if len(data) != len(p) {
		return 0, io.ErrUnexpectedEOF
	}
	r.part++
	return copy(p, data), nil
}

type DirectFetch func(context.Context, musicmodel.PodcastOrigin, http.Header, func(*http.Response) error) error

const directQueueLimit = 100

// Called with the per-owner queue lock held. Report positions only. Source
// links (including signed query strings) stay inside individually sealed jobs.
func queueDirectBatch(a platform.AppRequest, t YoutubeTask, links []string, active int) (any, error) {
	if len(links) == 0 || len(links) > directQueueLimit {
		return nil, platform.Bad("Paste between 1 and 100 links at a time")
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
		j, err := DirectMediaJob(a.App, YoutubeInput{URL: raw})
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
			if err = pruneImports(a, t.Concealed); err != nil {
				return nil, err
			}
		}
		if _, err = enqueueImport(a, t, j); err != nil {
			return nil, err
		}
		accepted++
	}
	return platform.Fields{"accepted": accepted, "rejected": rejected, "full": full}, nil
}
