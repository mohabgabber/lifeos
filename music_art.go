package main

import (
	"bytes"
	"context"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"strings"
	"time"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// Only the server sees the publisher URL. Keep one encrypted, display-sized
// cover for each owned show. A replaced URL invalidates the previous bytes.
var podcastScalers = make(chan struct{}, 2)

func compactPodcastCover(ctx context.Context, raw []byte) ([]byte, error) {
	select {
	case podcastScalers <- struct{}{}:
		defer func() { <-podcastScalers }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	cfg, kind, e := image.DecodeConfig(bytes.NewReader(raw))
	if e != nil || cfg.Width <= 0 || cfg.Height <= 0 || max(cfg.Width, cfg.Height) > 10000 || int64(cfg.Width)*int64(cfg.Height) > 24000000 {
		return nil, podcastUnavailable
	}
	long := max(cfg.Width, cfg.Height)
	if long <= 512 && kind == "jpeg" && len(raw) < 128<<10 {
		return raw, nil
	}
	src, _, e := image.Decode(bytes.NewReader(raw))
	if e != nil {
		return nil, podcastUnavailable
	}
	d := min(long, 512)
	dst := image.NewRGBA(image.Rect(0, 0, max(1, cfg.Width*d/long), max(1, cfg.Height*d/long)))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	var b bytes.Buffer
	e = jpeg.Encode(&b, dst, &jpeg.Options{Quality: 85})
	return b.Bytes(), e
}

func (s *server) podcastCover(w http.ResponseWriter, r *http.Request, token, key, url string) error {
	ctx, cancel := context.WithTimeout(r.Context(), 24*time.Second)
	defer cancel()
	var owner, id string
	if e := s.db.QueryRowContext(ctx, "SELECT i.owner,i.id"+podcastACL+" AND i.kind='feed'", token, key).Scan(&owner, &id); e != nil {
		return missing
	}
	scope := "show-cover/" + id + "/" + digest(url)
	var sealed []byte
	var data []byte
	mime := "image/jpeg"
	if s.db.QueryRowContext(ctx, "SELECT cover FROM lifeos_show_cover WHERE owner=$1 AND item=$2", owner, id).Scan(&sealed) == nil {
		data, _ = appSeal("music", owner, scope, sealed, false)
		if len(data) > 0 && !bytes.HasPrefix(data, []byte{0xff, 0xd8}) {
			mime = "image/avif"
		}
	}
	if len(data) == 0 {
		err := podcastRead(ctx, podcastOrigin{URL: url}, http.Header{"Accept": {"image/*"}}, func(res *http.Response) error {
			if res.StatusCode != http.StatusOK || res.ContentLength > 10<<20 {
				return podcastUnavailable
			}
			raw, e := io.ReadAll(io.LimitReader(res.Body, (10<<20)+1))
			if e != nil || len(raw) > 10<<20 {
				return podcastUnavailable
			}
			// Preserve AVIF on clients which can decode it natively.
			if strings.EqualFold(strings.TrimSpace(strings.Split(res.Header.Get("Content-Type"), ";")[0]), "image/avif") {
				mime = "image/avif"
				data = raw
				return nil
			}
			data, e = compactPodcastCover(ctx, raw)
			return e
		})
		if err != nil {
			return err
		}
		if len(data) > 0 {
			if packed, e := appSeal("music", owner, scope, data, true); e == nil {
				_, _ = s.db.ExecContext(ctx, "INSERT INTO lifeos_show_cover(owner,item,cover) VALUES($1,$2,$3) ON CONFLICT(item) DO UPDATE SET cover=excluded.cover WHERE lifeos_show_cover.owner=excluded.owner", owner, id, packed)
			}
		}
	}
	// Recheck the ticket after a potentially slow publisher request.
	res := &http.Response{StatusCode: 200, ContentLength: int64(len(data)), Body: io.NopCloser(bytes.NewReader(data)), Header: http.Header{"Content-Type": {mime}}}
	return relayPodcast(w, r, res, true, func() bool {
		var valid bool
		return s.db.QueryRowContext(ctx, "SELECT true"+podcastACL+" AND i.id=$3", token, key, id).Scan(&valid) == nil && valid
	})
}
