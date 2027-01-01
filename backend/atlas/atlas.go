package atlas

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"lifeos/backend/internal/platform"
	"lifeos/backend/storage"
	"math"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

const AtlasVersion = "1.2"

var AtlasYears = []int{-3000, -1500, -500, -200, 100, 500, 800, 1000, 1200, 1492, 1700, 1800, 1914, 1945, 2000}

type atlasRegion struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Span   float64 `json:"span"`
	Height float64 `json:"height"`
}

var atlasRegions = []atlasRegion{{"world", "World", 180, 90, 360, 180}, {"med", "Mediterranean", 199, 53, 75, 45}, {"africa", "Africa", 200, 88, 90, 93}, {"asia", "Asia", 271, 58, 137, 102}, {"americas", "Americas", 89, 78, 151, 150}, {"europe", "Europe", 197, 37, 77, 47}}

type AtlasGeometry struct {
	Land string              `json:"land"`
	Maps map[int][][3]string `json:"maps"`
}

type atlasMeta struct {
	atlasRegion
	Size    int    `json:"size"`
	Hash    string `json:"hash"`
	Version string `json:"version"`
}

type atlasPack struct {
	Meta atlasMeta `json:"-"`
	Text string    `json:"-"`
}

type AtlasBookmark struct {
	ID     string  `json:"id"`
	Title  string  `json:"title"`
	Year   int     `json:"year"`
	Other  int     `json:"other"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Span   float64 `json:"span"`
	Region string  `json:"region"`
}

func atlasDate(y int) bool { return y != 0 && y >= -3000 && y <= 2000 }

// The source file uses a closed, absolute M x,y ... Z subset, in a 360 by 180 plane.
func AtlasBounds(d string) ([4]float64, error) {
	b := [4]float64{360, 180, 0, 0}
	if len(d) < 10 || len(d) > 180000 || !strings.HasSuffix(d, "Z") {
		return b, fmt.Errorf("invalid atlas outline")
	}
	for _, part := range strings.Split(strings.TrimSuffix(d, "Z"), "Z") {
		part = strings.TrimSpace(part)
		if !strings.HasPrefix(part, "M") {
			return b, fmt.Errorf("unclosed atlas ring")
		}
		pts := strings.Fields(part[1:])
		if len(pts) < 3 {
			return b, fmt.Errorf("short atlas ring")
		}
		for _, pt := range pts {
			sx, sy, ok := strings.Cut(pt, ",")
			if !ok || strings.Trim(pt, "-0123456789.,") != "" {
				return b, fmt.Errorf("invalid coordinate")
			}
			x, e := strconv.ParseFloat(sx, 64)
			y, f := strconv.ParseFloat(sy, 64)
			if e != nil || f != nil || x < 0 || x > 360 || y < 0 || y > 180 {
				return b, fmt.Errorf("point outside atlas")
			}
			b[0] = math.Min(x, b[0])
			b[1] = math.Min(y, b[1])
			b[2] = math.Max(x, b[2])
			b[3] = math.Max(y, b[3])
		}
	}
	return b, nil
}

var AtlasLoad = sync.OnceValues(buildAtlas)

func ValidateAtlasGuide(guide []byte) error {
	var g struct {
		Sources, SourceNames map[string]string
		Places               []struct {
			ID, Name, About string
			Names           []struct {
				From, To     int
				Name, Source string
			}
			X, Y, Span     float64
			From, To, Year int
			Sources        []string
			Events         []struct {
				From, To                     int
				Layer, Title, Detail, Source string
				Approx                       bool
			}
		}
		Journeys []struct {
			Name  string
			Stops []string
		}
		Routes []struct {
			Name, Source, Layer string
			From, To            int
			Points              [][2]float64
		}
	}
	if json.Unmarshal(guide, &g) != nil || len(g.Places) == 0 {
		return fmt.Errorf("missing atlas sources")
	}
	ids := map[string]bool{}
	for _, v := range g.Sources {
		u, e := url.Parse(v)
		if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			return fmt.Errorf("invalid citation")
		}
	}
	for _, p := range g.Places {
		if strings.TrimSpace(p.About) == "" || len(p.Events) == 0 || p.ID == "" || ids[p.ID] || p.Name == "" || len(p.Sources) == 0 || p.X < 0 || p.X > 360 || p.Y < 0 || p.Y > 180 || !atlasDate(p.From) || !atlasDate(p.To) || !atlasDate(p.Year) || p.Year < p.From || p.Year > p.To || p.Span < 8 || p.Span > 360 {
			return fmt.Errorf("invalid atlas place %s", p.ID)
		}
		ids[p.ID] = true
		for _, id := range p.Sources {
			if g.Sources[id] == "" {
				return fmt.Errorf("missing source")
			}
		}
		last := p.From - 1
		for _, n := range p.Names {
			if !atlasDate(n.From) || !atlasDate(n.To) || n.From <= last || n.To < n.From || n.To > p.To || strings.TrimSpace(n.Name) == "" || !slices.Contains(p.Sources, n.Source) || g.SourceNames[n.Source] == "" {
				return fmt.Errorf("invalid name period for %s", p.ID)
			}
			last = n.To
		}
		events := map[string]bool{}
		for _, e := range p.Events {
			if events[e.Title] {
				return fmt.Errorf("duplicate event for %s", p.ID)
			}
			events[e.Title] = true
			if e.Source != "" && (!slices.Contains(p.Sources, e.Source) || g.SourceNames[e.Source] == "") {
				return fmt.Errorf("unattributed event for %s", p.ID)
			}
			if e.From > e.To || e.From < p.From || e.To > p.To || e.From == 0 || e.To == 0 || e.Title == "" || e.Detail == "" || (e.Layer != "Culture" && e.Layer != "Rule" && e.Layer != "Exchange" && e.Layer != "Movement") {
				return fmt.Errorf("invalid chronology for %s", p.ID)
			}
		}
	}
	journeys := map[string]bool{}
	for _, j := range g.Journeys {
		if journeys[j.Name] || strings.TrimSpace(j.Name) == "" {
			return fmt.Errorf("duplicate or unnamed journey")
		}
		journeys[j.Name] = true
		if len(j.Stops) < 2 {
			return fmt.Errorf("short journey")
		}
		seen := map[string]bool{}
		for _, id := range j.Stops {
			if seen[id] {
				return fmt.Errorf("duplicate stop in %s", j.Name)
			}
			seen[id] = true
			if !ids[id] {
				return fmt.Errorf("unknown stop")
			}
		}
	}
	for _, r := range g.Routes {
		if (r.Layer != "" && r.Layer != "Movement" && r.Layer != "Exchange") || g.Sources[r.Source] == "" || !atlasDate(r.From) || !atlasDate(r.To) || r.From > r.To || len(r.Points) < 2 {
			return fmt.Errorf("invalid route")
		}
		for _, p := range r.Points {
			if p[0] < 0 || p[0] > 360 || p[1] < 0 || p[1] > 180 {
				return fmt.Errorf("invalid route geometry")
			}
		}
	}
	return nil
}

func buildAtlas() (map[string]atlasPack, error) {
	// Load the separately licensed, editable map collection alongside the
	// application. Never compile third-party geometry into the executable.
	root := "backend/internal/atlas/"
	read := func(name string) ([]byte, error) { return os.ReadFile(root + name) }
	raw, err := read("maps.json")
	if err != nil {
		return nil, err
	}
	guide, err := read("guide.json")
	if err != nil {
		return nil, err
	}
	license, err := read("LICENSE")
	if err != nil {
		return nil, err
	}
	var full AtlasGeometry
	if !strings.Contains(string(license), "Version 3, 29 June 2007") || json.Unmarshal(raw, &full) != nil || len(full.Maps) != len(AtlasYears) {
		return nil, fmt.Errorf("missing atlas sources")
	}
	if _, e := AtlasBounds(full.Land); e != nil {
		return nil, e
	}
	if e := ValidateAtlasGuide(guide); e != nil {
		return nil, e
	}
	parts := map[string]map[int][][3]string{}
	for _, reg := range atlasRegions {
		parts[reg.ID] = map[int][][3]string{}
	}
	for _, year := range AtlasYears {
		rows := full.Maps[year]
		if len(rows) == 0 {
			return nil, fmt.Errorf("missing year %d", year)
		}
		seen := map[[2]string]bool{}
		for _, reg := range atlasRegions {
			parts[reg.ID][year] = [][3]string{}
		}
		for _, row := range rows {
			k := [2]string{row[0], row[2]}
			if seen[k] || row[0] == "" || len(row[0]) > 500 {
				return nil, fmt.Errorf("duplicate or invalid map entry at %d", year)
			}
			seen[k] = true
			b, e := AtlasBounds(row[2])
			if e != nil {
				return nil, fmt.Errorf("%d %s %w", year, row[0], e)
			}
			for _, r := range atlasRegions {
				// Retain complete geometry, including overlapping or disputed source regions.
				if b[2] >= r.X-r.Span/2 && b[0] <= r.X+r.Span/2 && b[3] >= r.Y-r.Height/2 && b[1] <= r.Y+r.Height/2 {
					parts[r.ID][year] = append(parts[r.ID][year], row)
				}
			}
		}
	}
	packs := map[string]atlasPack{}
	for _, r := range atlasRegions {
		payload, e := json.Marshal(platform.Fields{"region": r, "years": AtlasYears, "land": full.Land, "maps": parts[r.ID], "guide": json.RawMessage(guide), "license": string(license), "version": AtlasVersion, "credit": "Historical Basemaps · A. Ourednik · GPL v3 · simplified and regrouped. Modern coastlines from Natural Earth · public domain."})
		if e != nil {
			return nil, e
		}
		packs[r.ID] = atlasPack{atlasMeta{r, len(payload), fmt.Sprintf("%x", sha256.Sum256(payload)), AtlasVersion}, string(payload)}
	}
	return packs, nil
}

func AtlasRoutes(s *platform.Server, register func(string, platform.Endpoint)) {
	storage.RegisterApp(s, register, "atlas", strings.Fields("catalog pack save remove"), atlasAPI)
}

func atlasAPI(a platform.AppRequest, op string, r *http.Request) (any, error) {
	var in struct {
		Region string        `json:"region"`
		ID     string        `json:"id"`
		Mark   AtlasBookmark `json:"mark"`
	}
	if e := platform.Decode(r, &in); e != nil {
		return nil, e
	}
	packs, e := AtlasLoad()
	if e != nil {
		return nil, e
	}
	if op == "pack" {
		p, ok := packs[in.Region]
		if !ok {
			return nil, platform.Missing
		}
		return platform.Fields{"pack": p.Text}, nil
	}
	x, e := a.Personal("atlas", "bookmarks")
	if e != nil {
		return nil, e
	}
	marks := []AtlasBookmark{}
	if x.Version > 0 {
		if e = json.Unmarshal(x.Data, &marks); e != nil {
			return nil, e
		}
	}
	switch op {
	case "save":
		m := in.Mark
		m.Title = strings.TrimSpace(m.Title)
		if m.Title == "" || utf8.RuneCountInString(m.Title) > 100 || !atlasDate(m.Year) || m.Other != 0 && !atlasDate(m.Other) || m.X < 0 || m.X > 360 || m.Y < 0 || m.Y > 180 || m.Span < 5 || m.Span > 360 || packs[m.Region].Text == "" {
			return nil, platform.Bad("Choose a title, map and valid historical dates")
		}
		if len(marks) >= 200 {
			return nil, platform.Bad("Remove a bookmark first")
		}
		m.ID = platform.RandomID()
		marks = append([]AtlasBookmark{m}, marks...)
	case "remove":
		found := false
		for i, m := range marks {
			if m.ID == in.ID {
				marks = append(marks[:i], marks[i+1:]...)
				found = true
				break
			}
		}
		if !found {
			return nil, platform.Missing
		}
	case "catalog":
	default:
		return nil, platform.Missing
	}
	if op != "catalog" {
		if _, e = a.Save(x, marks); e != nil {
			return nil, e
		}
	}
	list := []atlasMeta{}
	for _, reg := range atlasRegions {
		list = append(list, packs[reg.ID].Meta)
	}
	return platform.Fields{"packs": list, "marks": marks}, nil
}
