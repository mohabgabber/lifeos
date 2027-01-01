package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"image"
	"maps"
	"strings"
	"time"
)

func memberLocalTime(a appRequest) (preferences, *time.Location) {
	var p preferences
	var raw []byte
	if a.tx.QueryRowContext(a.ctx, "SELECT body FROM lifeos_preferences WHERE member=$1", a.ID).Scan(&raw) == nil {
		_ = json.Unmarshal(raw, &p)
	} else {
		p.Notifications = true
	}
	zone, e := time.LoadLocation(p.TimeZone)
	if e != nil || zone == nil {
		zone = time.UTC
	}
	return p, zone
}
func quietHoursActive(now time.Time, p preferences) bool {
	hm := now.Format("15:04")
	lo, hi := p.QuietFrom, p.QuietTo
	return lo < hi && hm >= lo && hm < hi || lo > hi && (hm >= lo || hm < hi)
}
func firstTextValue(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
func trimTextLimit(s string, limit int) string {
	if len(s) > limit {
		s = strings.ToValidUTF8(s[:limit], "")
	}
	return strings.TrimSpace(s)
}
func validLessonImage(data []byte) bool {
	if len(data) == 0 || len(data) > 12<<20 {
		return false
	}
	info, _, err := image.DecodeConfig(bytes.NewReader(data))
	return err == nil && info.Width > 0 && info.Height > 0 && int64(info.Width)*int64(info.Height) <= 24000000
}
func deskPapers(a appRequest, term string, saved bool, refs map[string]string) ([]fields, error) {
	_, s, e := researchLoad(a)
	if e != nil {
		return nil, e
	}
	out := []fields{}
	clean := researchNormalize(term)
	appendPassage := func(batch, id, title, anchor, snippet string) {
		ref := strings.Join([]string{batch, id, anchor}, "#")
		tags, ok := refs["research/"+ref]
		if saved && (!ok || !strings.Contains(researchNormalize(title+" "+snippet+" "+tags), clean)) {
			return
		}
		out = append(out, fields{"app": "research", "kind": "Paper", "id": id, "archive": batch, "anchor": anchor, "title": title + " — " + researchClip(snippet, 160), "version": 0, "ref": ref, "saved": ok, "tags": tags})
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
			p, e := researchPaperFor(a, parts[0], parts[1])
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
	res, e := researchSearch(a, s, researchInput{Query: researchQuery{Text: clean}})
	if e != nil {
		return nil, e
	}
	for _, h := range res.(fields)["items"].([]researchHit) {
		if h.Anchor != "" && h.Score > 0 {
			appendPassage(h.Batch, h.ID, h.Title, h.Anchor, h.Snippet)
		}
	}
	return out, nil
}
