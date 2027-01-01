package system

import (
	"database/sql"
	"errors"
	"lifeos/backend/internal/platform"
	researchpkg "lifeos/backend/research"
	"maps"
	"strings"
)

func DeskPapers(a platform.AppRequest, term string, saved bool, refs map[string]string) ([]platform.Fields, error) {
	_, s, e := researchpkg.ResearchLoad(a)
	if e != nil {
		return nil, e
	}
	out := []platform.Fields{}
	clean := researchpkg.ResearchNormalize(term)
	appendPassage := func(batch, id, title, anchor, snippet string) {
		ref := strings.Join([]string{batch, id, anchor}, "#")
		tags, ok := refs["research/"+ref]
		if saved && (!ok || !strings.Contains(researchpkg.ResearchNormalize(title+" "+snippet+" "+tags), clean)) {
			return
		}
		out = append(out, platform.Fields{"app": "research", "kind": "Paper", "id": id, "archive": batch, "anchor": anchor, "title": title + " — " + researchpkg.ResearchClip(snippet, 160), "version": 0, "ref": ref, "saved": ok, "tags": tags})
	}
	if saved {
		activeBatch := map[string]bool{}
		for batch := range maps.Values(s.Active) {
			activeBatch[batch] = true
		}
		for k := range refs {
			raw, ok := strings.CutPrefix(k, "research/")
			if !ok {
				continue
			}
			parts := strings.Split(raw, "#")
			if len(parts) != 3 {
				continue
			}
			if !activeBatch[parts[0]] {
				continue
			}
			p, e := researchpkg.ResearchPaperFor(a, parts[0], parts[1])
			if e != nil {
				if errors.Is(e, sql.ErrNoRows) {
					continue
				}
				return nil, e
			}
			for _, passage := range p.Passages {
				if passage.ID == parts[2] {
					appendPassage(parts[0], p.Doc.ID, p.Doc.Title, passage.ID, passage.Text)
					break
				}
			}
		}
		return out, nil
	}
	if clean == "" || len(clean) > 300 || len(strings.Fields(clean)) > 16 {
		return nil, nil
	}
	res, e := researchpkg.ResearchSearch(a, s, researchpkg.ResearchInput{Query: researchpkg.ResearchQuery{Text: clean}})
	if e != nil {
		return nil, e
	}
	for _, h := range res.(platform.Fields)["items"].([]researchpkg.ResearchHit) {
		if h.Anchor != "" && h.Score > 0 {
			appendPassage(h.Batch, h.ID, h.Title, h.Anchor, h.Snippet)
		}
	}
	return out, nil
}
