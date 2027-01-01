package model

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"lifeos/backend/internal/platform"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

type CinemaSlot struct {
	Season  int `json:"season"`
	Episode int `json:"episode"`
	Through int `json:"through,omitempty"`
	// Files with the same positive installment number are alternate cuts.
	Part       int  `json:"part"`
	Chronology int  `json:"chronology"`
	Estimate   bool `json:"estimate,omitempty"`
}

type CinemaShelf struct {
	CoverStamp string                `json:"coverStamp,omitempty"`
	Sections   map[string]string     `json:"sections,omitempty"`
	Household  bool                  `json:"household,omitempty"`
	ID         string                `json:"id"`
	Name       string                `json:"name"`
	Type       string                `json:"type"`
	Order      string                `json:"order"`
	Items      []string              `json:"items"`
	Slots      map[string]CinemaSlot `json:"slots"`
	Revision   int                   `json:"revision"`
	CoverID    string                `json:"coverId,omitempty"`
	HasCover   bool                  `json:"hasCover,omitempty"`
	Custom     bool                  `json:"custom,omitempty"`
	Seasons    map[string]string     `json:"seasons,omitempty"`
	Sources    []string              `json:"sources,omitempty"`
}

type CinemaOptions struct {
	Typeface string `json:"typeface,omitempty"`
	Ink      string `json:"ink,omitempty"`
	Backing  string `json:"backing,omitempty"`

	Auto      bool   `json:"auto"`
	Primary   string `json:"primary"`
	Secondary string `json:"secondary"`
	Embedded  bool   `json:"embedded"`
	Hearing   bool   `json:"hearing"`
	Retry     bool   `json:"retry"`
	Offline   bool   `json:"offline"`
	Font      int    `json:"font"`
	Opacity   int    `json:"opacity"`
	Bottom    int    `json:"bottom"`
	Original  bool   `json:"original"`
}

type CinemaLayout struct {
	Previous  json.RawMessage `json:"previous,omitempty"`
	UndoUntil int64           `json:"undoUntil,omitempty"`
	Options   CinemaOptions   `json:"options"`
	Groups    []CinemaShelf   `json:"groups"`
	Revision  int             `json:"revision"`
}

var showTypes = []string{"Series", "Miniseries", "Documentary series", "Anime"}

var ScreenTypes = []string{"Movie", "Movie franchise", "Series", "Miniseries", "Documentary", "Documentary series", "Anime", "Personal videos"}

var multiEpisode = regexp.MustCompile(`(?i)(?:s[0-9]{1,3}e|[0-9]{1,3}x)([0-9]{1,3})(?:[ ._-]*e|[ ]*-[ ]*)([0-9]{1,3})(?:[^0-9]|$)`)

var explicitEpisode = regexp.MustCompile(`(?i)(?:s\d+e|\d+x)\d+`)

var specialEpisode = regexp.MustCompile(`(?i)(?:s0+[ ._-]*e|0+x)\d+`)

var SeasonPath = regexp.MustCompile(`(?i)(?:^|[ /._-])(?:season[ ._-]*|s)(\d{1,3})(?:$|[ /._-])`)

var standaloneNumber = regexp.MustCompile(`(?i)^\s*(?:episode[ ._-]*|ep?[ ._-]*)?(\d{1,3})(?:[ ._-]|$)`)

var sequel = regexp.MustCompile(`(?i)^(.+?)[\s:.-]+(?:(?:part|volume|vol|chapter|episode)[ .:-]*)?(II|III|IV|VI{0,3}|IX|X|[2-9]|1[0-9])(?:$|[: -]+.*$)`)

var cutPattern = regexp.MustCompile(`(?i)[ ._([:-]+(?:director['’]?s[ ._-]*cut|extended(?:[ ._-]*(?:edition|cut))?|theatrical(?:[ ._-]*cut)?|unrated|special[ ._-]*edition|remastered|final[ ._-]*cut)\b.*$`)

func seriesType(kind string) bool { return slices.Contains(showTypes, kind) }

func DefaultCinemaOptions() CinemaOptions {
	return CinemaOptions{Auto: true, Primary: "eng", Secondary: "ara", Embedded: true, Retry: true, Offline: true, Font: 100, Opacity: 60, Bottom: 8}
}

func ReadLayout(ctx context.Context, tx *sql.Tx, a CinemaActor) (CinemaLayout, error) {
	l := CinemaLayout{Options: DefaultCinemaOptions()}
	var buf []byte
	err := tx.QueryRowContext(ctx, "SELECT payload,revision FROM cinema_layouts WHERE owner=$1 AND concealed=$2", a.ID, a.Hidden()).Scan(&buf, &l.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return l, nil
	}
	if err != nil {
		return l, err
	}
	raw, e := CinemaCrypt(a.ID, a.Hidden(), "cinema-layout", buf, false)
	if e != nil {
		return l, e
	}
	e = json.Unmarshal(raw, &l)
	return l, e
}

func InferSlot(m CinemaMeta) (CinemaSlot, string) {
	s := CinemaSlot{Season: m.Season, Episode: m.Episode}
	title := strings.TrimSpace(m.Title)
	series := strings.TrimSpace(m.Series)
	if p := seasonEpisode.FindStringSubmatchIndex(title); p != nil {
		match := seasonEpisode.FindStringSubmatch(title)
		if s.Episode == 0 {
			s.Episode, _ = strconv.Atoi(match[3])
		}
		raw := match[1] + match[2]
		if raw != "" && (s.Season == 0 || strings.Trim(raw, "0") == "") {
			s.Season, _ = strconv.Atoi(raw)
		}
		if series == "" {
			series = strings.Trim(title[:p[0]], " ._-")
		}
	}
	if span := multiEpisode.FindStringSubmatch(title); len(span) > 0 {
		first, _ := strconv.Atoi(span[1])
		last, _ := strconv.Atoi(span[2])
		if first > 0 && last > first && last-first <= 30 && (s.Episode == 0 || s.Episode == first) {
			s.Episode = first
			s.Through = last
		}
	}
	path := strings.ReplaceAll(m.Folder, `\`, "/")
	if v := SeasonPath.FindStringSubmatch(path + " " + title); len(v) > 0 {
		if s.Season <= 1 && !explicitEpisode.MatchString(title) {
			s.Season, _ = strconv.Atoi(v[1])
		}
		if s.Episode == 0 {
			if n := standaloneNumber.FindStringSubmatch(title); len(n) > 0 {
				s.Episode, _ = strconv.Atoi(n[1])
			}
		}
		if series == "" {
			series = strings.Trim(strings.Split(path, "/")[0], " ._-")
			if SeasonPath.MatchString(series) {
				series = ""
			}
		}
	} else if s.Season == 0 && s.Episode > 0 && !specialEpisode.MatchString(title) {
		s.Season = 1
	}
	if strings.Contains(strings.ToLower(path), "specials") {
		s.Season = 0
	}
	if series == "" {
		series = strings.TrimSpace(m.Collection)
	}
	if v := catalogSeason.FindStringIndex(series); v != nil && v[0] > 0 {
		series = series[:v[0]]
	}
	return s, strings.TrimSpace(strings.NewReplacer(".", " ", "_", " ").Replace(series))
}

func filmBase(m CinemaMeta) string {
	name := cutPattern.ReplaceAllString(m.Title, "")
	if p := CatalogRelease.FindStringIndex(name); p != nil {
		name = name[:p[0]]
	}
	return strings.Trim(strings.NewReplacer(".", " ", "_", " ").Replace(name), " -[]()")
}

func filmYear(m CinemaMeta) int {
	if m.Year > 0 {
		return m.Year
	}
	n, _ := strconv.Atoi(CatalogYear.FindString(m.Title))
	return n
}

func filmKey(m CinemaMeta) string {
	name := filmBase(m)
	if year := filmYear(m); year > 0 {
		name = strings.TrimSpace(strings.TrimSuffix(name, strconv.Itoa(year)))
	}
	return catalogName(name) + "/" + strconv.Itoa(filmYear(m))
}

func shelfType(items []string, media map[string]CinemaMeta) string {
	serial, doc, personal := false, false, true
	distinct := map[string]bool{}
	for _, id := range items {
		m := media[id]
		s, _ := InferSlot(m)
		if m.Kind != "Home video" && m.Kind != "Album" && m.Kind != "Extra" {
			personal = false
		}
		if s.Episode > 0 || m.Kind == "Episode" || m.Kind == "Series" || m.Series != "" {
			serial = true
		}
		if m.Kind == "Documentary" {
			doc = true
		}
		distinct[filmKey(m)] = true
	}
	switch {
	case personal:
		return "Personal videos"
	case doc && serial:
		return "Documentary series"
	case serial:
		return "Series"
	case doc:
		return "Documentary"
	case len(distinct) > 1:
		return "Movie franchise"
	}
	return "Movie"
}

func FillShelf(g *CinemaShelf, media map[string]CinemaMeta) {
	if g.Type == "" {
		g.Type = shelfType(g.Items, media)
	}
	if g.Slots == nil {
		g.Slots = map[string]CinemaSlot{}
	}
	if g.Order == "" {
		g.Order = "release"
		if seriesType(g.Type) || g.Type == "Personal videos" {
			g.Order = "episodes"
		}
	}
	// Stable release order, retaining user-defined order within a season.
	yearOrder := slices.Clone(g.Items)
	sort.SliceStable(yearOrder, func(i, j int) bool {
		a, b := media[yearOrder[i]], media[yearOrder[j]]
		ay, by := filmYear(a), filmYear(b)
		if ay != by {
			return by == 0 || ay > 0 && ay < by
		}
		return naturalVideoName(a.Title) < naturalVideoName(b.Title)
	})
	parts := map[string]int{}
	last := 0
	occupied := map[[2]int]bool{}
	for _, id := range yearOrder {
		s, ok := g.Slots[id]
		if ok {
			if s.Part > 0 {
				parts[filmKey(media[id])] = s.Part
				last = max(last, s.Part)
			}
		} else {
			s, _ = InferSlot(media[id])
			g.Slots[id] = s
		}
		if s.Episode > 0 {
			for episode := s.Episode; episode <= max(s.Episode, s.Through) && episode <= s.Episode+30; episode++ {
				occupied[[2]int{s.Season, episode}] = true
			}
		}
	}
	for _, id := range yearOrder {
		s := g.Slots[id]
		m := media[id]
		if seriesType(g.Type) && s.Episode == 0 {
			if s.Season == 0 && !strings.Contains(strings.ToLower(m.Folder), "special") {
				s.Season = 1
			}
			s.Episode = 1
			for occupied[[2]int{s.Season, s.Episode}] {
				s.Episode++
			}
			s.Estimate = true
			occupied[[2]int{s.Season, s.Episode}] = true
		}
		key := filmKey(m)
		if s.Part == 0 {
			if g.Type == "Movie" {
				parts[key] = 1
			}
			if parts[key] == 0 || g.Type == "Personal videos" {
				last++
				parts[key] = last
			}
			s.Part = parts[key]
		}
		if s.Chronology == 0 {
			s.Chronology = s.Part
		}
		g.Slots[id] = s
	}
	if g.Order == "manual" {
		return
	}
	sort.SliceStable(g.Items, func(i, j int) bool {
		x, y := g.Slots[g.Items[i]], g.Slots[g.Items[j]]
		if seriesType(g.Type) {
			if x.Season != y.Season {
				return x.Season < y.Season
			}
			return x.Episode < y.Episode
		}
		if g.Order == "chronological" {
			return x.Chronology < y.Chronology
		}
		if g.Order == "release" {
			a, b := filmYear(media[g.Items[i]]), filmYear(media[g.Items[j]])
			if a != b {
				return b == 0 || a > 0 && a < b
			}
		}
		return x.Part < y.Part
	})
}

func MakeShelves(media map[string]CinemaMeta, legacy []CinemaCollection, l CinemaLayout) []CinemaShelf {
	out := []CinemaShelf{}
	assigned := map[string]bool{}
	automatic := map[string]int{}
	index := map[string]int{}
	add := func(g CinemaShelf) int { out = append(out, g); p := len(out) - 1; index[g.ID] = p; return p }
	// Overrides always precede the original buckets. Removed videos remain in the
	// sealed source and reappear after Restore, without leaking their deleted IDs.
	if !l.Options.Original {
		for _, g := range l.Groups {
			ids := g.Items
			slots := g.Slots
			g.Items = nil
			g.Slots = map[string]CinemaSlot{}
			for _, id := range ids {
				if _, ok := media[id]; ok && !assigned[id] {
					assigned[id] = true
					g.Items = append(g.Items, id)
					if s, ok := slots[id]; ok {
						g.Slots[id] = s
					}
				}
			}
			if len(g.Items) > 0 {
				g.Custom = true
				add(g)
			}
		}
	}
	seriesKeys := map[string]int{}
	for _, c := range legacy {
		g := CinemaShelf{ID: c.ID, Name: c.Name, HasCover: c.HasCover, Sources: []string{c.ID}}
		if c.HasCover {
			g.CoverID = c.ID
			g.CoverStamp = c.CoverStamp
		}
		if c.Manual {
			g.Order = "manual"
		}
		for _, id := range c.Items {
			if _, ok := media[id]; ok && !assigned[id] {
				assigned[id] = true
				g.Items = append(g.Items, id)
			}
		}
		if len(g.Items) == 0 {
			continue
		}
		if p, ok := index[c.ID]; ok {
			out[p].Items = append(out[p].Items, g.Items...)
			continue
		}
		if l.Options.Original {
			g.Order = "manual"
			g.Type = "Personal videos"
			add(g)
			continue
		}
		g.Type = shelfType(g.Items, media)
		key := ""
		if seriesType(g.Type) {
			for _, id := range g.Items {
				_, label := InferSlot(media[id])
				k := catalogName(label)
				if k == "" || key != "" && key != k {
					key = ""
					break
				}
				key = k
			}
			if key != "" && !c.HasCover {
				if i, ok := seriesKeys[key]; ok && !out[i].HasCover {
					p := &out[i]
					p.Sources = append(p.Sources, c.ID)
					p.Items = append(p.Items, g.Items...)
					p.Order = "episodes"
					continue
				}
				seriesKeys[key] = len(out)
			}
		}
		add(g)
	}
	ids := make([]string, 0, len(media))
	bases := map[string]string{}
	editions := map[string]bool{}
	for id, m := range media {
		if !assigned[id] {
			ids = append(ids, id)
			if m.Kind != "Film" {
				continue
			}
			if m.Edition != "" || cutPattern.MatchString(m.Title) {
				editions[filmKey(m)] = true
			}
			name := strings.TrimSpace(CatalogYear.ReplaceAllString(filmBase(m), ""))
			if v := sequel.FindStringSubmatch(name); len(v) > 0 && len(v[1]) >= 3 {
				bases[catalogName(v[1])] = v[1]
			}
		}
	}
	slices.Sort(ids)
	for _, id := range ids {
		m := media[id]
		slot, series := InferSlot(m)
		name := strings.TrimSpace(m.Collection)
		tag := "label"
		if l.Options.Original {
			continue
		}
		if series != "" && (slot.Episode > 0 || m.Kind == "Episode" || m.Kind == "Series" || m.Series != "") {
			if p, ok := seriesKeys[catalogName(series)]; ok {
				out[p].Items = append(out[p].Items, id)
				continue
			}
			if name == "" {
				name = series
			}
			tag = "show"
		}
		if name == "" && m.Kind == "Film" {
			base := strings.TrimSpace(CatalogYear.ReplaceAllString(filmBase(m), ""))
			if v := sequel.FindStringSubmatch(base); len(v) > 0 {
				base = v[1]
			}
			if family := bases[catalogName(base)]; family != "" {
				name = family
				tag = "franchise"
			}
		}
		if name == "" {
			name = strings.TrimSpace(strings.Split(strings.ReplaceAll(m.Folder, `\`, "/"), "/")[0])
			tag = "folder"
		}
		if name == "" {
			name = m.Title
			tag = "single/" + id
			if m.Kind == "Film" && (editions[filmKey(m)] || filmYear(m) > 0) {
				tag = "film/" + filmKey(m)
				name = filmBase(m)
			}
		}
		k := tag + "/" + catalogName(name)
		if strings.HasPrefix(tag, "film/") {
			k = tag
		}
		p, ok := automatic[k]
		if !ok {
			key := "auto-" + platform.Digest(k)
			p, ok = index[key]
			if !ok {
				p = add(CinemaShelf{ID: key, Name: name})
			}
			automatic[k] = p
		}
		out[p].Items = append(out[p].Items, id)
	}
	for i := range out {
		g := &out[i]
		g.Revision = l.Revision
		FillShelf(g, media)
	}
	return out
}

func ShelfData(ctx context.Context, tx *sql.Tx, a CinemaActor, l CinemaLayout, legacy []CinemaCollection) ([]CinemaShelf, map[string]CinemaMeta, error) {
	media := map[string]CinemaMeta{}
	if a.Restricted || a.Age < 18 || l.Options.Original {
		return nil, media, nil
	}
	rows, e := tx.QueryContext(ctx, `SELECT id,metadata FROM cinema_objects WHERE owner=$1 AND concealed=$2 AND age<=$3 AND purpose='video' AND state='ready' ORDER BY id`, a.ID, a.Hidden(), a.Age)
	if e != nil {
		return nil, nil, e
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var raw []byte
		var m CinemaMeta
		if e = rows.Scan(&id, &raw); e != nil {
			return nil, nil, e
		}
		b, e := CinemaCrypt(a.ID, a.Hidden(), "metadata/"+id, raw, false)
		if e != nil {
			return nil, nil, e
		}
		if e = json.Unmarshal(b, &m); e != nil {
			return nil, nil, e
		}
		media[id] = m
	}
	if e = rows.Err(); e != nil {
		return nil, nil, e
	}
	return MakeShelves(media, legacy, l), media, nil
}

func PickShelf(groups []CinemaShelf, id string) *CinemaShelf {
	for i := range groups {
		if groups[i].ID == id {
			return &groups[i]
		}
	}
	return nil
}

func MediaShelf(groups []CinemaShelf, id string) *CinemaShelf {
	for i := range groups {
		if slices.Contains(groups[i].Items, id) {
			return &groups[i]
		}
	}
	return nil
}

func ValidLang(s string) bool {
	return slices.Contains([]string{"eng", "ara", "fra", "deu", "spa", "ita", "jpn", "kor", "tur", "por", "rus", "hin", "zho", "nld"}, s)
}

// Keep a single server-generated snapshot inside the encrypted layout.
// The client cannot supply a prior layout, mutate access or revive media.
// Artwork replacements and sharing actions invalidate the snapshot.
func (l *CinemaLayout) RememberGroups(now time.Time) error {
	groups, err := json.Marshal(l.Groups)
	if err != nil {
		return err
	}
	l.Previous = groups
	l.UndoUntil = now.Add(24 * time.Hour).Unix()
	return nil
}

func (l *CinemaLayout) UndoGroups(now time.Time) error {
	if len(l.Previous) == 0 || now.Unix() >= l.UndoUntil {
		return platform.Problem{Code: 409, Text: "The prior grouping expired. Refresh the library."}
	}
	var groups []CinemaShelf
	if err := json.Unmarshal(l.Previous, &groups); err != nil {
		return err
	}
	l.Groups = groups
	l.Previous = nil
	l.UndoUntil = 0
	return nil
}

func LayoutCover(ctx context.Context, tx *sql.Tx, a CinemaActor, id string) (any, error) {
	if a.Restricted || a.Age < 18 {
		return nil, platform.Forbidden
	}
	l, e := ReadLayout(ctx, tx, a)
	if e != nil {
		return nil, e
	}
	for _, g := range l.Groups {
		found := g.CoverID == id
		for _, key := range g.Seasons {
			if key == id {
				found = true
			}
		}
		if !found {
			continue
		}
		var data []byte
		e = tx.QueryRowContext(ctx, `SELECT image FROM cinema_art WHERE owner=$1 AND concealed=$2 AND id=$3 AND EXISTS(SELECT FROM cinema_objects WHERE owner=$1 AND concealed=$2 AND state='ready' AND purpose='video' AND age<=$4 AND id=ANY($5))`, a.ID, a.Hidden(), id, a.Age, g.Items).Scan(&data)
		if errors.Is(e, sql.ErrNoRows) {
			return nil, platform.Missing
		}
		if e != nil {
			return nil, e
		}
		b, e := CinemaCrypt(a.ID, a.Hidden(), "layout-art/"+id, data, false)
		return platform.Fields{"image": b}, e
	}
	return nil, platform.Missing
}
