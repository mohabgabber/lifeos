package syncdata

import (
	"encoding/json"
	"fmt"
	academymodel "lifeos/backend/academy/model"
	cinemapkg "lifeos/backend/cinema"
	cinemamodel "lifeos/backend/cinema/model"
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	projectspkg "lifeos/backend/projects"
	projectsmodel "lifeos/backend/projects/model"
	syncdatamodel "lifeos/backend/syncdata/model"
	"net/http"
	"slices"
	"time"
)

func Recovery(s *platform.Server, w http.ResponseWriter, r *http.Request) (any, error) {
	w.Header().Set("Cache-Control", "private, no-store")
	var in struct {
		Op, ID, Part, App string
		Current           int
		Days              int
		Confirm           bool
	}
	if e := platform.Decode(r, &in); e != nil {
		return nil, e
	}
	ctx := r.Context()
	tx, e := s.Db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	me, e := platform.SessionMember(ctx, tx, r)
	if e != nil {
		return nil, e
	}
	if in.Op == "policy" {
		if !in.Confirm || !slices.Contains([]int{0, 7, 30, 90, 365}, in.Days) {
			return nil, platform.Bad("Confirm how long to keep recovery copies")
		}
		if _, e = tx.ExecContext(ctx, "INSERT INTO lifeos_record_history_policy(member,days) VALUES($1,$2) ON CONFLICT(member) DO UPDATE SET days=$2", me.ID, in.Days); e != nil {
			return nil, e
		}
		return platform.Done, tx.Commit()
	}
	if in.Op == "compare" && in.ID == "" {
		return nil, platform.Bad("Choose a version to compare")
	}
	if in.Op != "list" && in.Op != "compare" && (!in.Confirm || in.ID == "" || !slices.Contains([]string{"purge", "restore", "part"}, in.Op)) {
		return nil, platform.Bad("Choose a recovery action and confirm it")
	}
	var days int
	if e = tx.QueryRowContext(ctx, "SELECT coalesce((SELECT days FROM lifeos_record_history_policy WHERE member=$1),30)", me.ID).Scan(&days); e != nil {
		return nil, e
	}
	var allowed []string
	access := map[string]platform.AppRequest{}
	for _, app := range []string{"music", "projects", "learning"} {
		gate, err := s.AppPolicy(ctx, tx, platform.AppSession{Member: me, Session: platform.SessionDigest(r), App: app})
		if err != nil {
			return nil, err
		}
		if !gate.Restricted && gate.Check() == nil {
			allowed = append(allowed, app)
			access[app] = platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: gate}
		}
	}
	c, e := cinemamodel.CinemaMember(ctx, tx, r)
	if e != nil {
		return nil, e
	}
	if !c.Hidden() && !c.Restricted && c.Age >= 18 && c.Authorize(ctx, tx, "") == nil {
		allowed = append(allowed, "cinema")
	}
	query := `SELECT id,app,item,kind,revision,body,created,removed FROM lifeos_record_history WHERE kind<>'project-work' AND member=$1 AND app=ANY($2) AND created>=now()-make_interval(days=>$3) AND ($4='' OR id=$4) ORDER BY created DESC LIMIT 100`
	if in.App != "" {
		if !slices.Contains(allowed, in.App) {
			return nil, platform.Forbidden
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
	items := []platform.Fields{}
	for _, x := range entries {
		if in.Op == "purge" {
			if in.App != "" && x.removed {
				if _, e = tx.ExecContext(ctx, "DELETE FROM lifeos_record_history WHERE app=$1 AND member=$2 AND item=$3 AND kind=$4 AND created<=$5", x.app, me.ID, x.item, x.kind, x.created); e != nil {
					return nil, e
				}
				return platform.Done, tx.Commit()
			}
			if _, e = tx.ExecContext(ctx, "DELETE FROM lifeos_record_history WHERE id=$1 AND member=$2", x.id, me.ID); e != nil {
				return nil, e
			}
			return platform.Done, tx.Commit()
		}
		raw, err := platform.AppSeal(x.app, me.ID, "recycle/"+x.id, x.data, false)
		if err != nil {
			return nil, err
		}
		a := access[x.app]
		if in.Op == "compare" || in.Op == "part" || (x.kind == "course" && in.Op == "restore") {
			if x.kind == "collection" {
				if in.Op != "compare" {
					return nil, platform.Bad("Select the entire collection")
				}
				var shelf cinemamodel.CinemaShelf
				if e = json.Unmarshal(raw, &shelf); e != nil {
					return nil, e
				}
				l, err := cinemamodel.ReadLayout(ctx, tx, c)
				if err != nil {
					return nil, err
				}
				legacy, _, err := cinemamodel.CinemaCollections(ctx, tx, c)
				if err != nil {
					return nil, err
				}
				current, _, err := cinemamodel.ShelfData(ctx, tx, c, l, legacy)
				if err != nil {
					return nil, err
				}
				label := "Missing"
				if old := cinemamodel.PickShelf(current, shelf.ID); old != nil {
					label = fmt.Sprintf("%s · %d videos", old.Name, len(old.Items))
				}
				return platform.Fields{"current": l.Revision, "rows": []syncdatamodel.VersionDelta{{Now: label, Then: fmt.Sprintf("%s · %d videos", shelf.Name, len(shelf.Items))}}}, nil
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
			var h academymodel.LearnHeader
			if e = json.Unmarshal(raw, &h); e != nil {
				return nil, e
			}
			title = h.Title
			detail = fmt.Sprintf("%d lessons · %d cards · restore as a new revision, keeping study history", h.Lessons, h.Cards)
		case "playlist":
			var mix musicmodel.MusicMix
			if e = json.Unmarshal(raw, &mix); e != nil {
				return nil, e
			}
			title = mix.Name
			detail = fmt.Sprintf("%d tracks · private copy", len(mix.IDs))
			if in.Op == "restore" {
				if e = musicmodel.PlaylistIDs(a, mix.IDs, false); e == nil {
					_, e = a.Save(platform.AppItem{Kind: "playlist", Audience: "private"}, mix)
				}
			}
		case "project":
			var p projectsmodel.ProjectData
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
				copy := projectspkg.ProjectRecord{ProjectData: p, X: platform.AppItem{Kind: "project", Audience: "private", Owned: true, Owner: me.ID}}
				e = copy.Persist(a)
			}
		case "collection":
			var shelf cinemamodel.CinemaShelf
			if e = json.Unmarshal(raw, &shelf); e != nil {
				return nil, e
			}
			title = shelf.Name
			detail = fmt.Sprintf("%d videos · restore order and sections in place", len(shelf.Items))
			if in.Op == "restore" {
				l, err := cinemamodel.ReadLayout(ctx, tx, c)
				if err != nil {
					return nil, err
				}
				legacy, _, err := cinemamodel.CinemaCollections(ctx, tx, c)
				if err != nil {
					return nil, err
				}
				current, _, err := cinemamodel.ShelfData(ctx, tx, c, l, legacy)
				if err != nil {
					return nil, err
				}
				if in.Current != 0 && in.Current != l.Revision {
					return nil, platform.Problem{Code: 409, Text: "Collection changed. Compare it again."}
				}
				op := "edit"
				if old := cinemamodel.PickShelf(current, shelf.ID); old == nil {
					op = "create"
					shelf.ID = ""
				} else if old.Household {
					return nil, platform.Bad("Stop sharing this collection before restoring an older layout")
				}
				shelf.Revision = l.Revision
				shelf.Household = false
				_, e = cinemapkg.PutLayout(ctx, tx, c, cinemapkg.CinemaInput{Version: l.Revision, Operation: op, Shelf: shelf})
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
			return platform.Done, tx.Commit()
		}
		items = append(items, platform.Fields{"id": x.id, "app": x.app, "title": title, "version": x.rev, "detail": detail, "created": x.created, "removed": x.removed})
	}
	if in.Op != "list" {
		return nil, platform.Missing
	}
	return platform.Fields{"days": days, "items": items}, nil
}
