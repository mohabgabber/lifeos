package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	_ "golang.org/x/image/webp"
	"golang.org/x/sync/singleflight"
)

// Construct queries from authorized titles only. No upload paths, collection
// lists, playback data, cookies or user-supplied hosts go to the provider.
type cinemaQuery struct {
	Kind, Name, Region string
	Year               int
}
type cinemaMatch struct {
	Trailer  string                    `json:"trailer,omitempty"`
	Cast     string                    `json:"cast,omitempty"`
	Genres   string                    `json:"genres,omitempty"`
	Rating   string                    `json:"rating,omitempty"`
	IMDb     string                    `json:"imdb,omitempty"`
	Episodes map[string]catalogEpisode `json:"episodes,omitempty"`

	Description string `json:"description,omitempty"`
	Image       []byte `json:"image,omitempty"`
}

var (
	catalogYear     = regexp.MustCompile(`\b(?:18[89]|19\d|20\d)\d\b`)
	catalogRegion   = regexp.MustCompile(`(?i)\s*[(\[](US|USA|UK|GB|AU|CA)[)\]]\s*$`)
	catalogSeason   = regexp.MustCompile(`(?i)(?:^|[\s\[(-])(?:s\d{1,4}(?:\s*e\d+)?|\d{1,3}x\d+|season\s*\d+|complete(?:\s+series)?|episode\s*\d+)\b`)
	catalogRelease  = regexp.MustCompile(`(?i)\b(?:\d{3,4}[pi]|4k|uhd|hdr10?|bluray|blu[ -]ray|b[dr]rip|dvd(?:rip)?|hdtv|web[ -]?(dl|rip)|remux|x26[45]|h[ .]?26[45]|hevc|av1|aac|dts|atmos|extended cut|dual audio)\b`)
	catalogFilename = regexp.MustCompile(`(?i)^(?:img|vid|dsc|mov|pxl|screen ?recording|whatsapp|camera|untitled|recording|home video)(?:\W|\d|$)|(?:[A-Z]:[\\/]|https?:|@|[\\/]|\d{7,})`)
	catalogID       = regexp.MustCompile(`^tt[0-9]{7,12}$`)
)

func catalogName(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, text)
}
func parseCinemaQuery(m cinemaMeta, collection string) cinemaQuery {
	switch m.Kind {
	case "Film", "Series", "Episode", "Documentary":
	default:
		return cinemaQuery{}
	}
	name, kind := m.Title, "movie"
	_, episode := episodeInfo(name)
	if m.Kind == "Episode" || m.Kind == "Series" || m.Series != "" || episode > 0 || m.Episode > 0 {
		kind = "series"
		// Prefer the explicit series tag and parsed filename over a release group
		// or a generic folder name. Never look up an episode subtitle on its own.
		switch {
		case strings.TrimSpace(m.Series) != "":
			name = m.Series
		case seasonEpisode.MatchString(name):
			name = strings.TrimSpace(name[:seasonEpisode.FindStringIndex(name)[0]])
			if name == "" {
				name = collection
			}
		case m.Kind != "Series":
			name = collection
			if name == "" {
				name = m.Collection
			}
		}
	}
	name = strings.TrimSpace(strings.NewReplacer(".", " ", "_", " ").Replace(name))
	if catalogFilename.MatchString(name) || strings.ContainsAny(name, "\r\n") {
		return cinemaQuery{}
	}
	if kind == "series" {
		if i := catalogSeason.FindStringIndex(name); i != nil {
			name = name[:i[0]]
		}
	}
	if i := catalogRelease.FindStringIndex(name); i != nil {
		name = name[:i[0]]
	}
	name = strings.Trim(name, " \t-([")
	year := m.Year
	// A number can be part of a title, e.g. 1917 or 2001 A Space Odyssey.
	if i := catalogYear.FindStringIndex(name); i != nil && i[0] > 0 && strings.Trim(name[i[1]:], " )]-") == "" {
		if year == 0 {
			year, _ = strconv.Atoi(name[i[0]:i[1]])
		}
		name = strings.TrimRight(name[:i[0]], " -([")
	} else if strconv.Itoa(year) == name || strings.HasPrefix(name, strconv.Itoa(year)+" ") {
		year = 0
	}
	region := ""
	if v := catalogRegion.FindStringSubmatch(name); len(v) > 0 {
		region = strings.ToUpper(v[1])
		name = strings.TrimSuffix(name, v[0])
	}
	if region == "" {
		region = strings.ToUpper(strings.TrimSpace(m.Country))
	}
	switch region {
	case "USA", "US", "UNITED STATES", "UNITED STATES OF AMERICA":
		region = "united states"
	case "UK", "GB", "UNITED KINGDOM":
		region = "united kingdom"
	case "AU", "AUSTRALIA":
		region = "australia"
	case "CA", "CANADA":
		region = "canada"
	default:
		region = ""
	}
	name = strings.Join(strings.Fields(strings.Trim(name, " -[]()")), " ")
	if catalogName(name) == "" || len(name) > 180 {
		return cinemaQuery{}
	}
	return cinemaQuery{kind, name, region, year}
}

type catalogEpisode struct {
	Season   int    `json:"season"`
	Episode  int    `json:"episode"`
	Name     string `json:"name"`
	Overview string `json:"overview"`
}
type catalogEntry struct {
	TrailerStreams []struct {
		ID string `json:"ytId"`
	} `json:"trailerStreams"`
	Trailers []struct {
		ID   string `json:"source"`
		Type string `json:"type"`
	} `json:"trailers"`
	Cast        []string         `json:"cast"`
	Genres      []string         `json:"genres"`
	Rating      json.RawMessage  `json:"imdbRating"`
	Videos      []catalogEpisode `json:"videos"`
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Kind        string           `json:"type"`
	Released    string           `json:"releaseInfo"`
	Description string           `json:"description"`
	Country     string           `json:"country"`
}
type catalogReader func(context.Context, string, int64) ([]byte, error)

var trailerKey = regexp.MustCompile(`^[a-zA-Z0-9_-]{11}$`)

func catalogCredits(m catalogEntry, result *cinemaMatch) {
	for _, v := range m.TrailerStreams {
		if trailerKey.MatchString(v.ID) {
			result.Trailer = v.ID
			break
		}
	}
	if result.Trailer == "" {
		for _, v := range m.Trailers {
			if trailerKey.MatchString(v.ID) && (v.Type == "" || strings.EqualFold(v.Type, "trailer")) {
				result.Trailer = v.ID
				break
			}
		}
	}
	result.Cast = boundedTitle(strings.Join(m.Cast[:min(len(m.Cast), 5)], ", "), 220)
	result.Genres = boundedTitle(strings.Join(m.Genres[:min(len(m.Genres), 5)], ", "), 160)
	if rating, err := strconv.ParseFloat(strings.Trim(string(m.Rating), `"`), 64); err == nil && rating > 0 && rating <= 10 {
		result.Rating = strconv.FormatFloat(rating, 'f', 1, 64)
	}
}

var catalogDown = errors.New("catalog unavailable")

func readCatalog(ctx context.Context, raw string, limit int64) ([]byte, error) {
	var data []byte
	accept := "application/json"
	if strings.HasPrefix(raw, "https://images.metahub.space/") || strings.HasPrefix(raw, "https://episodes.metahub.space/") {
		accept = "image/*"
	}
	err := podcastRead(ctx, podcastOrigin{URL: raw}, http.Header{"User-Agent": {"LifeOS Cinema"}, "Accept": {accept}}, func(r *http.Response) error {
		if r.StatusCode != http.StatusOK || r.ContentLength > limit {
			return catalogDown
		}
		b, e := io.ReadAll(io.LimitReader(r.Body, limit+1))
		if e != nil || int64(len(b)) > limit {
			return catalogDown
		}
		data = b
		return nil
	})
	return data, err
}

func catalogPhoto(data []byte) ([]byte, error) {
	cfg, format, e := image.DecodeConfig(bytes.NewReader(data))
	if e != nil || (format != "jpeg" && format != "webp" && format != "png") || cfg.Width < 60 || cfg.Height < 90 || cfg.Width > 2048 || cfg.Height > 3072 || cfg.Width*cfg.Height > 4000000 {
		return nil, catalogDown
	}
	img, actual, e := image.Decode(bytes.NewReader(data))
	if e != nil || actual != format || img.Bounds().Dx() != cfg.Width || img.Bounds().Dy() != cfg.Height {
		return nil, catalogDown
	}
	photo, e := progressJPEG(img, 1, 880)
	if e != nil || len(photo) > 512<<10 {
		return nil, catalogDown
	}
	return photo, nil
}

func (q cinemaQuery) matches(m catalogEntry) bool {
	return catalogID.MatchString(m.ID) && m.Kind == q.Kind && catalogName(m.Name) == catalogName(q.Name) &&
		(q.Year == 0 || catalogYear.FindString(m.Released) == strconv.Itoa(q.Year))
}

func fetchCatalog(ctx context.Context, q cinemaQuery, read catalogReader) (cinemaMatch, error) {
	var result cinemaMatch
	if q.Name == "" {
		return result, nil
	}
	const api = "https://v3-cinemeta.strem.io/"
	raw, e := read(ctx, api+"catalog/"+q.Kind+"/top/search="+url.PathEscape(q.Name)+".json", 2<<20)
	var search struct {
		Metas []catalogEntry `json:"metas"`
	}
	if e != nil || json.Unmarshal(raw, &search) != nil || search.Metas == nil {
		return result, catalogDown
	}
	ids := []string{}
	seen := map[string]bool{}
	for _, m := range search.Metas {
		if q.matches(m) && !seen[m.ID] {
			ids = append(ids, m.ID)
			seen[m.ID] = true
		}
	}
	if len(ids) > 5 || (len(ids) > 1 && q.Region == "") {
		return result, nil
	}
	var match catalogEntry
	for _, id := range ids {
		var details struct {
			Meta catalogEntry `json:"meta"`
		}
		raw, e = read(ctx, api+"meta/"+q.Kind+"/"+id+".json", 4<<20)
		if e != nil || json.Unmarshal(raw, &details) != nil || details.Meta.ID != id {
			return result, catalogDown
		}
		m := details.Meta
		if !q.matches(m) || q.Region != "" && !strings.Contains(strings.ToLower(m.Country), q.Region) {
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
	catalogCredits(match, &result)
	if q.Kind == "series" {
		result.Episodes = map[string]catalogEpisode{}
		for _, ep := range match.Videos {
			if ep.Season < 0 || ep.Episode <= 0 || len(result.Episodes) >= 3500 {
				continue
			}
			ep.Name = boundedTitle(ep.Name, 150)
			ep.Overview = boundedTitle(ep.Overview, 700)
			result.Episodes[strconv.Itoa(ep.Season)+"/"+strconv.Itoa(ep.Episode)] = ep
		}
	}
	if strings.TrimSpace(match.Description) != "" {
		result.Description = boundedTitle(strings.Join(strings.Fields(match.Description), " "), 3000)
	}
	// Do not follow a URL provided by an untrusted search result.
	raw, e = read(ctx, "https://images.metahub.space/poster/medium/"+match.ID+"/img", 3<<20)
	if e != nil {
		return result, catalogDown
	}
	result.Image, e = catalogPhoto(raw)
	return result, e
}

// Cache only a sealed result under an owner-specific MAC. Renaming a title
// selects a new entry without changing the user's original metadata.
var catalogSlots = make(chan struct{}, 2)
var catalogCalls singleflight.Group

func (s *server) cachedCatalog(ctx context.Context, owner string, q cinemaQuery) (cinemaMatch, error) {
	var empty cinemaMatch
	raw, _ := json.Marshal(q)
	mac, e := cinemaMAC(owner, "catalog", string(raw))
	if e != nil {
		return empty, e
	}
	key := hex.EncodeToString(mac)
	var data []byte
	var fresh bool
	var old cinemaMatch
	e = s.db.QueryRowContext(ctx, "SELECT payload,expires>now() FROM cinema_catalog_cache WHERE owner=$1 AND key=$2", owner, key).Scan(&data, &fresh)
	if e == nil {
		plain, err := cinemaCrypt(owner, false, "catalog/"+key, data, false)
		if err == nil && json.Unmarshal(plain, &old) == nil && fresh && (old.IMDb != "" || len(old.Image) == 0 && old.Description == "") {
			return old, nil
		}
	} else if !errors.Is(e, sql.ErrNoRows) {
		return empty, e
	}

	res := catalogCalls.DoChan(key, func() (any, error) {
		// One slow provider must not hold a database transaction or exhaust the
		// server's media workers. Coalesce requests from the two clients.
		work, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
		defer cancel()
		select {
		case catalogSlots <- struct{}{}:
			defer func() { <-catalogSlots }()
		case <-work.Done():
			return old, nil
		}
		lookup := s.catalogRead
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
		sealed, err := cinemaCrypt(owner, false, "catalog/"+key, plain, true)
		if err != nil {
			return empty, err
		}
		if _, err = s.db.ExecContext(work, `INSERT INTO cinema_catalog_cache(owner,key,payload,expires)
 VALUES($1,$2,$3,now()+$4::integer*interval '1 minute')
 ON CONFLICT(owner,key) DO UPDATE SET payload=excluded.payload,expires=excluded.expires,updated=now()`, owner, key, sealed, ttl); err != nil {
			return hit, nil
		}
		// Evict older results beyond 64 MiB or 512 entries per member, including
		// negative matches. Cache space is separate from uploaded originals.
		_, _ = s.db.ExecContext(work, `DELETE FROM cinema_catalog_cache WHERE owner=$1 AND key IN(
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
		return r.Val.(cinemaMatch), nil
	}
}

func catalogRequest(ctx context.Context, tx *sql.Tx, a cinemaActor, in cinemaInput) (cinemaQuery, error) {
	var empty cinemaQuery
	if a.hidden() || a.Restricted || a.age < 18 {
		return empty, forbidden
	}
	x, e := cinemaOne(ctx, tx, a, in.ID, false)
	if e != nil {
		return empty, e
	}
	if x.State != "ready" || x.Purpose != "video" {
		return empty, missing
	}
	if x.Owned && in.Collection.ID == "" {
		q, _, _, e := screenLookup(ctx, tx, a, x)
		return q, e
	}
	// Sharing a file permits this member to watch it. Only use its owner's
	// grouping here to reject personal recordings, never to build a search.
	owner := a
	owner.ID = x.owner
	layout, e := readLayout(ctx, tx, owner)
	if e != nil || !cinemaLookupEligible(a, x, layout) {
		return empty, e
	}
	var group string
	if in.Collection.ID != "" {
		if !x.Owned {
			return empty, missing
		}
		var sealed []byte
		e = tx.QueryRowContext(ctx, `SELECT c.name FROM cinema_collections c JOIN cinema_collection_items i ON i.collection=c.id
 WHERE c.owner=$1 AND c.id=$2 AND i.item=$3`, a.ID, in.Collection.ID, x.ID).Scan(&sealed)
		if errors.Is(e, sql.ErrNoRows) {
			return empty, missing
		}
		if e != nil {
			return empty, e
		}
		raw, e := cinemaCrypt(a.ID, false, "collection/"+in.Collection.ID, sealed, false)
		if e != nil {
			return empty, e
		}
		group = string(raw)
	}
	return parseCinemaQuery(x.Metadata, group), nil
}

func (s *server) lookupCinema(r *http.Request, tx *sql.Tx, a cinemaActor, in cinemaInput) (any, error) {
	ctx := r.Context()
	q, e := catalogRequest(ctx, tx, a, in)
	if e != nil {
		return nil, e
	}
	if q.Name == "" || env("LIFEOS_CINEMA_CATALOG", "on") == "off" {
		return cinemaMatch{}, nil
	}
	if e = tx.Rollback(); e != nil {
		return nil, e
	}
	hit, e := s.cachedCatalog(ctx, a.ID, q)
	if e != nil {
		return nil, e
	}
	var slot cinemaSlot
	if in.Artwork == "episode" || in.Artwork == "wide" {
		if catalogID.MatchString(hit.IMDb) {
			src := "https://images.metahub.space/background/medium/" + hit.IMDb + "/img"
			if in.Artwork == "episode" && q.Kind == "series" {
				slot = in.Shelf.Slots[in.ID]
				if slot.Season < 0 || slot.Season > 9999 || slot.Episode <= 0 || slot.Episode > 99999 {
					return nil, missing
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
				if image, e := s.catalogArtwork(ctx, a.ID, src); e == nil {
					hit.Image = image
				}
			}
		}
	}
	hit.Episodes = nil
	// Recheck session, app lock, sharing, age and title after network I/O.
	check, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer check.Rollback()
	member, e := cinemaMember(ctx, check, r)
	if e != nil {
		return nil, e
	}
	if a.ID != member.ID {
		return nil, forbidden
	}
	if e = member.authorize(ctx, check, ""); e != nil {
		return nil, e
	}
	current, e := catalogRequest(ctx, check, member, in)
	if e != nil {
		return nil, e
	}
	if current != q {
		return nil, missing
	}
	return hit, nil
}

func cinemaLookupEligible(a cinemaActor, x cinemaTitle, layout cinemaLayout) bool {
	if a.hidden() || a.Restricted || a.age < 18 || strings.EqualFold(strings.TrimSpace(x.Metadata.Tags), "YouTube") {
		return false
	}
	switch x.Metadata.Kind {
	case "Film", "Episode", "Series", "Documentary":
	default:
		return false
	}
	// Original filenames is a display preference. It cannot opt personal
	// recordings into lookups, even when the file also belongs to a film shelf.
	for _, group := range layout.Groups {
		if group.Type != "Personal videos" {
			continue
		}
		for _, item := range group.Items {
			if item == x.ID {
				return false
			}
		}
	}
	return true
}

func screenLookup(ctx context.Context, tx *sql.Tx, a cinemaActor, x cinemaTitle) (cinemaQuery, cinemaSlot, cinemaLayout, error) {
	m := x.Metadata
	slot, label := inferSlot(m)
	layout, e := readLayout(ctx, tx, a)
	if e != nil {
		return cinemaQuery{}, slot, layout, e
	}
	if !x.Owned || !cinemaLookupEligible(a, x, layout) {
		return cinemaQuery{}, slot, layout, nil
	}
	g := mediaShelf(layout.Groups, x.ID)
	if layout.Options.Original {
		g = nil
	}
	if g != nil {
		slot = g.Slots[x.ID]
		if seriesType(g.Type) {
			m.Kind = "Episode"
			// File identity survives a custom shelf name or changed display order.
			if original, source := inferSlot(x.Metadata); original.Episode > 0 && source != "" {
				m.Series = source
			} else if m.Series == "" {
				m.Series = g.Name
			}
			m.Season = slot.Season
			m.Episode = slot.Episode
		} else {
			m.Kind = "Film"
			m.Series = ""
			m.Episode = 0
		}
	} else {
		if slot.Episode > 0 {
			m.Kind = "Episode"
			m.Episode = slot.Episode
			m.Season = slot.Season
		}
		if label == "" && m.Kind == "Episode" {
			var id string
			var buf []byte
			err := tx.QueryRowContext(ctx, `SELECT c.id,c.name FROM cinema_collections c JOIN cinema_collection_items i ON i.collection=c.id WHERE i.item=$1 AND c.owner=$2 ORDER BY c.changed DESC LIMIT 1`, x.ID, a.ID).Scan(&id, &buf)
			if err == nil {
				b, err := cinemaCrypt(a.ID, false, "collection/"+id, buf, false)
				if err != nil {
					return cinemaQuery{}, slot, layout, err
				}
				label = string(b)
			}
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return cinemaQuery{}, slot, layout, err
			}
		}
	}
	if m.Kind == "Film" {
		m.Title = cutPattern.ReplaceAllString(m.Title, "")
	}
	return parseCinemaQuery(m, label), slot, layout, nil
}

func (s *server) catalogArtwork(ctx context.Context, owner, src string) ([]byte, error) {
	mac, e := cinemaMAC(owner, "catalog-art", src)
	if e != nil {
		return nil, e
	}
	k := hex.EncodeToString(mac)
	var sealed []byte
	if s.db.QueryRowContext(ctx, `SELECT payload FROM cinema_catalog_cache WHERE owner=$1 AND key=$2 AND expires>now()`, owner, k).Scan(&sealed) == nil {
		return cinemaCrypt(owner, false, "catalog-art/"+k, sealed, false)
	}
	select {
	case catalogSlots <- struct{}{}:
		defer func() { <-catalogSlots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	short, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	read := s.catalogRead
	if read == nil {
		read = readCatalog
	}
	raw, e := read(short, src, 3<<20)
	if e != nil {
		return nil, e
	}
	img, e := catalogPhoto(raw)
	if e != nil {
		return nil, e
	}
	sealed, e = cinemaCrypt(owner, false, "catalog-art/"+k, img, true)
	if e != nil {
		return nil, e
	}
	_, _ = s.db.ExecContext(ctx, `INSERT INTO cinema_catalog_cache(owner,key,payload,expires) SELECT $1,$2,$3,now()+interval '30 days' WHERE (SELECT coalesce(sum(octet_length(payload)),0) FROM cinema_catalog_cache WHERE owner=$1)<67108864 ON CONFLICT(owner,key) DO UPDATE SET payload=excluded.payload,expires=excluded.expires,updated=now()`, owner, k, sealed)
	return img, nil
}
