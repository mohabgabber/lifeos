package service

import (
	"bytes"
	"context"
	"io"
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	"net/http"
	"strings"
	"time"
)

func PodcastCover(s *platform.Server, w http.ResponseWriter, r *http.Request, token, key, url string) error {
	ctx, cancel := context.WithTimeout(r.Context(), 24*time.Second)
	defer cancel()
	var owner, id string
	if e := s.Db.QueryRowContext(ctx, "SELECT i.owner,i.id"+musicmodel.PodcastACL+" AND i.kind='feed'", token, key).Scan(&owner, &id); e != nil {
		return platform.Missing
	}
	scope := "show-cover/" + id + "/" + platform.Digest(url)
	var sealed []byte
	var data []byte
	mime := "image/jpeg"
	if s.Db.QueryRowContext(ctx, "SELECT cover FROM lifeos_show_cover WHERE owner=$1 AND item=$2", owner, id).Scan(&sealed) == nil {
		data, _ = platform.AppSeal("music", owner, scope, sealed, false)
		if len(data) > 0 && !bytes.HasPrefix(data, []byte{0xff, 0xd8}) {
			mime = "image/avif"
		}
	}
	if len(data) == 0 {
		err := PodcastRead(ctx, musicmodel.PodcastOrigin{URL: url}, http.Header{"Accept": {"image/*"}}, func(res *http.Response) error {
			if res.StatusCode != http.StatusOK || res.ContentLength > 10<<20 {
				return musicmodel.PodcastUnavailable
			}
			raw, e := io.ReadAll(io.LimitReader(res.Body, (10<<20)+1))
			if e != nil || len(raw) > 10<<20 {
				return musicmodel.PodcastUnavailable
			}
			// Preserve AVIF on clients which can decode it natively.
			if strings.EqualFold(strings.TrimSpace(strings.Split(res.Header.Get("Content-Type"), ";")[0]), "image/avif") {
				mime = "image/avif"
				data = raw
				return nil
			}
			data, e = musicmodel.CompactPodcastCover(ctx, raw)
			return e
		})
		if err != nil {
			return err
		}
		if len(data) > 0 {
			if packed, e := platform.AppSeal("music", owner, scope, data, true); e == nil {
				_, _ = s.Db.ExecContext(ctx, "INSERT INTO lifeos_show_cover(owner,item,cover) VALUES($1,$2,$3) ON CONFLICT(item) DO UPDATE SET cover=excluded.cover WHERE lifeos_show_cover.owner=excluded.owner", owner, id, packed)
			}
		}
	}
	// Recheck the ticket after a potentially slow publisher request.
	res := &http.Response{StatusCode: 200, ContentLength: int64(len(data)), Body: io.NopCloser(bytes.NewReader(data)), Header: http.Header{"Content-Type": {mime}}}
	return musicmodel.RelayPodcast(w, r, res, true, func() bool {
		var valid bool
		return s.Db.QueryRowContext(ctx, "SELECT true"+musicmodel.PodcastACL+" AND i.id=$3", token, key, id).Scan(&valid) == nil && valid
	})
}
