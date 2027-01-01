package research

import (
	"slices"
	"strings"
)

// Build definitions from the same approved, filtered index rows as the hits.
// A spelling suggestion alone is never a definition, and separate packages
// can assign the same name to unrelated concepts.
type conceptOverview struct {
	Batch   string          `json:"batch"`
	Package string          `json:"package_id"`
	Term    researchTerm    `json:"term"`
	Sources []conceptSource `json:"sources"`
	Related []string        `json:"related"`
}

type conceptSource struct {
	ID       string            `json:"id"`
	Title    string            `json:"title"`
	Year     int               `json:"year"`
	Method   string            `json:"method"`
	Anchor   string            `json:"anchor"`
	Page     int               `json:"page"`
	Claims   []ResearchClaim   `json:"claims"`
	Exhibits []researchExhibit `json:"exhibits"`
	More     bool              `json:"more"`
}

type conceptList struct {
	query     string
	groups    []*conceptOverview
	count     int
	truncated bool
}

func (l *conceptList) collect(h ResearchHit, p ResearchPaper, status string) {
	if l.query == "" || l.truncated {
		return
	}
	for _, t := range p.Terms {
		if ResearchNormalize(t.Name) != l.query && !slices.ContainsFunc(t.Aliases, func(s string) bool { return ResearchNormalize(s) == l.query }) {
			continue
		}
		if len(t.Anchors) == 0 {
			continue
		}
		if l.count >= 100 {
			l.truncated = true
			return
		}
		first := t.Anchors[0]
		src := conceptSource{ID: h.ID, Title: h.Title, Method: h.Method, Year: h.Year, Anchor: first}
		for _, point := range p.Passages {
			if point.ID == first {
				src.Page = point.Page
				break
			}
		}
		if src.Page < 1 {
			continue
		}
		links := map[string]bool{}
		for _, id := range t.Anchors {
			links[id] = true
		}
		related := map[string]bool{}
		for _, c := range p.Claims {
			if !slices.Contains(c.Terms, t.ID) || status != "" && c.Status != status {
				continue
			}
			if len(src.Claims) == 4 {
				src.More = true
				break
			}
			for _, id := range c.Terms {
				if id != t.ID {
					related[id] = true
				}
			}
			for _, id := range c.Anchors {
				links[id] = true
			}
			c.Text = ResearchClip(c.Text, 400)
			c.Rationale = ResearchClip(c.Rationale, 240)
			c.Review = ResearchClip(c.Review, 120)
			c.Anchors = c.Anchors[:1]
			c.Terms = nil
			src.Claims = append(src.Claims, c)
		}
		if status != "" && len(src.Claims) == 0 {
			continue
		}
		for _, x := range p.Exhibits {
			if !links[x.Anchor] {
				continue
			}
			if len(src.Exhibits) == 3 {
				src.More = true
				break
			}
			src.Exhibits = append(src.Exhibits, researchExhibit{ID: x.ID, Anchor: x.Anchor, Kind: x.Kind, Title: ResearchClip(x.Title, 150), Example: x.Example})
		}
		var group *conceptOverview
		for _, g := range l.groups {
			if h.Batch == g.Batch && t.ID == g.Term.ID {
				group = g
				break
			}
		}
		if group == nil {
			if len(l.groups) >= 8 {
				l.truncated = true
				return
			}
			t.Anchors = nil
			group = &conceptOverview{Batch: h.Batch, Package: h.Package, Term: t}
			l.groups = append(l.groups, group)
		}
		for _, r := range p.Terms {
			if len(group.Related) >= 10 {
				break
			}
			if related[r.ID] && !slices.Contains(group.Related, r.Name) {
				group.Related = append(group.Related, r.Name)
			}
		}
		group.Sources = append(group.Sources, src)
		l.count++
	}
}

func (l *conceptList) timeline() {
	for _, g := range l.groups {
		slices.SortFunc(g.Sources, func(a, b conceptSource) int {
			if a.Year != b.Year {
				if a.Year == 0 {
					return 1
				}
				if b.Year == 0 {
					return -1
				}
				return a.Year - b.Year
			}
			return strings.Compare(a.ID, b.ID)
		})
		slices.Sort(g.Related)
	}
}
