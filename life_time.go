package main

import (
	"encoding/json"
	"fmt"
	"math"
	"time"
)

// Suggestions are generated when the member opens the panel and only from
// data that can be previewed. Never copy podcast titles into Daily storage.
func (s *server) lifeFits(a appRequest, minutes int, items []appItem, records []dailyRecord, now time.Time) ([]fields, error) {
	result := []fields{}
	if minutes < 5 {
		return result, nil
	}
	for i, v := range records {
		if v.Kind != "task" || v.Done || !items[i].Owned || v.Title == "" || v.Start > now.Add(time.Hour).UnixMilli() {
			continue
		}
		n := int((v.End - v.Start + 59999) / 60000)
		if n <= 0 {
			n = 10
		}
		if n <= minutes {
			result = append(result, fields{"id": items[i].ID, "app": "daily", "title": v.Title, "text": fmt.Sprintf("Task · ~%d min", n)})
			if len(result) >= 2 {
				break
			}
		}
	}
	b, ok, e := s.wellbeingSource(a, "music", true)
	if e != nil || !ok || b.Restricted {
		return result, e
	}
	rows, e := a.tx.QueryContext(a.ctx, appItemQuery+` AND i.kind='progress' AND i.owner=$2 AND EXISTS(SELECT 1 FROM lifeos_item t JOIN members m2 ON m2.id=t.owner AND m2.active
 WHERE t.app=i.app AND t.id=i.parent AND t.kind='episode' AND (t.owner=$2 OR t.audience='household')) ORDER BY i.changed DESC LIMIT 10`, b.App, b.ID)
	if e != nil {
		return result, e
	}
	defer rows.Close()
	id := ""
	remain := 0
	for rows.Next() {
		x, err := b.readItem(rows)
		if err != nil {
			return result, err
		}
		var p musicPosition
		if json.Unmarshal(x.Data, &p) != nil || p.Archived || p.Played || p.Position < 10 || p.Duration <= p.Position {
			continue
		}
		n := int(math.Ceil((p.Duration - p.Position) / 60))
		if n <= minutes {
			id = x.Parent
			remain = n
			break
		}
	}
	rows.Close()
	if rows.Err() != nil {
		return result, rows.Err()
	}
	if id != "" {
		x, err := b.get(id, false)
		if err != nil {
			return result, err
		}
		var v musicTags
		if json.Unmarshal(x.Data, &v) == nil && v.Title != "" {
			result = append(result, fields{"id": id, "app": "music", "title": v.Title, "text": fmt.Sprintf("Resume · %d min left", remain)})
		}
	}
	return result, nil
}
