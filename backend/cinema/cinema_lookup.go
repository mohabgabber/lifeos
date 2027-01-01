package cinema

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"io"
	cinemamodel "lifeos/backend/cinema/model"
	healthmodel "lifeos/backend/health/model"
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	musicservice "lifeos/backend/music/service"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func readCatalog(ctx context.Context, raw string, limit int64) ([]byte, error) {
	var data []byte
	accept := "application/json"
	if strings.HasPrefix(raw, "https://images.metahub.space/") || strings.HasPrefix(raw, "https://episodes.metahub.space/") {
		accept = "image/*"
	}
	err := musicservice.PodcastRead(ctx, musicmodel.PodcastOrigin{URL: raw}, http.Header{"User-Agent": {"LifeOS Cinema"}, "Accept": {accept}}, func(r *http.Response) error {
		if r.StatusCode != http.StatusOK || r.ContentLength > limit {
			return cinemamodel.CatalogDown
		}
		b, e := io.ReadAll(io.LimitReader(r.Body, limit+1))
		if e != nil || int64(len(b)) > limit {
			return cinemamodel.CatalogDown
		}
		data = b
		return nil
	})
	return data, err
}

func CatalogPhoto(data []byte) ([]byte, error) {
	cfg, format, e := image.DecodeConfig(bytes.NewReader(data))
	if e != nil || (format != "jpeg" && format != "webp" && format != "png") || cfg.Width < 60 || cfg.Height < 90 || cfg.Width > 2048 || cfg.Height > 3072 || cfg.Width*cfg.Height > 4000000 {
		return nil, cinemamodel.CatalogDown
	}
	img, actual, e := image.Decode(bytes.NewReader(data))
	if e != nil || actual != format || img.Bounds().Dx() != cfg.Width || img.Bounds().Dy() != cfg.Height {
		return nil, cinemamodel.CatalogDown
	}
	photo, e := healthmodel.ProgressJPEG(img, 1, 880)
	if e != nil || len(photo) > 512<<10 {
		return nil, cinemamodel.CatalogDown
	}
	return photo, nil
}

func fetchCatalog(ctx context.Context, q cinemamodel.CinemaQuery, read platform.CatalogReader) (cinemamodel.CinemaMatch, error) {
	var result cinemamodel.CinemaMatch
	if q.Name == "" {
		return result, nil
	}
	const api = "https://v3-cinemeta.strem.io/"
	raw, e := read(ctx, api+"catalog/"+q.Kind+"/top/search="+url.PathEscape(q.Name)+".json", 2<<20)
	var search struct {
		Metas []cinemamodel.CatalogEntry `json:"metas"`
	}
	if e != nil || json.Unmarshal(raw, &search) != nil || search.Metas == nil {
		return result, cinemamodel.CatalogDown
	}
	ids := []string{}
	seen := map[string]bool{}
	for _, m := range search.Metas {
		if q.Matches(m) && !seen[m.ID] {
			ids = append(ids, m.ID)
			seen[m.ID] = true
		}
	}
	if len(ids) > 5 || (len(ids) > 1 && q.Region == "") {
		return result, nil
	}
	var match cinemamodel.CatalogEntry
	for _, id := range ids {
		var details struct {
			Meta cinemamodel.CatalogEntry `json:"meta"`
		}
		raw, e = read(ctx, api+"meta/"+q.Kind+"/"+id+".json", 4<<20)
		if e != nil || json.Unmarshal(raw, &details) != nil || details.Meta.ID != id {
			return result, cinemamodel.CatalogDown
		}
		m := details.Meta
		if !q.Matches(m) || q.Region != "" && !strings.Contains(strings.ToLower(m.Country), q.Region) {
			continue
		}
		if match.ID != "" {
			return result, nil
		}
		match = m
	}
	if match.ID == "" {
		return result, nil
	}
	result.IMDb = match.ID
	cinemamodel.CatalogCredits(match, &result)
	if q.Kind == "series" {
		result.Episodes = map[string]cinemamodel.CatalogEpisode{}
		for _, ep := range match.Videos {
			if ep.Season < 0 || ep.Episode <= 0 || len(result.Episodes) >= 3500 {
				continue
			}
			ep.Name = cinemamodel.BoundedTitle(ep.Name, 150)
			ep.Overview = cinemamodel.BoundedTitle(ep.Overview, 700)
			result.Episodes[strconv.Itoa(ep.Season)+"/"+strconv.Itoa(ep.Episode)] = ep
		}
	}
	if strings.TrimSpace(match.Description) != "" {
		result.Description = cinemamodel.BoundedTitle(strings.Join(strings.Fields(match.Description), " "), 3000)
	}
	// Do not follow a URL provided by an untrusted search result.
	raw, e = read(ctx, "https://images.metahub.space/poster/medium/"+match.ID+"/img", 3<<20)
	if e != nil {
		return result, cinemamodel.CatalogDown
	}
	result.Image, e = CatalogPhoto(raw)
	return result, e
}

func cachedCatalog(s *platform.Server, ctx context.Context, owner string, q cinemamodel.CinemaQuery) (cinemamodel.CinemaMatch, error) {
	var empty cinemamodel.CinemaMatch
	raw, _ := json.Marshal(q)
	mac, e := cinemamodel.CinemaMAC(owner, "catalog", string(raw))
	if e != nil {
		return empty, e
	}
	key := hex.EncodeToString(mac)
	var data []byte
	var fresh bool
	var old cinemamodel.CinemaMatch
	e = s.Db.QueryRowContext(ctx, "SELECT payload,expires>now() FROM cinema_catalog_cache WHERE owner=$1 AND key=$2", owner, key).Scan(&data, &fresh)
	if e == nil {
		plain, err := cinemamodel.CinemaCrypt(owner, false, "catalog/"+key, data, false)
		if err == nil && json.Unmarshal(plain, &old) == nil && fresh && (old.IMDb != "" || len(old.Image) == 0 && old.Description == "") {
			return old, nil
		}
	} else if !errors.Is(e, sql.ErrNoRows) {
		return empty, e
	}

	res := cinemamodel.CatalogCalls.DoChan(key, func() (any, error) {
		// One slow provider must not hold a database transaction or exhaust the
		// server's media workers. Coalesce requests from the two clients.
		work, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
		defer cancel()
		select {
		case cinemamodel.CatalogSlots <- struct{}{}:
			defer func() { <-cinemamodel.CatalogSlots }()
		case <-work.Done():
			return old, nil
		}
		lookup := s.CatalogRead
		if lookup == nil {
			lookup = readCatalog
		}
		readCtx, stop := context.WithTimeout(work, 11*time.Second)
		defer stop()
		hit, err := fetchCatalog(readCtx, q, lookup)
		ttl := 30 * 24 * 60
		if err != nil {
			if len(old.Image) > 0 && old.IMDb != "" || hit.IMDb == "" {
				hit = old
			}
			ttl = 15
		} else if len(hit.Image) == 0 && hit.Description == "" {
			ttl = 24 * 60
		}
		plain, _ := json.Marshal(hit)
		sealed, err := cinemamodel.CinemaCrypt(owner, false, "catalog/"+key, plain, true)
		if err != nil {
			return empty, err
		}
		if _, err = s.Db.ExecContext(work, `INSERT INTO cinema_catalog_cache(owner,key,payload,expires)
 VALUES($1,$2,$3,now()+$4::integer*interval '1 minute')
 ON CONFLICT(owner,key) DO UPDATE SET payload=excluded.payload,expires=excluded.expires,updated=now()`, owner, key, sealed, ttl); err != nil {
			return hit, nil
		}
		// Evict older results beyond 64 MiB or 512 entries per member, including
		// negative matches. Cache space is separate from uploaded originals.
		_, _ = s.Db.ExecContext(work, `DELETE FROM cinema_catalog_cache WHERE owner=$1 AND key IN(
 SELECT key FROM (SELECT key,row_number() OVER w AS pos,sum(octet_length(payload)) OVER w AS bytes
 FROM cinema_catalog_cache WHERE owner=$1 WINDOW w AS (ORDER BY updated DESC,key)) t
 WHERE pos>512 OR bytes>67108864)`, owner)
		return hit, nil
	})
	select {
	case <-ctx.Done():
		return empty, ctx.Err()
	case r := <-res:
		if r.Err != nil {
			return empty, r.Err
		}
		return r.Val.(cinemamodel.CinemaMatch), nil
	}
}

func catalogRequest(ctx context.Context, tx *sql.Tx, a cinemamodel.CinemaActor, in CinemaInput) (cinemamodel.CinemaQuery, error) {
	var empty cinemamodel.CinemaQuery
	if a.Hidden() || a.Restricted || a.Age < 18 {
		return empty, platform.Forbidden
	}
	x, e := cinemamodel.CinemaOne(ctx, tx, a, in.ID, false)
	if e != nil {
		return empty, e
	}
	if x.State != "ready" || x.Purpose != "video" {
		return empty, platform.Missing
	}
	if x.Owned && in.Collection.ID == "" {
		q, _, _, e := cinemamodel.ScreenLookup(ctx, tx, a, x)
		return q, e
	}
	// Sharing a file permits this member to watch it. Only use its owner's
	// grouping here to reject personal recordings, never to build a search.
	owner := a
	owner.ID = x.Owner
	layout, e := cinemamodel.ReadLayout(ctx, tx, owner)
	if e != nil || !cinemamodel.CinemaLookupEligible(a, x, layout) {
		return empty, e
	}
	var group string
	if in.Collection.ID != "" {
		if !x.Owned {
			return empty, platform.Missing
		}
		var sealed []byte
		e = tx.QueryRowContext(ctx, `SELECT c.name FROM cinema_collections c JOIN cinema_collection_items i ON i.collection=c.id
 WHERE c.owner=$1 AND c.id=$2 AND i.item=$3`, a.ID, in.Collection.ID, x.ID).Scan(&sealed)
		if errors.Is(e, sql.ErrNoRows) {
			return empty, platform.Missing
		}
		if e != nil {
			return empty, e
		}
		raw, e := cinemamodel.CinemaCrypt(a.ID, false, "collection/"+in.Collection.ID, sealed, false)
		if e != nil {
			return empty, e
		}
		group = string(raw)
	}
	return cinemamodel.ParseCinemaQuery(x.Metadata, group), nil
}

func lookupCinema(s *platform.Server, r *http.Request, tx *sql.Tx, a cinemamodel.CinemaActor, in CinemaInput) (any, error) {
	ctx := r.Context()
	q, e := catalogRequest(ctx, tx, a, in)
	if e != nil {
		return nil, e
	}
	if q.Name == "" || platform.Env("LIFEOS_CINEMA_CATALOG", "on") == "off" {
		return cinemamodel.CinemaMatch{}, nil
	}
	if e = tx.Rollback(); e != nil {
		return nil, e
	}
	hit, e := cachedCatalog(s, ctx, a.ID, q)
	if e != nil {
		return nil, e
	}
	var slot cinemamodel.CinemaSlot
	if in.Artwork == "episode" || in.Artwork == "wide" {
		if cinemamodel.CatalogID.MatchString(hit.IMDb) {
			src := "https://images.metahub.space/background/medium/" + hit.IMDb + "/img"
			if in.Artwork == "episode" && q.Kind == "series" {
				slot = in.Shelf.Slots[in.ID]
				if slot.Season < 0 || slot.Season > 9999 || slot.Episode <= 0 || slot.Episode > 99999 {
					return nil, platform.Missing
				}
				key := strconv.Itoa(slot.Season) + "/" + strconv.Itoa(slot.Episode)
				ep, ok := hit.Episodes[key]
				if !ok {
					src = ""
				} else {
					hit.Description = ep.Overview
					src = "https://episodes.metahub.space/" + hit.IMDb + "/" + key + "/w780.jpg"
				}
			}
			if src != "" {
				if image, e := catalogArtwork(s, ctx, a.ID, src); e == nil {
					hit.Image = image
				}
			}
		}
	}
	hit.Episodes = nil
	// Recheck session, app lock, sharing, age and title after network I/O.
	check, e := s.Db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer check.Rollback()
	member, e := cinemamodel.CinemaMember(ctx, check, r)
	if e != nil {
		return nil, e
	}
	if a.ID != member.ID {
		return nil, platform.Forbidden
	}
	if e = member.Authorize(ctx, check, ""); e != nil {
		return nil, e
	}
	current, e := catalogRequest(ctx, check, member, in)
	if e != nil {
		return nil, e
	}
	if current != q {
		return nil, platform.Missing
	}
	return hit, nil
}

func catalogArtwork(s *platform.Server, ctx context.Context, owner, src string) ([]byte, error) {
	mac, e := cinemamodel.CinemaMAC(owner, "catalog-art", src)
	if e != nil {
		return nil, e
	}
	k := hex.EncodeToString(mac)
	var sealed []byte
	if s.Db.QueryRowContext(ctx, `SELECT payload FROM cinema_catalog_cache WHERE owner=$1 AND key=$2 AND expires>now()`, owner, k).Scan(&sealed) == nil {
		return cinemamodel.CinemaCrypt(owner, false, "catalog-art/"+k, sealed, false)
	}
	select {
	case cinemamodel.CatalogSlots <- struct{}{}:
		defer func() { <-cinemamodel.CatalogSlots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	short, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	read := s.CatalogRead
	if read == nil {
		read = readCatalog
	}
	raw, e := read(short, src, 3<<20)
	if e != nil {
		return nil, e
	}
	img, e := CatalogPhoto(raw)
	if e != nil {
		return nil, e
	}
	sealed, e = cinemamodel.CinemaCrypt(owner, false, "catalog-art/"+k, img, true)
	if e != nil {
		return nil, e
	}
	_, _ = s.Db.ExecContext(ctx, `INSERT INTO cinema_catalog_cache(owner,key,payload,expires) SELECT $1,$2,$3,now()+interval '30 days' WHERE (SELECT coalesce(sum(octet_length(payload)),0) FROM cinema_catalog_cache WHERE owner=$1)<67108864 ON CONFLICT(owner,key) DO UPDATE SET payload=excluded.payload,expires=excluded.expires,updated=now()`, owner, k, sealed)
	return img, nil
}
