package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

type cinemaSlot struct {
	Season  int `json:"season"`
	Episode int `json:"episode"`
	Through int `json:"through,omitempty"`
	// Files with the same positive installment number are alternate cuts.
	Part       int  `json:"part"`
	Chronology int  `json:"chronology"`
	Estimate   bool `json:"estimate,omitempty"`
}
type cinemaShelf struct {
	CoverStamp string                `json:"coverStamp,omitempty"`
	Sections   map[string]string     `json:"sections,omitempty"`
	Household  bool                  `json:"household,omitempty"`
	ID         string                `json:"id"`
	Name       string                `json:"name"`
	Type       string                `json:"type"`
	Order      string                `json:"order"`
	Items      []string              `json:"items"`
	Slots      map[string]cinemaSlot `json:"slots"`
	Revision   int                   `json:"revision"`
	CoverID    string                `json:"coverId,omitempty"`
	HasCover   bool                  `json:"hasCover,omitempty"`
	Custom     bool                  `json:"custom,omitempty"`
	Seasons    map[string]string     `json:"seasons,omitempty"`
	Sources    []string              `json:"sources,omitempty"`
}
type cinemaOptions struct {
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
type cinemaLayout struct {
	Previous  json.RawMessage `json:"previous,omitempty"`
	UndoUntil int64           `json:"undoUntil,omitempty"`
	Options   cinemaOptions   `json:"options"`
	Groups    []cinemaShelf   `json:"groups"`
	Revision  int             `json:"revision"`
}

var showTypes = []string{"Series", "Miniseries", "Documentary series", "Anime"}
var screenTypes = []string{"Movie", "Movie franchise", "Series", "Miniseries", "Documentary", "Documentary series", "Anime", "Personal videos"}
var multiEpisode = regexp.MustCompile(`(?i)(?:s[0-9]{1,3}e|[0-9]{1,3}x)([0-9]{1,3})(?:[ ._-]*e|[ ]*-[ ]*)([0-9]{1,3})(?:[^0-9]|$)`)
var explicitEpisode = regexp.MustCompile(`(?i)(?:s\d+e|\d+x)\d+`)
var specialEpisode = regexp.MustCompile(`(?i)(?:s0+[ ._-]*e|0+x)\d+`)
var seasonPath = regexp.MustCompile(`(?i)(?:^|[ /._-])(?:season[ ._-]*|s)(\d{1,3})(?:$|[ /._-])`)
var standaloneNumber = regexp.MustCompile(`(?i)^\s*(?:episode[ ._-]*|ep?[ ._-]*)?(\d{1,3})(?:[ ._-]|$)`)
var sequel = regexp.MustCompile(`(?i)^(.+?)[\s:.-]+(?:(?:part|volume|vol|chapter|episode)[ .:-]*)?(II|III|IV|VI{0,3}|IX|X|[2-9]|1[0-9])(?:$|[: -]+.*$)`)
var cutPattern = regexp.MustCompile(`(?i)[ ._([:-]+(?:director['’]?s[ ._-]*cut|extended(?:[ ._-]*(?:edition|cut))?|theatrical(?:[ ._-]*cut)?|unrated|special[ ._-]*edition|remastered|final[ ._-]*cut)\b.*$`)

func seriesType(kind string) bool { return slices.Contains(showTypes, kind) }
func defaultCinemaOptions() cinemaOptions {
	return cinemaOptions{Auto: true, Primary: "eng", Secondary: "ara", Embedded: true, Retry: true, Offline: true, Font: 100, Opacity: 60, Bottom: 8}
}
func readLayout(ctx context.Context, tx *sql.Tx, a cinemaActor) (cinemaLayout, error) {
	l := cinemaLayout{Options: defaultCinemaOptions()}
	var buf []byte
	err := tx.QueryRowContext(ctx, "SELECT payload,revision FROM cinema_layouts WHERE owner=$1 AND concealed=$2", a.ID, a.hidden()).Scan(&buf, &l.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return l, nil
	}
	if err != nil {
		return l, err
	}
	raw, e := cinemaCrypt(a.ID, a.hidden(), "cinema-layout", buf, false)
	if e != nil {
		return l, e
	}
	e = json.Unmarshal(raw, &l)
	return l, e
}

func inferSlot(m cinemaMeta) (cinemaSlot, string) {
	s := cinemaSlot{Season: m.Season, Episode: m.Episode}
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
	if v := seasonPath.FindStringSubmatch(path + " " + title); len(v) > 0 {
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
			if seasonPath.MatchString(series) {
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

func filmBase(m cinemaMeta) string {
	name := cutPattern.ReplaceAllString(m.Title, "")
	if p := catalogRelease.FindStringIndex(name); p != nil {
		name = name[:p[0]]
	}
	return strings.Trim(strings.NewReplacer(".", " ", "_", " ").Replace(name), " -[]()")
}
func filmYear(m cinemaMeta) int {
	if m.Year > 0 {
		return m.Year
	}
	n, _ := strconv.Atoi(catalogYear.FindString(m.Title))
	return n
}
func filmKey(m cinemaMeta) string {
	name := filmBase(m)
	if year := filmYear(m); year > 0 {
		name = strings.TrimSpace(strings.TrimSuffix(name, strconv.Itoa(year)))
	}
	return catalogName(name) + "/" + strconv.Itoa(filmYear(m))
}
func shelfType(items []string, media map[string]cinemaMeta) string {
	serial, doc, personal := false, false, true
	distinct := map[string]bool{}
	for _, id := range items {
		m := media[id]
		s, _ := inferSlot(m)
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
func fillShelf(g *cinemaShelf, media map[string]cinemaMeta) {
	if g.Type == "" {
		g.Type = shelfType(g.Items, media)
	}
	if g.Slots == nil {
		g.Slots = map[string]cinemaSlot{}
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
			s, _ = inferSlot(media[id])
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

func makeShelves(media map[string]cinemaMeta, legacy []cinemaCollection, l cinemaLayout) []cinemaShelf {
	out := []cinemaShelf{}
	assigned := map[string]bool{}
	automatic := map[string]int{}
	index := map[string]int{}
	add := func(g cinemaShelf) int { out = append(out, g); p := len(out) - 1; index[g.ID] = p; return p }
	// Overrides always precede the original buckets. Removed videos remain in the
	// sealed source and reappear after Restore, without leaking their deleted IDs.
	if !l.Options.Original {
		for _, g := range l.Groups {
			ids := g.Items
			slots := g.Slots
			g.Items = nil
			g.Slots = map[string]cinemaSlot{}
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
		g := cinemaShelf{ID: c.ID, Name: c.Name, HasCover: c.HasCover, Sources: []string{c.ID}}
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
				_, label := inferSlot(media[id])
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
			name := strings.TrimSpace(catalogYear.ReplaceAllString(filmBase(m), ""))
			if v := sequel.FindStringSubmatch(name); len(v) > 0 && len(v[1]) >= 3 {
				bases[catalogName(v[1])] = v[1]
			}
		}
	}
	slices.Sort(ids)
	for _, id := range ids {
		m := media[id]
		slot, series := inferSlot(m)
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
			base := strings.TrimSpace(catalogYear.ReplaceAllString(filmBase(m), ""))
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
			key := "auto-" + digest(k)
			p, ok = index[key]
			if !ok {
				p = add(cinemaShelf{ID: key, Name: name})
			}
			automatic[k] = p
		}
		out[p].Items = append(out[p].Items, id)
	}
	for i := range out {
		g := &out[i]
		g.Revision = l.Revision
		fillShelf(g, media)
	}
	return out
}

func shelfData(ctx context.Context, tx *sql.Tx, a cinemaActor, l cinemaLayout, legacy []cinemaCollection) ([]cinemaShelf, map[string]cinemaMeta, error) {
	media := map[string]cinemaMeta{}
	if a.Restricted || a.age < 18 || l.Options.Original {
		return nil, media, nil
	}
	rows, e := tx.QueryContext(ctx, `SELECT id,metadata FROM cinema_objects WHERE owner=$1 AND concealed=$2 AND age<=$3 AND purpose='video' AND state='ready' ORDER BY id`, a.ID, a.hidden(), a.age)
	if e != nil {
		return nil, nil, e
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var raw []byte
		var m cinemaMeta
		if e = rows.Scan(&id, &raw); e != nil {
			return nil, nil, e
		}
		b, e := cinemaCrypt(a.ID, a.hidden(), "metadata/"+id, raw, false)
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
	return makeShelves(media, legacy, l), media, nil
}
func pickShelf(groups []cinemaShelf, id string) *cinemaShelf {
	for i := range groups {
		if groups[i].ID == id {
			return &groups[i]
		}
	}
	return nil
}
func mediaShelf(groups []cinemaShelf, id string) *cinemaShelf {
	for i := range groups {
		if slices.Contains(groups[i].Items, id) {
			return &groups[i]
		}
	}
	return nil
}
func validLang(s string) bool {
	return slices.Contains([]string{"eng", "ara", "fra", "deu", "spa", "ita", "jpn", "kor", "tur", "por", "rus", "hin", "zho", "nld"}, s)
}

// Keep a single server-generated snapshot inside the encrypted layout.
// The client cannot supply a prior layout, mutate access or revive media.
// Artwork replacements and sharing actions invalidate the snapshot.
func (l *cinemaLayout) rememberGroups(now time.Time) error {
	groups, err := json.Marshal(l.Groups)
	if err != nil {
		return err
	}
	l.Previous = groups
	l.UndoUntil = now.Add(24 * time.Hour).Unix()
	return nil
}
func (l *cinemaLayout) undoGroups(now time.Time) error {
	if len(l.Previous) == 0 || now.Unix() >= l.UndoUntil {
		return problem{409, "The prior grouping expired. Refresh the library."}
	}
	var groups []cinemaShelf
	if err := json.Unmarshal(l.Previous, &groups); err != nil {
		return err
	}
	l.Groups = groups
	l.Previous = nil
	l.UndoUntil = 0
	return nil
}

func putLayout(ctx context.Context, tx *sql.Tx, a cinemaActor, in cinemaInput) (any, error) {
	if a.Restricted || a.age < 18 {
		return nil, forbidden
	}
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(42951083)"); err != nil {
		return nil, err
	}
	l, e := readLayout(ctx, tx, a)
	if e != nil {
		return nil, e
	}
	changed := problem{409, "Your library changed. Reopen the collection to update it."}
	if in.Version != l.Revision {
		return nil, changed
	}
	id := in.Shelf.ID
	refresh := []string{}
	if in.Operation == "share" || in.Collection.CoverPhoto != nil {
		l.Previous, l.UndoUntil = nil, 0
	} else if in.Operation == "edit" || in.Operation == "create" || in.Operation == "reset" {
		if e = l.rememberGroups(time.Now()); e != nil {
			return nil, e
		}
	}
	if !a.hidden() && id != "" && (in.Operation == "edit" || in.Operation == "reset") {
		if old := pickShelf(l.Groups, id); old != nil && !old.Household {
			if e = saveVersion(ctx, tx, a.ID, "cinema", id, "collection", l.Revision, *old, in.Operation == "reset"); e != nil {
				return nil, e
			}
		}
	}
	switch in.Operation {
	case "undo":
		if !in.Confirm {
			return nil, bad("Confirm previous grouping")
		}
		if err := l.undoGroups(time.Now()); err != nil {
			return nil, err
		}
	case "options":
		p := in.Options
		if !slices.Contains([]string{"", "sans", "serif", "mono"}, p.Typeface) || !slices.Contains([]string{"", "white", "yellow", "mint"}, p.Ink) || !slices.Contains([]string{"", "black", "navy", "brown"}, p.Backing) || !validLang(p.Primary) || p.Secondary != "" && (!validLang(p.Secondary) || p.Primary == p.Secondary) || p.Font < 60 || p.Font > 200 || p.Bottom < 0 || p.Bottom > 40 || p.Opacity < 0 || p.Opacity > 100 {
			return nil, bad("Check your caption preferences")
		}
		o := l.Options
		if !a.hidden() && (p.Primary != o.Primary || p.Secondary != o.Secondary || p.Hearing != o.Hearing || p.Embedded != o.Embedded || p.Retry != o.Retry || p.Auto != o.Auto || o.Original != p.Original) {
			if _, e = tx.ExecContext(ctx, `DELETE FROM cinema_caption_jobs j USING cinema_objects o WHERE j.item=o.id AND o.owner=$1`, a.ID); e != nil {
				return nil, e
			}
		}
		l.Options = p
	case "edit", "create", "share":
		legacy, _, e := cinemaCollections(ctx, tx, a)
		if e != nil {
			return nil, e
		}
		groups, media, e := shelfData(ctx, tx, a, l, legacy)
		if e != nil {
			return nil, e
		}
		old := pickShelf(groups, id)
		if in.Operation == "create" && id == "" {
			id = "custom-" + randomID()
			in.Shelf.ID = id
			old = &cinemaShelf{ID: id}
		}
		if old == nil || (in.Operation != "share" && in.Shelf.Revision != l.Revision) {
			return nil, changed
		}
		if in.Operation == "share" {
			if a.hidden() || !slices.Equal(old.Items, in.Shelf.Items) || in.Shared && !in.Confirm {
				return nil, forbidden
			}
			old.Household = in.Shared
			in.Shelf = *old
		}
		g := in.Shelf
		g.Household = old.Household
		if len(g.Sections) > 500 {
			return nil, bad("Too many sections")
		}
		for key, name := range g.Sections {
			n, err := strconv.Atoi(key)
			if err != nil || n < 0 || n > 9999 || strconv.Itoa(n) != key || len(name) > 160 || strings.TrimSpace(name) == "" {
				return nil, bad("Check section names")
			}
		}
		g.Name = strings.TrimSpace(g.Name)
		if g.Name == "" || len(g.Name) > 1000 || len(g.Items) == 0 || len(g.Items) > 20000 || !slices.Contains(screenTypes, g.Type) || !slices.Contains([]string{"episodes", "release", "chronological", "manual"}, g.Order) {
			return nil, bad("Check the collection name, type and order")
		}
		ids := map[string]bool{}
		slots := map[string]cinemaSlot{}
		for _, item := range g.Items {
			if _, ok := media[item]; !ok || ids[item] {
				return nil, changed
			}
			ids[item] = true
			if s, ok := g.Slots[item]; ok {
				if s.Through != 0 && (s.Through < s.Episode || s.Through > s.Episode+30) || s.Episode < 0 || s.Episode > 99999 || s.Season < 0 || s.Season > 9999 || s.Chronology < 0 || s.Chronology > 99999 || s.Part < 0 || s.Part > 99999 {
					return nil, bad("Check the season or installment number")
				}
				if g.Type == "Movie" {
					s.Part = 1
				}
				slots[item] = s
			}
		}
		for _, v := range old.Items {
			if !ids[v] {
				return nil, changed
			}
		}
		if in.Operation != "share" && g.Household && !in.Confirm && slices.ContainsFunc(g.Items, func(item string) bool { return !slices.Contains(old.Items, item) }) {
			return nil, bad("Confirm adding titles to a shared collection")
		}
		changeAccess := in.Operation == "share" || (g.Household && in.Confirm && slices.ContainsFunc(g.Items, func(item string) bool { return !slices.Contains(old.Items, item) }))
		if !a.hidden() && changeAccess {
			l.Previous, l.UndoUntil = nil, 0
			if _, e = tx.ExecContext(ctx, "UPDATE cinema_objects SET share=$3,version=version+1,changed=now() WHERE owner=$1 AND id=ANY($2) AND NOT concealed AND state='ready' AND share<>$3", a.ID, g.Items, g.Household); e != nil {
				return nil, e
			}
		}
		// Only existing, authorized artwork can be inherited. Never accept a
		// client-supplied cover id or source reference.
		g.CoverID = old.CoverID
		g.CoverStamp = old.CoverStamp
		g.HasCover = old.HasCover
		g.Sources = slices.Clone(old.Sources)
		g.Seasons = map[string]string{}
		for k, v := range old.Seasons {
			g.Seasons[k] = v
		}
		g.Slots = slots
		g.Custom = true
		if photo := in.Collection.CoverPhoto; photo != nil && in.Operation != "share" {
			key := "art-" + digest(id+"/"+in.SeasonArt)
			if in.SeasonArt != "" {
				num, err := strconv.Atoi(in.SeasonArt)
				if err != nil || num < 0 || num > 9999 {
					return nil, bad("Choose a season")
				}
			}
			if len(*photo) == 0 {
				key = ""
			} else {
				data, _, err := preparePhoto(bytes.NewReader(*photo), 1440, 0)
				if err != nil {
					return nil, err
				}
				sealed, err := cinemaCrypt(a.ID, a.hidden(), "layout-art/"+key, data, true)
				if err != nil {
					return nil, err
				}
				_, err = tx.ExecContext(ctx, `INSERT INTO cinema_art(owner,concealed,id,image) VALUES($1,$2,$3,$4) ON CONFLICT(owner,concealed,id) DO UPDATE SET image=excluded.image`, a.ID, a.hidden(), key, sealed)
				if err != nil {
					return nil, err
				}
				if a.quota > 0 {
					var used int64
					if err = tx.QueryRowContext(ctx, "SELECT coalesce(sum(bytes),0) FROM cinema_storage WHERE owner=$1", a.ID).Scan(&used); err != nil {
						return nil, err
					}
					if used > int64(a.quota)<<20 {
						return nil, problem{413, "Cinema storage is full"}
					}
				}
			}
			if in.SeasonArt == "" {
				g.CoverID = key
				g.CoverStamp = randomID()
				g.HasCover = key != ""
			} else {
				g.Seasons[in.SeasonArt] = key
			}
			if key == "" {
				_, e = tx.ExecContext(ctx, "DELETE FROM cinema_art WHERE owner=$1 AND concealed=$2 AND id=$3", a.ID, a.hidden(), "art-"+digest(id+"/"+in.SeasonArt))
				if e != nil {
					return nil, e
				}
			}
		}
		fillShelf(&g, media)
		if in.Operation != "share" {
			refresh = slices.Clone(g.Items)
		}
		// Keep temporarily removed titles in the layout so restoring a file
		// restores its slot. Never alter the source memberships.
		next := []cinemaShelf{}
		for _, prior := range l.Groups {
			if prior.ID == id {
				for _, v := range prior.Items {
					if _, ok := media[v]; !ok {
						g.Items = append(g.Items, v)
						g.Slots[v] = prior.Slots[v]
					}
				}
			} else if len(prior.Items) > 0 {
				next = append(next, prior)
			}
		}
		l.Groups = append([]cinemaShelf{g}, next...)
	case "reset":
		if !in.Confirm {
			return nil, bad("Confirm reset")
		}
		for _, group := range l.Groups {
			if group.ID == id && group.Household {
				return nil, bad("Stop sharing before resetting this collection")
			}
		}
		l.Groups = slices.DeleteFunc(l.Groups, func(g cinemaShelf) bool {
			if g.ID == id {
				refresh = g.Items
				return true
			}
			return false
		})
	default:
		return nil, missing
	}
	l.Revision++
	raw, e := json.Marshal(l)
	if e != nil {
		return nil, e
	}
	buf, e := cinemaCrypt(a.ID, a.hidden(), "cinema-layout", raw, true)
	if e != nil {
		return nil, e
	}
	_, e = tx.ExecContext(ctx, `INSERT INTO cinema_layouts(owner,concealed,payload,revision) VALUES($1,$2,$3,$4) ON CONFLICT(owner,concealed) DO UPDATE SET payload=excluded.payload,revision=excluded.revision`, a.ID, a.hidden(), buf, l.Revision)
	if e == nil && len(refresh) > 0 && !a.hidden() {
		_, e = tx.ExecContext(ctx, "DELETE FROM cinema_caption_jobs WHERE item=ANY($1)", refresh)
	}
	return fields{"id": id, "revision": l.Revision}, e
}
func layoutCover(ctx context.Context, tx *sql.Tx, a cinemaActor, id string) (any, error) {
	if a.Restricted || a.age < 18 {
		return nil, forbidden
	}
	l, e := readLayout(ctx, tx, a)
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
		e = tx.QueryRowContext(ctx, `SELECT image FROM cinema_art WHERE owner=$1 AND concealed=$2 AND id=$3 AND EXISTS(SELECT FROM cinema_objects WHERE owner=$1 AND concealed=$2 AND state='ready' AND purpose='video' AND age<=$4 AND id=ANY($5))`, a.ID, a.hidden(), id, a.age, g.Items).Scan(&data)
		if errors.Is(e, sql.ErrNoRows) {
			return nil, missing
		}
		if e != nil {
			return nil, e
		}
		b, e := cinemaCrypt(a.ID, a.hidden(), "layout-art/"+id, data, false)
		return fields{"image": b}, e
	}
	return nil, missing
}
