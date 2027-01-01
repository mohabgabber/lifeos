package research

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Pair records using both kind and stable ID. No text matching or inference:
// an ID replacement is an addition and a removal, never an assumed correction.
type paperRecord struct {
	kind, id string
	anchors  []string
	values   map[string]string
}

type changedField struct {
	Name   string `json:"name"`
	Before string `json:"before"`
	After  string `json:"after"`
}

type paperChange struct {
	Kind    string         `json:"kind"`
	ID      string         `json:"id"`
	Action  string         `json:"action"`
	Fields  []changedField `json:"fields"`
	Anchors []string       `json:"anchors"`
}

type paperComparison struct {
	Revision        int           `json:"revision"`
	OriginalChanged bool          `json:"originalChanged"`
	Total           int           `json:"total"`
	Offset          int           `json:"offset"`
	Size            int           `json:"size"`
	Items           []paperChange `json:"items"`
}

func describePaper(p ResearchPaper) []paperRecord {
	var rows []paperRecord
	join := func(list []string) string { return strings.Join(list, ", ") }
	for _, c := range p.Claims {
		rows = append(rows, paperRecord{"Claim", c.ID, c.Anchors, map[string]string{
			"Claim": c.Text, "Evidence": c.Status, "Provenance": c.Provenance, "Rationale": c.Rationale, "Review": c.Review, "Sources": join(c.Anchors), "Terms": join(c.Terms), "Language": c.Language,
		}})
	}
	for _, v := range p.Passages {
		rows = append(rows, paperRecord{"Passage", v.ID, []string{v.ID}, map[string]string{
			"Text": v.Text, "Page": strconv.Itoa(v.Page), "Section": v.Section, "OCR": strconv.FormatBool(v.OCR), "Text range": fmt.Sprintf("%d–%d", v.Start, v.End), "Location": fmt.Sprint(v.Box),
		}})
	}
	d := p.Doc
	rows = append(rows, paperRecord{"Publication", d.ID, nil, map[string]string{
		"Title": d.Title, "DOI": d.DOI, "Authors": join(d.Authors), "Publication": d.Publication, "Year": strconv.Itoa(d.Year), "Volume": d.Volume, "Issue": d.Issue, "Pages": d.Pages, "Edition": d.Edition, "Language": d.Language, "Type": d.Type, "Topics": join(d.Topics),
	}})
	v := d.Analysis
	rows = append(rows, paperRecord{"Prepared analysis", d.ID, nil, map[string]string{
		"Overview": v.Overview, "Technical notes": v.Technical, "Method": v.Method, "Sample": v.Sample, "Dates": v.Dates, "Intervention": v.Intervention, "Measures": v.Measures, "Assumptions": v.Assumptions, "Results": v.Results, "Limitations": v.Limitations, "Critique": v.Critique, "Replication": v.Replication, "Questions": v.Questions, "Language": v.Language,
	}})
	for _, a := range p.Authors {
		rows = append(rows, paperRecord{"Author", a.ID, nil, map[string]string{"Name": a.Name, "Affiliation": a.Affiliation, "Identifier": a.Identifier}})
	}
	for _, e := range p.Exhibits {
		rows = append(rows, paperRecord{"Exhibit", e.ID, []string{e.Anchor}, map[string]string{"Title": e.Title, "Kind": e.Kind, "Text": e.Text, "Equation": e.LaTeX, "Variables": e.Variables, "Units": e.Units, "Example": strconv.FormatBool(e.Example), "Source": e.Anchor}})
	}
	for _, r := range p.References {
		rows = append(rows, paperRecord{"Reference", r.ID, nil, map[string]string{"Citation": r.Citation, "DOI": r.DOI, "Target": r.Target}})
	}
	for _, t := range p.Terms {
		rows = append(rows, paperRecord{"Term", t.ID, t.Anchors, map[string]string{"Name": t.Name, "Aliases": join(t.Aliases), "Definition": t.Simple, "Technical notes": t.Technical, "Sources": join(t.Anchors), "Language": t.Language}})
	}
	return rows
}

func ComparePapers(before, after ResearchPaper, revision, offset int) paperComparison {
	out := paperComparison{Revision: revision, OriginalChanged: before.SHA != after.SHA, Offset: offset, Size: 8, Items: []paperChange{}}
	type key struct{ kind, id string }
	old := describePaper(before)
	remaining := make(map[key]paperRecord, len(old))
	for _, r := range old {
		remaining[key{r.kind, r.id}] = r
	}
	emit := func(r, prev paperRecord, action string) {
		changed := action != "Edited"
		values := r.values
		if action == "Removed" {
			values = prev.values
		}
		var fields []changedField
		for name := range values {
			from, to := prev.values[name], r.values[name]
			if from == to {
				continue
			}
			changed = true
			if out.Total >= offset && len(out.Items) < out.Size {
				fields = append(fields, changedField{name, from, to})
			}
		}
		if !changed {
			return
		}
		if out.Total >= offset && len(out.Items) < out.Size {
			slices.SortFunc(fields, func(a, b changedField) int { return strings.Compare(a.Name, b.Name) })
			out.Items = append(out.Items, paperChange{Kind: r.kind, ID: r.id, Action: action, Fields: fields, Anchors: r.anchors})
		}
		out.Total++
	}
	for _, r := range describePaper(after) {
		k := key{r.kind, r.id}
		if prev, ok := remaining[k]; ok {
			emit(r, prev, "Edited")
			delete(remaining, k)
		} else {
			emit(r, paperRecord{}, "Added")
		}
	}
	for _, r := range old {
		if _, ok := remaining[key{r.kind, r.id}]; ok {
			emit(paperRecord{kind: r.kind, id: r.id}, r, "Removed")
		}
	}
	return out
}
