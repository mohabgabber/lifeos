package system

import (
	"database/sql"
	"encoding/json"
	"lifeos/backend/games"
	"lifeos/backend/internal/platform"
	"strings"
)

// Only Go can read the sealed multi-game log. Use a separate marker because
// restore rehearsals can run the SQL migrations before the service starts.
func PruneGameLog(tx *sql.Tx) error {
	res, e := tx.Exec("INSERT INTO lifeos_migration_marks(name) VALUES('log-254') ON CONFLICT DO NOTHING")
	if e != nil {
		return e
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	type record struct {
		owner, id, kind string
		data            []byte
	}
	rows, e := tx.Query("SELECT owner,id,kind,payload FROM lifeos_item WHERE app='hobbies' AND kind IN ('practice','career') ORDER BY owner,kind DESC FOR UPDATE")
	if e != nil {
		return e
	}
	defer rows.Close()
	var records []record
	for rows.Next() {
		var x record
		if e = rows.Scan(&x.owner, &x.id, &x.kind, &x.data); e != nil {
			return e
		}
		records = append(records, x)
	}
	if e = rows.Err(); e != nil {
		return e
	}
	var owner, last string
	var removed, keep map[string]bool
	for _, x := range records {
		if x.owner != owner {
			owner = x.owner
			last = ""
			removed = map[string]bool{"Chess": true}
			keep = map[string]bool{}
		}
		scope := "item/" + x.id + "/" + x.kind
		raw, err := platform.AppSeal("hobbies", owner, scope, x.data, false)
		if err != nil {
			return err
		}
		if x.kind == "practice" {
			var entries []json.RawMessage
			if err = json.Unmarshal(raw, &entries); err != nil {
				return err
			}
			retained := entries[:0]
			for _, entry := range entries {
				var a games.HobbyAttempt
				if err = json.Unmarshal(entry, &a); err != nil {
					return err
				}
				if a.Topic == "Chess" {
					removed[a.Drill] = true
					continue
				}
				if last == "" {
					last = a.ID
				}
				keep[a.Drill] = true
				retained = append(retained, entry)
			}
			if len(retained) == len(entries) {
				continue
			}
			raw, err = json.Marshal(retained)
		} else {
			var c games.CareerStats
			if err = json.Unmarshal(raw, &c); err != nil {
				return err
			}
			updated := len(removed) > 1
			for k, v := range c.Skills {
				if !keep[k] && (removed[k] || strings.Contains(strings.ToLower(k), "chess")) {
					c.XP = max(0, c.XP-v)
					delete(c.Skills, k)
					delete(c.Best, k)
					updated = true
				}
			}
			if !updated {
				continue
			}
			c.Last = last
			raw, err = json.Marshal(c)
			if err == nil {
				_, err = tx.Exec("UPDATE hobby_scores SET points=$2 WHERE owner=$1", owner, c.XP)
			}
		}
		if err != nil {
			return err
		}
		sealed, err := platform.AppSeal("hobbies", owner, scope, raw, true)
		if err != nil {
			return err
		}
		if _, err = tx.Exec("UPDATE lifeos_item SET payload=$1,revision=revision+1 WHERE app='hobbies' AND id=$2 AND owner=$3", sealed, x.id, owner); err != nil {
			return err
		}
	}
	return nil
}
