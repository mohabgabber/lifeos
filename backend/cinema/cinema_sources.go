package cinema

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	cinemamodel "lifeos/backend/cinema/model"
	"lifeos/backend/internal/platform"
	mediamodel "lifeos/backend/media/model"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
)

func cinemaRemote(ctx context.Context, src cinemamodel.CinemaSource, raw string, start int64, read bool) (cinemamodel.CinemaCandidate, []byte, error) {
	var item cinemamodel.CinemaCandidate
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" || !strings.EqualFold(u.Host, src.Host) || len(raw) > 2048 || u.Path == "" {
		return item, nil, platform.Bad("Choose an HTTPS file on the approved host")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	unavailable := platform.Problem{Code: 502, Text: "The source must support stable byte ranges and provide a strong ETag"}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", src.Host)
	if err != nil || len(ips) == 0 {
		return item, nil, unavailable
	}
	for _, ip := range ips {
		if !mediamodel.PublicMediaIP(ip) {
			return item, nil, platform.Forbidden
		}
	}
	dial := net.Dialer{Timeout: 5 * time.Second}
	tr := &http.Transport{DisableCompression: true, DisableKeepAlives: true, MaxResponseHeaderBytes: 32768, DialContext: func(c context.Context, network, _ string) (net.Conn, error) {
		return dial.DialContext(c, "tcp", net.JoinHostPort(ips[0].String(), "443"))
	}}
	defer tr.CloseIdleConnections()
	client := http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	if err != nil {
		return item, nil, unavailable
	}
	end := start
	if read {
		end += cinemamodel.CinemaChunk - 1
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))
	res, err := client.Do(req)
	if err != nil {
		return item, nil, unavailable
	}
	defer res.Body.Close()
	var first, last, total int64
	_, err = fmt.Sscanf(res.Header.Get("Content-Range"), "bytes %d-%d/%d", &first, &last, &total)
	etag := res.Header.Get("ETag")
	if err != nil || res.StatusCode != 206 || total < 1 || first != start || last != min(end, total-1) || last < start || !strings.HasPrefix(etag, "\"") || res.Header.Get("Content-Encoding") != "" {
		return item, nil, unavailable
	}
	name := path.Base(u.Path)
	item = cinemamodel.CinemaCandidate{Path: raw, Title: strings.TrimSuffix(name, path.Ext(name)), Size: total, Fingerprint: platform.Digest(src.Name + "\x00" + u.Path + "\x00" + etag)}
	if !read {
		return item, nil, nil
	}
	buf, err := io.ReadAll(io.LimitReader(res.Body, cinemamodel.CinemaChunk+1))
	if err != nil || int64(len(buf)) != last-first+1 {
		return item, nil, unavailable
	}
	return item, buf, nil
}

func cinemaImport(ctx context.Context, tx *sql.Tx, a cinemamodel.CinemaActor, action string, in CinemaInput) (any, error) {
	sources := cinemamodel.PermittedSources(a)
	if dl := TransferFor(a); dl != nil && strings.HasPrefix(in.Source, cinemamodel.StagedPrefix) {
		extra, e := dl.sources(ctx, in.Source)
		if e != nil && action != "sources" {
			return nil, e
		}
		sources = append(sources, extra...)
	}
	if action == "sources" {
		list := []any{}
		for _, s := range sources {
			list = append(list, map[string]any{"name": s.Name, "host": s.Host})
		}
		return map[string]any{"sources": list}, nil
	}
	pos := slices.IndexFunc(sources, func(s cinemamodel.CinemaSource) bool { return s.Name == in.Source })
	if pos < 0 {
		return nil, platform.Forbidden
	}
	src := sources[pos]
	select {
	case cinemamodel.CinemaImportSlots <- struct{}{}:
		defer func() { <-cinemamodel.CinemaImportSlots }()
	default:
		return nil, platform.Problem{Code: 429, Text: "The import queue is full. Retry shortly."}
	}
	var candidates []cinemamodel.CinemaCandidate
	var part []byte
	var current int64
	var err error
	read := action == "pull" && in.ID != ""
	if read {
		err = tx.QueryRowContext(ctx, "SELECT received FROM cinema_objects WHERE id=$1 AND owner=$2 AND concealed=$3 AND state='pending' AND received<bytes", in.ID, a.ID, a.Hidden()).Scan(&current)
		if err != nil {
			return nil, err
		}
	}
	if src.Host != "" {
		var item cinemamodel.CinemaCandidate
		item, part, err = cinemaRemote(ctx, src, in.Path, current, read)
		if err != nil {
			return nil, err
		}
		candidates = []cinemamodel.CinemaCandidate{item}
	} else {
		root, e := os.OpenRoot(src.Mount)
		if e != nil {
			return nil, platform.Problem{Code: 503, Text: "This source is unavailable"}
		}
		defer root.Close()
		if in.Path == "" {
			in.Path = "."
		}
		if !fs.ValidPath(in.Path) || strings.ContainsAny(in.Path, ":\\") {
			return nil, platform.Bad("Use a relative path under this source")
		}
		if src.Selected != nil {
			if action == "preview" && in.Path != "." {
				return nil, platform.Bad("Preview all verified files together")
			}
			if action != "preview" && src.Selected[in.Path] == 0 {
				return nil, platform.Forbidden
			}
			for name, size := range src.Selected {
				if action != "preview" && in.Path != name {
					continue
				}
				if !slices.Contains([]string{".mp4", ".mkv", ".mov", ".webm", ".ogv", ".m4v", ".avi"}, strings.ToLower(path.Ext(name))) {
					continue
				}
				for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
					info, e := root.Lstat(dir)
					if e != nil || !info.IsDir() {
						return nil, platform.Missing
					}
				}
				info, e := root.Lstat(name)
				if e != nil || !info.Mode().IsRegular() || info.Size() != size {
					return nil, platform.Missing
				}
				if action == "preview" {
					candidates = append(candidates, cinemamodel.CinemaFile(src, name, info))
				}
			}
			if action != "preview" && !slices.Contains([]string{".mp4", ".mkv", ".mov", ".webm", ".ogv", ".m4v", ".avi"}, strings.ToLower(path.Ext(in.Path))) {
				return nil, platform.Forbidden
			}
		}
		if action == "preview" && src.Selected == nil {
			seen := 0
			err = fs.WalkDir(root.FS(), in.Path, func(name string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				seen++
				if seen > 4000 || len(candidates) >= 200 {
					return platform.Problem{Code: 413, Text: "Choose a smaller folder with at most 200 videos"}
				}
				if strings.HasPrefix(d.Name(), ".") && name != "." {
					if d.IsDir() {
						return fs.SkipDir
					}
					return nil
				}
				if !d.Type().IsRegular() || !slices.Contains([]string{".mp4", ".mkv", ".mov", ".webm", ".ogv", ".m4v", ".avi"}, strings.ToLower(path.Ext(name))) {
					return nil
				}
				info, e := d.Info()
				if e != nil {
					return e
				}
				if info.Mode().IsRegular() && info.Size() > 0 {
					candidates = append(candidates, cinemamodel.CinemaFile(src, name, info))
				}
				return nil
			})
			if err != nil {
				var p platform.Problem
				if errors.As(err, &p) {
					return nil, p
				}
				return nil, platform.Bad("This folder cannot be scanned")
			}
		} else if action != "preview" {
			info, e := root.Lstat(in.Path)
			if e != nil || !info.Mode().IsRegular() || current >= info.Size() {
				return nil, platform.Missing
			}
			item := cinemamodel.CinemaFile(src, in.Path, info)
			candidates = []cinemamodel.CinemaCandidate{item}
			if read {
				f, e := root.Open(in.Path)
				if e != nil {
					return nil, platform.Missing
				}
				defer f.Close()
				actual, e := f.Stat()
				if e != nil || !os.SameFile(info, actual) {
					return nil, platform.Missing
				}
				part = make([]byte, min(int64(cinemamodel.CinemaChunk), info.Size()-current))
				if _, e = f.ReadAt(part, current); e != nil {
					return nil, platform.Bad("Source changed. Preview this folder again.")
				}
			}
		}
	}
	for i, item := range candidates {
		key, e := cinemamodel.CinemaMAC(a.ID, "upload", item.Fingerprint+":"+strconv.FormatInt(item.Size, 10))
		if e != nil {
			return nil, e
		}
		fingerprint := fmt.Sprintf("%x", key)
		if action == "preview" {
			err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM cinema_objects WHERE owner=$1 AND concealed=$2 AND fingerprint=$3 AND state IN ('ready','removed'))`, a.ID, a.Hidden(), fingerprint).Scan(&candidates[i].Existing)
			if err != nil {
				return nil, err
			}
			continue
		}
		if item.Fingerprint != in.Fingerprint || item.Size != in.Size {
			return nil, platform.Problem{Code: 409, Text: "The original changed. Preview it again."}
		}
		if !read {
			in.Metadata = cinemamodel.CinemaMeta{Kind: "Film", Title: item.Title, Age: a.Age, Collection: in.Metadata.Collection}
			if src.Mount != "" && path.Dir(item.Path) != "." {
				in.Metadata.Folder = path.Dir(item.Path)
				if src.Selected != nil {
					_, in.Metadata.Folder, _ = strings.Cut(in.Metadata.Folder, "/")
				}
			}
			in.Purpose = "video"
			return CinemaBegin(ctx, tx, a, in)
		}
		var allowed bool
		if e = tx.QueryRowContext(ctx, "SELECT fingerprint=$2 AND purpose='video' FROM cinema_objects WHERE id=$1", in.ID, fingerprint).Scan(&allowed); e != nil {
			return nil, e
		}
		if !allowed {
			return nil, platform.Forbidden
		}
		return cinemamodel.CinemaWrite(ctx, tx, a, in.ID, current, part)
	}
	if candidates == nil {
		candidates = []cinemamodel.CinemaCandidate{}
	}
	return map[string]any{"items": candidates}, nil
}
