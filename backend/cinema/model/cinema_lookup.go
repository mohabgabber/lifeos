package model

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"golang.org/x/sync/singleflight"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Construct queries from authorized titles only. No upload paths, collection
// lists, playback data, cookies or user-supplied hosts go to the provider.
type CinemaQuery struct {
	Kind, Name, Region string
	Year               int
}

type CinemaMatch struct {
	Trailer  string                    `json:"trailer,omitempty"`
	Cast     string                    `json:"cast,omitempty"`
	Genres   string                    `json:"genres,omitempty"`
	Rating   string                    `json:"rating,omitempty"`
	IMDb     string                    `json:"imdb,omitempty"`
	Episodes map[string]CatalogEpisode `json:"episodes,omitempty"`

	Description string `json:"description,omitempty"`
	Image       []byte `json:"image,omitempty"`
}

var (
	CatalogYear     = regexp.MustCompile(`\b(?:18[89]|19\d|20\d)\d\b`)
	catalogRegion   = regexp.MustCompile(`(?i)\s*[(\[](US|USA|UK|GB|AU|CA)[)\]]\s*$`)
	catalogSeason   = regexp.MustCompile(`(?i)(?:^|[\s\[(-])(?:s\d{1,4}(?:\s*e\d+)?|\d{1,3}x\d+|season\s*\d+|complete(?:\s+series)?|episode\s*\d+)\b`)
	CatalogRelease  = regexp.MustCompile(`(?i)\b(?:\d{3,4}[pi]|4k|uhd|hdr10?|bluray|blu[ -]ray|b[dr]rip|dvd(?:rip)?|hdtv|web[ -]?(dl|rip)|remux|x26[45]|h[ .]?26[45]|hevc|av1|aac|dts|atmos|extended cut|dual audio)\b`)
	CatalogFilename = regexp.MustCompile(`(?i)^(?:img|vid|dsc|mov|pxl|screen ?recording|whatsapp|camera|untitled|recording|home video)(?:\W|\d|$)|(?:[A-Z]:[\\/]|https?:|@|[\\/]|\d{7,})`)
	CatalogID       = regexp.MustCompile(`^tt[0-9]{7,12}$`)
)

func catalogName(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, text)
}

func ParseCinemaQuery(m CinemaMeta, collection string) CinemaQuery {
	switch m.Kind {
	case "Film", "Series", "Episode", "Documentary":
	default:
		return CinemaQuery{}
	}
	name, kind := m.Title, "movie"
	_, episode := EpisodeInfo(name)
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
	if CatalogFilename.MatchString(name) || strings.ContainsAny(name, "\r\n") {
		return CinemaQuery{}
	}
	if kind == "series" {
		if i := catalogSeason.FindStringIndex(name); i != nil {
			name = name[:i[0]]
		}
	}
	if i := CatalogRelease.FindStringIndex(name); i != nil {
		name = name[:i[0]]
	}
	name = strings.Trim(name, " \t-([")
	year := m.Year
	// A number can be part of a title, e.g. 1917 or 2001 A Space Odyssey.
	if i := CatalogYear.FindStringIndex(name); i != nil && i[0] > 0 && strings.Trim(name[i[1]:], " )]-") == "" {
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
		return CinemaQuery{}
	}
	return CinemaQuery{kind, name, region, year}
}

type CatalogEpisode struct {
	Season   int    `json:"season"`
	Episode  int    `json:"episode"`
	Name     string `json:"name"`
	Overview string `json:"overview"`
}

type CatalogEntry struct {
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
	Videos      []CatalogEpisode `json:"videos"`
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Kind        string           `json:"type"`
	Released    string           `json:"releaseInfo"`
	Description string           `json:"description"`
	Country     string           `json:"country"`
}

var trailerKey = regexp.MustCompile(`^[a-zA-Z0-9_-]{11}$`)

func CatalogCredits(m CatalogEntry, result *CinemaMatch) {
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
	result.Cast = BoundedTitle(strings.Join(m.Cast[:min(len(m.Cast), 5)], ", "), 220)
	result.Genres = BoundedTitle(strings.Join(m.Genres[:min(len(m.Genres), 5)], ", "), 160)
	if rating, err := strconv.ParseFloat(strings.Trim(string(m.Rating), `"`), 64); err == nil && rating > 0 && rating <= 10 {
		result.Rating = strconv.FormatFloat(rating, 'f', 1, 64)
	}
}

var CatalogDown = errors.New("catalog unavailable")

func (q CinemaQuery) Matches(m CatalogEntry) bool {
	return CatalogID.MatchString(m.ID) && m.Kind == q.Kind && catalogName(m.Name) == catalogName(q.Name) &&
		(q.Year == 0 || CatalogYear.FindString(m.Released) == strconv.Itoa(q.Year))
}

// Cache only a sealed result under an owner-specific MAC. Renaming a title
// selects a new entry without changing the user's original metadata.
var CatalogSlots = make(chan struct{}, 2)

var CatalogCalls singleflight.Group

func CinemaLookupEligible(a CinemaActor, x CinemaTitle, layout CinemaLayout) bool {
	if a.Hidden() || a.Restricted || a.Age < 18 || strings.EqualFold(strings.TrimSpace(x.Metadata.Tags), "YouTube") {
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

func ScreenLookup(ctx context.Context, tx *sql.Tx, a CinemaActor, x CinemaTitle) (CinemaQuery, CinemaSlot, CinemaLayout, error) {
	m := x.Metadata
	slot, label := InferSlot(m)
	layout, e := ReadLayout(ctx, tx, a)
	if e != nil {
		return CinemaQuery{}, slot, layout, e
	}
	if !x.Owned || !CinemaLookupEligible(a, x, layout) {
		return CinemaQuery{}, slot, layout, nil
	}
	g := MediaShelf(layout.Groups, x.ID)
	if layout.Options.Original {
		g = nil
	}
	if g != nil {
		slot = g.Slots[x.ID]
		if seriesType(g.Type) {
			m.Kind = "Episode"
			// File identity survives a custom shelf name or changed display order.
			if original, source := InferSlot(x.Metadata); original.Episode > 0 && source != "" {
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
				b, err := CinemaCrypt(a.ID, false, "collection/"+id, buf, false)
				if err != nil {
					return CinemaQuery{}, slot, layout, err
				}
				label = string(b)
			}
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return CinemaQuery{}, slot, layout, err
			}
		}
	}
	if m.Kind == "Film" {
		m.Title = cutPattern.ReplaceAllString(m.Title, "")
	}
	return ParseCinemaQuery(m, label), slot, layout, nil
}
