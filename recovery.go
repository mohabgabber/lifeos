package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"time"
)

const recoverySchema = `
CREATE TABLE IF NOT EXISTS lifeos_record_history_policy(member text PRIMARY KEY REFERENCES members(id) ON DELETE CASCADE, days int NOT NULL DEFAULT 30);
CREATE TABLE IF NOT EXISTS lifeos_record_history(
 id text PRIMARY KEY, app text NOT NULL, member text NOT NULL REFERENCES members(id) ON DELETE CASCADE,
 kind text NOT NULL, item text NOT NULL, revision int NOT NULL, body bytea NOT NULL, removed boolean NOT NULL, created timestamptz NOT NULL DEFAULT now());
CREATE INDEX IF NOT EXISTS lifeos_record_history_owner ON lifeos_record_history(member,app,item,created DESC);
CREATE INDEX IF NOT EXISTS lifeos_record_history_date ON lifeos_record_history(created);
`

func saveVersion(ctx context.Context, tx *sql.Tx, owner, app, id, kind string, rev int, data any, removed bool) error {
	raw, e := json.Marshal(data)
	if e != nil {
		return e
	}
	key := randomID()
	body, e := appSeal(app, owner, "recycle/"+key, raw, true)
	if e != nil {
		return e
	}
	_, e = tx.ExecContext(ctx, `INSERT INTO lifeos_record_history(id,app,member,kind,item,revision,body,removed)
 SELECT $1,$2,$3,$4,$5,$6,$7,$8 WHERE coalesce((SELECT days FROM lifeos_record_history_policy WHERE member=$3),30)>0`, key, app, owner, kind, id, rev, body, removed)
	if e != nil {
		return e
	}
	_, e = tx.ExecContext(ctx, `DELETE FROM lifeos_record_history WHERE id IN (SELECT id FROM lifeos_record_history WHERE app=$1 AND member=$2 AND item=$3 AND NOT removed ORDER BY created DESC OFFSET 15)`, app, owner, id)
	return e
}
func (s *server) expireRecovery(ctx context.Context) {
	t := time.NewTicker(6 * time.Hour)
	defer t.Stop()
	for {
		_, _ = s.db.ExecContext(ctx, "DELETE FROM lifeos_sync_event WHERE received < now()-interval '30 days'")
		_, _ = s.db.ExecContext(ctx, `DELETE FROM lifeos_record_history WHERE id IN (SELECT b.id FROM lifeos_record_history b LEFT JOIN lifeos_record_history_policy p ON p.member=b.member WHERE b.created<now()-make_interval(days=>coalesce(p.days,30)) LIMIT 2000)`)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
func (a appRequest) previousVersion(x appItem, removed bool) error {
	if x.Version < 1 || x.owner != "" && x.owner != a.ID || !(a.App == "projects" && x.Kind == "project" || a.App == "music" && x.Kind == "playlist" || a.App == "learning" && x.Kind == "course") {
		return nil
	}
	prev, e := a.get(x.ID, true)
	if e != nil {
		return e
	}
	if prev.Version != x.Version || !prev.Owned {
		return problem{409, "Reload before editing this version"}
	}
	return saveVersion(a.ctx, a.tx, a.ID, a.App, prev.ID, prev.Kind, prev.Version, prev.Data, removed)
}

func (s *server) recovery(w http.ResponseWriter, r *http.Request) (any, error) {
	w.Header().Set("Cache-Control", "private, no-store")
	var in struct {
		Op, ID, Part, App string
		Current           int
		Days              int
		Confirm           bool
	}
	if e := decode(r, &in); e != nil {
		return nil, e
	}
	ctx := r.Context()
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	me, e := sessionMember(ctx, tx, r)
	if e != nil {
		return nil, e
	}
	if in.Op == "policy" {
		if !in.Confirm || !slices.Contains([]int{0, 7, 30, 90, 365}, in.Days) {
			return nil, bad("Confirm how long to keep recovery copies")
		}
		if _, e = tx.ExecContext(ctx, "INSERT INTO lifeos_record_history_policy(member,days) VALUES($1,$2) ON CONFLICT(member) DO UPDATE SET days=$2", me.ID, in.Days); e != nil {
			return nil, e
		}
		return done, tx.Commit()
	}
	if in.Op == "compare" && in.ID == "" {
		return nil, bad("Choose a version to compare")
	}
	if in.Op != "list" && in.Op != "compare" && (!in.Confirm || in.ID == "" || !slices.Contains([]string{"purge", "restore", "part"}, in.Op)) {
		return nil, bad("Choose a recovery action and confirm it")
	}
	var days int
	if e = tx.QueryRowContext(ctx, "SELECT coalesce((SELECT days FROM lifeos_record_history_policy WHERE member=$1),30)", me.ID).Scan(&days); e != nil {
		return nil, e
	}
	var allowed []string
	access := map[string]appRequest{}
	for _, app := range []string{"music", "projects", "learning"} {
		gate, err := s.appPolicy(ctx, tx, appSession{member: me, Session: sessionDigest(r), App: app})
		if err != nil {
			return nil, err
		}
		if !gate.Restricted && gate.check() == nil {
			allowed = append(allowed, app)
			access[app] = appRequest{ctx, tx, gate}
		}
	}
	c, e := cinemaMember(ctx, tx, r)
	if e != nil {
		return nil, e
	}
	if !c.hidden() && !c.Restricted && c.age >= 18 && c.authorize(ctx, tx, "") == nil {
		allowed = append(allowed, "cinema")
	}
	query := `SELECT id,app,item,kind,revision,body,created,removed FROM lifeos_record_history WHERE kind<>'project-work' AND member=$1 AND app=ANY($2) AND created>=now()-make_interval(days=>$3) AND ($4='' OR id=$4) ORDER BY created DESC LIMIT 100`
	if in.App != "" {
		if !slices.Contains(allowed, in.App) {
			return nil, forbidden
		}
		allowed = []string{in.App}
		query = `SELECT id,app,item,kind,revision,body,created,removed FROM lifeos_record_history WHERE kind<>'project-work' AND member=$1 AND app=ANY($2) AND created>=now()-make_interval(days=>$3) AND ($4='' OR id=$4) AND removed ORDER BY created DESC LIMIT 100`
	}
	if in.Op != "list" {
		query += " FOR UPDATE"
	}
	rows, e := tx.QueryContext(ctx, query, me.ID, allowed, days, in.ID)
	if e != nil {
		return nil, e
	}
	type saved struct {
		id, app, item, kind string
		rev                 int
		data                []byte
		created             time.Time
		removed             bool
	}
	var entries []saved
	for rows.Next() {
		var x saved
		if e = rows.Scan(&x.id, &x.app, &x.item, &x.kind, &x.rev, &x.data, &x.created, &x.removed); e != nil {
			rows.Close()
			return nil, e
		}
		entries = append(entries, x)
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return nil, e
	}
	items := []fields{}
	for _, x := range entries {
		if in.Op == "purge" {
			if in.App != "" && x.removed {
				if _, e = tx.ExecContext(ctx, "DELETE FROM lifeos_record_history WHERE app=$1 AND member=$2 AND item=$3 AND kind=$4 AND created<=$5", x.app, me.ID, x.item, x.kind, x.created); e != nil {
					return nil, e
				}
				return done, tx.Commit()
			}
			if _, e = tx.ExecContext(ctx, "DELETE FROM lifeos_record_history WHERE id=$1 AND member=$2", x.id, me.ID); e != nil {
				return nil, e
			}
			return done, tx.Commit()
		}
		raw, err := appSeal(x.app, me.ID, "recycle/"+x.id, x.data, false)
		if err != nil {
			return nil, err
		}
		a := access[x.app]
		if in.Op == "compare" || in.Op == "part" || (x.kind == "course" && in.Op == "restore") {
			if x.kind == "collection" {
				if in.Op != "compare" {
					return nil, bad("Select the entire collection")
				}
				var shelf cinemaShelf
				if e = json.Unmarshal(raw, &shelf); e != nil {
					return nil, e
				}
				l, err := readLayout(ctx, tx, c)
				if err != nil {
					return nil, err
				}
				legacy, _, err := cinemaCollections(ctx, tx, c)
				if err != nil {
					return nil, err
				}
				current, _, err := shelfData(ctx, tx, c, l, legacy)
				if err != nil {
					return nil, err
				}
				label := "Missing"
				if old := pickShelf(current, shelf.ID); old != nil {
					label = fmt.Sprintf("%s · %d videos", old.Name, len(old.Items))
				}
				return fields{"current": l.Revision, "rows": []versionDelta{{Now: label, Then: fmt.Sprintf("%s · %d videos", shelf.Name, len(shelf.Items))}}}, nil
			}
			summary, err := compareVersion(a, x.kind, x.item, raw, in.Op, in.Current, in.Part)
			if err != nil {
				return nil, err
			}
			return summary, tx.Commit()
		}
		var title, detail string
		switch x.kind {
		case "course":
			var h learnHeader
			if e = json.Unmarshal(raw, &h); e != nil {
				return nil, e
			}
			title = h.Title
			detail = fmt.Sprintf("%d lessons · %d cards · restore as a new revision, keeping study history", h.Lessons, h.Cards)
		case "playlist":
			var mix musicMix
			if e = json.Unmarshal(raw, &mix); e != nil {
				return nil, e
			}
			title = mix.Name
			detail = fmt.Sprintf("%d tracks · private copy", len(mix.IDs))
			if in.Op == "restore" {
				if e = playlistIDs(a, mix.IDs, false); e == nil {
					_, e = a.save(appItem{Kind: "playlist", Audience: "private"}, mix)
				}
			}
		case "project":
			var p projectData
			if e = json.Unmarshal(raw, &p); e != nil {
				return nil, e
			}
			title = p.Title
			detail = fmt.Sprintf("%d tasks · private copy without attachments or collaborators", len(p.Tasks))
			if in.Op == "restore" {
				p.Attachments = nil
				p.Focus = nil
				p.Roles = map[string]string{}
				p.Delivery = nil
				p.Repository = ""
				p.RepoSync = ""
				p.AutoClose = false
				for i := range p.Tasks {
					p.Tasks[i].Assignee = ""
					p.Tasks[i].Reviewer = ""
				}
				copy := projectRecord{projectData: p, x: appItem{Kind: "project", Audience: "private", Owned: true, owner: me.ID}}
				e = copy.persist(a)
			}
		case "collection":
			var shelf cinemaShelf
			if e = json.Unmarshal(raw, &shelf); e != nil {
				return nil, e
			}
			title = shelf.Name
			detail = fmt.Sprintf("%d videos · restore order and sections in place", len(shelf.Items))
			if in.Op == "restore" {
				l, err := readLayout(ctx, tx, c)
				if err != nil {
					return nil, err
				}
				legacy, _, err := cinemaCollections(ctx, tx, c)
				if err != nil {
					return nil, err
				}
				current, _, err := shelfData(ctx, tx, c, l, legacy)
				if err != nil {
					return nil, err
				}
				if in.Current != 0 && in.Current != l.Revision {
					return nil, problem{409, "Collection changed. Compare it again."}
				}
				op := "edit"
				if old := pickShelf(current, shelf.ID); old == nil {
					op = "create"
					shelf.ID = ""
				} else if old.Household {
					return nil, bad("Stop sharing this collection before restoring an older layout")
				}
				shelf.Revision = l.Revision
				shelf.Household = false
				_, e = putLayout(ctx, tx, c, cinemaInput{Version: l.Revision, Operation: op, Shelf: shelf})
			}
		default:
			continue
		}
		if e != nil {
			return nil, e
		}
		if in.Op == "restore" {
			if _, e = tx.ExecContext(ctx, "DELETE FROM lifeos_record_history WHERE id=$1 AND member=$2", x.id, me.ID); e != nil {
				return nil, e
			}
			return done, tx.Commit()
		}
		items = append(items, fields{"id": x.id, "app": x.app, "title": title, "version": x.rev, "detail": detail, "created": x.created, "removed": x.removed})
	}
	if in.Op != "list" {
		return nil, missing
	}
	return fields{"days": days, "items": items}, nil
}
