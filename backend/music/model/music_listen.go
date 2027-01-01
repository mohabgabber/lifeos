package model

import (
	"database/sql"
	"encoding/json"
	"errors"
	"lifeos/backend/internal/platform"
	"slices"
)

func MusicOptionsOf(a platform.AppRequest) (MusicOptions, error) {
	opt := MusicOptions{Wifi: "original", Mobile: "auto", Download: "original", History: true, WifiOnly: true, OfflineMB: 256, Back: 15, Forward: 30}
	var id string
	err := a.Tx.QueryRowContext(a.Ctx, "SELECT id FROM lifeos_item WHERE app='music' AND owner=$1 AND kind='settings'", a.ID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return opt, nil
	}
	if err != nil {
		return opt, err
	}
	x, err := a.Get(id, false)
	if err != nil {
		return opt, err
	}
	err = json.Unmarshal(x.Data, &opt)
	return opt, err
}

// The device queue is private and can contain live stations. Drop unavailable
// entries during background saves without shifting playback to another item.
func (q *MusicQueue) KeepPlayable(a platform.AppRequest) error {
	if len(q.IDs) > 5000 || !validOccurrences(*q) {
		return platform.Bad("Choose up to 5,000 recordings")
	}
	if len(q.IDs) == 0 {
		q.Position = 0
		return nil
	}
	rows, err := a.Tx.QueryContext(a.Ctx, `SELECT i.id,i.kind,CASE WHEN i.kind='station' THEN i.payload END
 FROM lifeos_item i JOIN members m ON m.id=i.owner AND m.active
 WHERE i.app='music' AND i.id=ANY($2) AND (
  (i.kind IN ('track','episode') AND (i.owner=$1 OR i.audience='household'))
  OR (i.kind='station' AND i.owner=$1 AND NOT $3))`, a.ID, q.IDs, a.Restricted)
	if err != nil {
		return err
	}
	defer rows.Close()
	playable := make(map[string]bool, len(q.IDs))
	for rows.Next() {
		var id, kind string
		var sealed []byte
		if err = rows.Scan(&id, &kind, &sealed); err != nil {
			return err
		}
		if kind != "station" || !radioJobExcluded(a.ID, id, sealed) {
			playable[id] = true
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	current := q.IDs[q.Index]
	before := 0
	kept := q.IDs[:0]
	entries := q.Entries[:0]
	for i, id := range q.IDs {
		if !playable[id] {
			continue
		}
		if i < q.Index {
			before++
		}
		kept = append(kept, id)
		if len(q.Entries) > 0 {
			entries = append(entries, q.Entries[i])
		}
	}
	q.IDs = kept
	q.Entries = entries
	q.Index = min(before, max(0, len(kept)-1))
	if !playable[current] || len(kept) == 0 {
		q.Position = 0
	}
	return nil
}

// apply one operation to the locked per-member progress row. A lost response
// followed by an offline retry must never recreate a deleted identity.
func EditMusicBookmarks(current *MusicPosition, p MusicPosition, event string) error {
	switch event {
	case "add-bookmark", "rename-bookmark", "delete-bookmark":
		if len(p.Bookmarks) != 1 || !CheckTimes(p.Bookmarks, 1) || len(p.Bookmarks[0].ID) > 80 {
			return platform.Bad("Check bookmark")
		}
		edit := p.Bookmarks[0]
		i := slices.IndexFunc(current.Bookmarks, func(n MusicNote) bool {
			if edit.ID != "" {
				return n.ID == edit.ID
			}
			return n.ID == "" && n.At == edit.At
		})
		switch event {
		case "add-bookmark":
			if i < 0 && edit.ID != "" && !slices.Contains(current.DeletedBookmarks, edit.ID) {
				if len(current.Bookmarks) >= 1000 {
					return platform.Bad("Bookmark limit reached")
				}
				current.Bookmarks = append(current.Bookmarks, edit)
				slices.SortStableFunc(current.Bookmarks, func(a, b MusicNote) int {
					if a.At < b.At {
						return -1
					}
					if a.At > b.At {
						return 1
					}
					return 0
				})
			}
		case "rename-bookmark":
			if i >= 0 {
				current.Bookmarks[i].Text = edit.Text
			}
		case "delete-bookmark":
			if i >= 0 {
				if edit.ID != "" {
					current.DeletedBookmarks = append(current.DeletedBookmarks, edit.ID)
				}
				current.Bookmarks = slices.Delete(current.Bookmarks, i, i+1)
			}
		}
	case "bookmarks":
		if !CheckTimes(p.Bookmarks, 1000) {
			return platform.Bad("Check bookmark names and time order")
		}
		// Legacy clients submit a full selection. Discard previously removed
		// identities and retain deletion markers when they omit an existing ID.
		removed := map[string]bool{}
		for _, id := range current.DeletedBookmarks {
			removed[id] = true
		}
		retained := map[string]bool{}
		for _, n := range p.Bookmarks {
			if len(n.ID) > 80 || (n.ID != "" && retained[n.ID]) {
				return platform.Bad("Invalid bookmark identity")
			}
			retained[n.ID] = true
		}
		for _, note := range current.Bookmarks {
			if note.ID != "" && !retained[note.ID] && !removed[note.ID] {
				current.DeletedBookmarks = append(current.DeletedBookmarks, note.ID)
				removed[note.ID] = true
			}
		}
		current.Bookmarks = slices.DeleteFunc(p.Bookmarks, func(note MusicNote) bool { return removed[note.ID] })

	}
	return nil
}
