package research

import (
	"lifeos/backend/internal/platform"
	"strings"
)

// Only links in the active paper's own approved generation can be followed.
// Keep a bibliography-only record when a target was missing or excluded.
type researchLink struct {
	ID       string `json:"id,omitempty"`
	Title    string `json:"title"`
	Citation string `json:"citation,omitempty"`
	DOI      string `json:"doi,omitempty"`
	Records  int    `json:"records"`
}

type researchNetwork struct {
	Cites       int            `json:"cites"`
	CitedBy     int            `json:"citedBy"`
	Unavailable int            `json:"unavailable"`
	Direction   string         `json:"direction"`
	Offset      int            `json:"offset"`
	Size        int            `json:"size"`
	Links       []researchLink `json:"links"`
}

func ResearchCitations(p ResearchPaper, b ResearchBatch, in ResearchInput) (researchNetwork, error) {
	out := researchNetwork{Direction: in.Direction, Offset: in.Offset, Size: 10, Links: []researchLink{}}
	if in.Offset < 0 || in.Offset > 1000000 {
		return out, platform.Bad("Choose a page of citations")
	}
	titles := map[string]string{}
	for _, r := range b.Rows {
		if r.Exclude == "" && r.ID != "" {
			titles[r.ID] = r.Title
		}
	}
	if _, ok := titles[p.Doc.ID]; !ok {
		return out, platform.Missing
	}
	groups := map[string][]researchLink{}
	insert := func(links []ResearchReference, incoming bool) {
		seen := map[string]int{}
		for _, ref := range links {
			k, id := "cites", ref.Target
			if incoming {
				if ref.Target != p.Doc.ID {
					continue
				}
				k, id = "citedBy", ref.Source
			} else if ref.Source != p.Doc.ID {
				continue
			}
			title, available := titles[id]
			if !available {
				if incoming {
					continue
				}
				groups["unavailable"] = append(groups["unavailable"], researchLink{Title: ref.Citation, DOI: ResearchClip(ref.DOI, 250), Records: 1})
				continue
			}
			if i, ok := seen[id]; ok {
				groups[k][i].Records++
				continue
			}
			seen[id] = len(groups[k])
			link := researchLink{ID: id, Title: title, Records: 1}
			if !incoming {
				if !strings.EqualFold(title, ref.Citation) {
					link.Citation = ref.Citation
				}
				link.DOI = ResearchClip(ref.DOI, 250)
			}
			groups[k] = append(groups[k], link)
		}
	}
	insert(p.References, false)
	insert(p.Backlinks, true)
	out.Cites, out.CitedBy, out.Unavailable = len(groups["cites"]), len(groups["citedBy"]), len(groups["unavailable"])
	switch out.Direction {
	case "":
		out.Direction = "cites"
		if out.Cites == 0 && out.CitedBy > 0 {
			out.Direction = "citedBy"
		} else if out.Cites == 0 && out.Unavailable > 0 {
			out.Direction = "unavailable"
		}
	case "cites", "citedBy", "unavailable":
	default:
		return out, platform.Bad("Choose a citation direction")
	}
	links := groups[out.Direction]
	if in.Offset < len(links) {
		out.Links = links[in.Offset:min(in.Offset+out.Size, len(links))]
	}
	return out, nil
}
