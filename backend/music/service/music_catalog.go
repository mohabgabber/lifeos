package service

import (
	"encoding/json"
	"lifeos/backend/internal/platform"
	"slices"
	"strings"
)

// The catalog manifest contains only visible IDs, counts and personal follow
// state. Clients discard absent IDs and request payloads for changed shows only.
func MusicShows(a platform.AppRequest, in MusicInput) (platform.Fields, error) {
	rows, e := a.Tx.QueryContext(a.Ctx, `SELECT i.id,i.revision,
 (SELECT count(*) FROM lifeos_item p WHERE p.app=i.app AND p.parent=i.id AND p.kind='episode' AND (p.owner=$2 OR p.audience<>'private')),
 EXISTS(SELECT 1 FROM lifeos_item p WHERE p.app=i.app AND p.parent=i.id AND p.owner=$2 AND p.kind='following'),
 coalesce(d.state,'complete')
 FROM lifeos_item i JOIN members m ON m.id=i.owner AND m.active LEFT JOIN lifeos_podcast_due d ON i.id=d.item
 WHERE i.app=$1 AND i.kind='feed' AND (i.owner=$2 OR i.audience<>'private') ORDER BY i.id`, a.App, a.ID)
	if e != nil {
		return nil, e
	}
	ids := []string{}
	counts := map[string]int{}
	following := map[string]bool{}
	states := map[string]string{}
	for rows.Next() {
		var id, state string
		var rev, n int
		var follow bool
		if e = rows.Scan(&id, &rev, &n, &follow, &state); e != nil {
			rows.Close()
			return nil, e
		}
		counts[id] = n
		following[id] = follow
		if state != "complete" {
			states[id] = state
		}
		if in.Known[id] != rev {
			ids = append(ids, id)
		}
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return nil, e
	}
	rows, e = a.Tx.QueryContext(a.Ctx, platform.AppItemQuery+" AND i.kind='feed' AND i.id=ANY($3)", a.App, a.ID, ids)
	if e != nil {
		return nil, e
	}
	items, _, e := a.ScanPage(rows, len(ids)+1)
	return platform.Fields{"items": items, "counts": counts, "following": following, "states": states}, e
}

// Published dates live in encrypted payloads. Only open a single feed for
// chronological paging. Cross-show title search is explicit and cursor bounded.
func EpisodePage(a platform.AppRequest, in MusicInput) (platform.Fields, error) {
	term := strings.ToLower(strings.TrimSpace(in.Name))
	if in.ID == "" && (len(term) < 2 || len(term) > 256) {
		return nil, platform.Bad("Enter at least two characters")
	}
	var rowsQuery = platform.AppItemQuery + " AND i.kind='episode' AND i.parent=$3 ORDER BY i.id"
	args := []any{a.App, a.ID, in.ID}
	if in.ID == "" {
		rowsQuery = platform.AppItemQuery + " AND i.kind='episode' AND i.id>$3 ORDER BY i.id LIMIT 2000"
		args[2] = in.Cursor
	}
	rows, e := a.Tx.QueryContext(a.Ctx, rowsQuery, args...)
	if e != nil {
		return nil, e
	}
	type hit struct{ id, date string }
	hits := []hit{}
	cursor := ""
	scanned := 0
	for rows.Next() {
		x, e := a.ReadItem(rows)
		if e != nil {
			rows.Close()
			return nil, e
		}
		var meta struct{ Title, Artist, Published string }
		if e = json.Unmarshal(x.Data, &meta); e != nil {
			rows.Close()
			return nil, e
		}
		if term == "" || strings.Contains(strings.ToLower(meta.Title+" "+meta.Artist), term) {
			hits = append(hits, hit{x.ID, meta.Published})
		}
		scanned++
		if in.ID == "" && (scanned == 2000 || len(hits) == 60) {
			cursor = x.ID
			break
		}
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return nil, e
	}
	if in.ID != "" {
		slices.SortStableFunc(hits, func(a, b hit) int { return strings.Compare(b.date, a.date) })
		if in.Cursor != "" {
			if index := slices.IndexFunc(hits, func(x hit) bool { return x.id == in.Cursor }); index >= 0 {
				hits = hits[index+1:]
			}
		}
		if len(hits) > 60 {
			hits = hits[:60]
			cursor = hits[59].id
		}
	}
	ids := []string{}
	for _, h := range hits {
		ids = append(ids, h.id)
	}
	rows, e = a.Tx.QueryContext(a.Ctx, platform.AppItemQuery+" AND i.kind='episode' AND i.id=ANY($3) ORDER BY array_position($3::text[],i.id)", a.App, a.ID, ids)
	if e != nil {
		return nil, e
	}
	items, _, e := a.ScanPage(rows, 61)
	if e != nil {
		return nil, e
	}
	// Load only this listener's saved status for the visible episode page.
	rows, e = a.Tx.QueryContext(a.Ctx, platform.AppItemQuery+" AND i.kind='progress' AND i.owner=$2 AND i.parent=ANY($3)", a.App, a.ID, ids)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	progress := map[string]json.RawMessage{}
	for rows.Next() {
		x, err := a.ReadItem(rows)
		if err != nil {
			return nil, err
		}
		progress[x.Parent] = x.Data
	}
	return platform.Fields{"items": items, "nextCursor": cursor, "progress": progress}, rows.Err()
}
