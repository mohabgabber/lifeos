package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Only an explicit operator mapping can introduce a mounted root or origin.
// Paths and URLs stay inside the authenticated request body, never job logs.
type cinemaSource struct {
	selected map[string]int64
	Name     string `json:"name"`
	Member   string `json:"member"`
	Mount    string `json:"mount"`
	Host     string `json:"host"`
}
type cinemaCandidate struct {
	Path        string `json:"path"`
	Title       string `json:"title"`
	Size        int64  `json:"size"`
	Fingerprint string `json:"fingerprint"`
	Existing    bool   `json:"existing"`
}

var cinemaImportSlots = make(chan struct{}, 2)

func permittedSources(a cinemaActor) []cinemaSource {
	var cfg []cinemaSource
	if a.Restricted || json.Unmarshal([]byte(os.Getenv("LIFEOS_CINEMA_SOURCES")), &cfg) != nil {
		return nil
	}
	var result []cinemaSource
	for _, src := range cfg {
		if src.Member != a.ID && !(a.Role == "owner" && src.Member == "owner") {
			continue
		}
		if (src.Mount == "") == (src.Host == "") || src.Name == "" || len(src.Name) > 80 || strings.HasPrefix(src.Name, stagedPrefix) {
			continue
		}
		if src.Mount != "" {
			if !filepath.IsAbs(src.Mount) || filepath.Clean(src.Mount) != src.Mount || filepath.Dir(src.Mount) == src.Mount {
				continue
			}
		} else if strings.ContainsAny(src.Host, "/:@?#*\\") || !strings.Contains(src.Host, ".") {
			continue
		}
		result = append(result, src)
	}
	return result
}

func cinemaRemote(ctx context.Context, src cinemaSource, raw string, start int64, read bool) (cinemaCandidate, []byte, error) {
	var item cinemaCandidate
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" || !strings.EqualFold(u.Host, src.Host) || len(raw) > 2048 || u.Path == "" {
		return item, nil, bad("Choose an HTTPS file on the approved host")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	unavailable := problem{502, "The source must support stable byte ranges and provide a strong ETag"}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", src.Host)
	if err != nil || len(ips) == 0 {
		return item, nil, unavailable
	}
	for _, ip := range ips {
		if !publicMediaIP(ip) {
			return item, nil, forbidden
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
		end += cinemaChunk - 1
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
	item = cinemaCandidate{Path: raw, Title: strings.TrimSuffix(name, path.Ext(name)), Size: total, Fingerprint: digest(src.Name + "\x00" + u.Path + "\x00" + etag)}
	if !read {
		return item, nil, nil
	}
	buf, err := io.ReadAll(io.LimitReader(res.Body, cinemaChunk+1))
	if err != nil || int64(len(buf)) != last-first+1 {
		return item, nil, unavailable
	}
	return item, buf, nil
}
func cinemaFile(src cinemaSource, name string, info fs.FileInfo) cinemaCandidate {
	title := strings.TrimSuffix(path.Base(name), path.Ext(name))
	return cinemaCandidate{Path: name, Title: title, Size: info.Size(), Fingerprint: digest(src.Name + "\x00" + name + "\x00" + strconv.FormatInt(info.ModTime().UnixNano(), 10))}
}
func cinemaImport(ctx context.Context, tx *sql.Tx, a cinemaActor, action string, in cinemaInput) (any, error) {
	sources := permittedSources(a)
	if dl := transferFor(a); dl != nil && strings.HasPrefix(in.Source, stagedPrefix) {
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
	pos := slices.IndexFunc(sources, func(s cinemaSource) bool { return s.Name == in.Source })
	if pos < 0 {
		return nil, forbidden
	}
	src := sources[pos]
	select {
	case cinemaImportSlots <- struct{}{}:
		defer func() { <-cinemaImportSlots }()
	default:
		return nil, problem{429, "The import queue is full. Retry shortly."}
	}
	var candidates []cinemaCandidate
	var part []byte
	var current int64
	var err error
	read := action == "pull" && in.ID != ""
	if read {
		err = tx.QueryRowContext(ctx, "SELECT received FROM cinema_objects WHERE id=$1 AND owner=$2 AND concealed=$3 AND state='pending' AND received<bytes", in.ID, a.ID, a.hidden()).Scan(&current)
		if err != nil {
			return nil, err
		}
	}
	if src.Host != "" {
		var item cinemaCandidate
		item, part, err = cinemaRemote(ctx, src, in.Path, current, read)
		if err != nil {
			return nil, err
		}
		candidates = []cinemaCandidate{item}
	} else {
		root, e := os.OpenRoot(src.Mount)
		if e != nil {
			return nil, problem{503, "This source is unavailable"}
		}
		defer root.Close()
		if in.Path == "" {
			in.Path = "."
		}
		if !fs.ValidPath(in.Path) || strings.ContainsAny(in.Path, ":\\") {
			return nil, bad("Use a relative path under this source")
		}
		if src.selected != nil {
			if action == "preview" && in.Path != "." {
				return nil, bad("Preview all verified files together")
			}
			if action != "preview" && src.selected[in.Path] == 0 {
				return nil, forbidden
			}
			for name, size := range src.selected {
				if action != "preview" && in.Path != name {
					continue
				}
				if !slices.Contains([]string{".mp4", ".mkv", ".mov", ".webm", ".ogv", ".m4v", ".avi"}, strings.ToLower(path.Ext(name))) {
					continue
				}
				for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
					info, e := root.Lstat(dir)
					if e != nil || !info.IsDir() {
						return nil, missing
					}
				}
				info, e := root.Lstat(name)
				if e != nil || !info.Mode().IsRegular() || info.Size() != size {
					return nil, missing
				}
				if action == "preview" {
					candidates = append(candidates, cinemaFile(src, name, info))
				}
			}
			if action != "preview" && !slices.Contains([]string{".mp4", ".mkv", ".mov", ".webm", ".ogv", ".m4v", ".avi"}, strings.ToLower(path.Ext(in.Path))) {
				return nil, forbidden
			}
		}
		if action == "preview" && src.selected == nil {
			seen := 0
			err = fs.WalkDir(root.FS(), in.Path, func(name string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				seen++
				if seen > 4000 || len(candidates) >= 200 {
					return problem{413, "Choose a smaller folder with at most 200 videos"}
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
					candidates = append(candidates, cinemaFile(src, name, info))
				}
				return nil
			})
			if err != nil {
				var p problem
				if errors.As(err, &p) {
					return nil, p
				}
				return nil, bad("This folder cannot be scanned")
			}
		} else if action != "preview" {
			info, e := root.Lstat(in.Path)
			if e != nil || !info.Mode().IsRegular() || current >= info.Size() {
				return nil, missing
			}
			item := cinemaFile(src, in.Path, info)
			candidates = []cinemaCandidate{item}
			if read {
				f, e := root.Open(in.Path)
				if e != nil {
					return nil, missing
				}
				defer f.Close()
				actual, e := f.Stat()
				if e != nil || !os.SameFile(info, actual) {
					return nil, missing
				}
				part = make([]byte, min(int64(cinemaChunk), info.Size()-current))
				if _, e = f.ReadAt(part, current); e != nil {
					return nil, bad("Source changed. Preview this folder again.")
				}
			}
		}
	}
	for i, item := range candidates {
		key, e := cinemaMAC(a.ID, "upload", item.Fingerprint+":"+strconv.FormatInt(item.Size, 10))
		if e != nil {
			return nil, e
		}
		fingerprint := fmt.Sprintf("%x", key)
		if action == "preview" {
			err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM cinema_objects WHERE owner=$1 AND concealed=$2 AND fingerprint=$3 AND state IN ('ready','removed'))`, a.ID, a.hidden(), fingerprint).Scan(&candidates[i].Existing)
			if err != nil {
				return nil, err
			}
			continue
		}
		if item.Fingerprint != in.Fingerprint || item.Size != in.Size {
			return nil, problem{409, "The original changed. Preview it again."}
		}
		if !read {
			in.Metadata = cinemaMeta{Kind: "Film", Title: item.Title, Age: a.age, Collection: in.Metadata.Collection}
			if src.Mount != "" && path.Dir(item.Path) != "." {
				in.Metadata.Folder = path.Dir(item.Path)
				if src.selected != nil {
					_, in.Metadata.Folder, _ = strings.Cut(in.Metadata.Folder, "/")
				}
			}
			in.Purpose = "video"
			return cinemaBegin(ctx, tx, a, in)
		}
		var allowed bool
		if e = tx.QueryRowContext(ctx, "SELECT fingerprint=$2 AND purpose='video' FROM cinema_objects WHERE id=$1", in.ID, fingerprint).Scan(&allowed); e != nil {
			return nil, e
		}
		if !allowed {
			return nil, forbidden
		}
		return cinemaWrite(ctx, tx, a, in.ID, current, part)
	}
	if candidates == nil {
		candidates = []cinemaCandidate{}
	}
	return map[string]any{"items": candidates}, nil
}
