package service

import (
	"context"
	"io"
	cinemamodel "lifeos/backend/cinema/model"
	musicmodel "lifeos/backend/music/model"
	"net/http"
)

func MusicCatalogRead(ctx context.Context, uri, accept string) ([]byte, error) {
	var data []byte
	err := PodcastRead(ctx, musicmodel.PodcastOrigin{URL: uri}, http.Header{"User-Agent": {"LifeOS/2.8.0"}, "Accept": {accept}}, func(r *http.Response) error {
		if r.StatusCode == 404 {
			return nil
		}
		if r.StatusCode != 200 {
			return cinemamodel.CatalogDown
		}
		b, e := io.ReadAll(io.LimitReader(r.Body, (3<<20)+1))
		if e != nil || len(b) > 3<<20 {
			return cinemamodel.CatalogDown
		}
		data = b
		return nil
	})
	return data, err
}
