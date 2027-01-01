package research

import (
	"fmt"
	"lifeos/backend/internal/platform"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var researchEscape = regexp.MustCompile(`[\\{}%#$&_~^]`)

func researchBibliography(p ResearchPaper, style string, n int) string {
	d := p.Doc
	names := []string{}
	for _, a := range p.Authors {
		names = append(names, a.Name)
	}
	author := strings.Join(names, ", ")
	if author == "" {
		author = "[Author missing]"
	}
	year := "n.d."
	if d.Year > 0 {
		year = strconv.Itoa(d.Year)
	}
	journal := d.Publication
	if journal == "" {
		journal = "[Publication missing]"
	}
	if d.Volume != "" {
		journal += ", " + d.Volume
	}
	if d.Issue != "" {
		journal += "(" + d.Issue + ")"
	}
	if d.Pages != "" {
		journal += ", " + d.Pages
	}
	doi := ""
	if d.DOI != "" {
		doi = " https://doi.org/" + strings.TrimPrefix(d.DOI, "https://doi.org/")
	}
	switch style {
	case "Harvard":
		return fmt.Sprintf("%s (%s) ‘%s’, %s.%s", author, year, d.Title, journal, doi)
	case "IEEE":
		return fmt.Sprintf("[%d] %s, “%s,” %s, %s.%s", n, author, d.Title, journal, year, doi)
	case "BibTeX":
		esc := func(v string) string {
			return researchEscape.ReplaceAllStringFunc(strings.Join(strings.Fields(v), " "), func(c string) string { return "\\" + c })
		}
		out := fmt.Sprintf("@article{ref%d_%s,\n  title = {%s}", n, d.ID, esc(d.Title))
		for _, v := range [][2]string{{"author", strings.Join(names, " and ")}, {"journal", d.Publication}, {"year", year}, {"volume", d.Volume}, {"number", d.Issue}, {"pages", d.Pages}, {"doi", d.DOI}} {
			if v[1] != "" && v[1] != "n.d." {
				out += ",\n  " + v[0] + " = {" + esc(v[1]) + "}"
			}
		}
		return out + "\n}"
	default:
		return fmt.Sprintf("%s (%s). %s. %s.%s", author, year, d.Title, journal, doi)
	}
}

func researchExport(a platform.AppRequest, hits []ResearchHit, in ResearchInput) (any, error) {
	if !slices.Contains([]string{"APA", "Harvard", "IEEE", "BibTeX", "Evidence"}, in.Style) || len(in.Keys) > 500 {
		return nil, platform.Bad("Select a bibliography format")
	}
	var entries []string
	size := 0
	for _, h := range hits {
		if len(in.Keys) > 0 && !slices.Contains(in.Keys, h.Batch+"/"+h.ID) {
			continue
		}
		if len(entries) >= 500 {
			return nil, platform.Bad("Filter the export to 500 sources")
		}
		p, e := ResearchPaperFor(a, h.Batch, h.ID)
		if e != nil {
			return nil, e
		}
		text := researchBibliography(p, in.Style, len(entries)+1)
		if in.Style == "Evidence" {
			text += "\n" + h.Package + " / " + h.ID + " · SHA-256 " + p.SHA
			for _, claim := range p.Claims {
				text += "\n- " + claim.Status + " (" + claim.Provenance + ") " + claim.Text + " — " + claim.Rationale
				for _, v := range p.Passages {
					if slices.Contains(claim.Anchors, v.ID) {
						text += fmt.Sprintf(" [%s, p. %d, %s]", v.ID, v.Page, v.Section)
					}
				}
			}
		}
		size += len(text)
		if size > 4<<20 {
			return nil, platform.Bad("Narrow the export to 4 MiB")
		}
		entries = append(entries, text)
	}
	return platform.Fields{"text": strings.Join(entries, "\n\n"), "count": len(entries)}, nil
}
