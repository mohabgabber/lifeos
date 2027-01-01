package service

import (
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	"net/http"
)

func ServePodcast(s *platform.Server, w http.ResponseWriter, r *http.Request, token, key string) error {
	raw, art, err := musicmodel.PodcastSource(s, r.Context(), token, key)
	if err != nil {
		return err
	}
	if raw == "" {
		return platform.Missing
	}
	if art {
		return PodcastCover(s, w, r, token, key, raw)
	}
	var station string
	_ = s.Db.QueryRowContext(r.Context(), "SELECT i.id"+musicmodel.PodcastACL+" AND i.kind='station'", token, key).Scan(&station)
	headers := http.Header{"Accept": {"audio/*"}}
	if station != "" {
		headers.Set("Icy-MetaData", "1")
	} else if value := r.Header.Get("Range"); value != "" {
		if !musicmodel.PodcastRange.MatchString(value) {
			return platform.Bad("Request one byte range at a time")
		}
		headers.Set("Range", value)
	}
	return PodcastRead(r.Context(), musicmodel.PodcastOrigin{URL: raw}, headers, func(res *http.Response) error {
		if station != "" {
			if e := musicmodel.TuneRadio(res, station); e != nil {
				return e
			}
		}
		return musicmodel.RelayPodcast(w, r, res, art, func() bool {
			var ok bool
			return s.Db.QueryRowContext(r.Context(), "SELECT true"+musicmodel.PodcastACL, token, key).Scan(&ok) == nil && ok
		})
	})
}
