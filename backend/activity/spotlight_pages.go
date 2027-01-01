package activity

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	academymodel "lifeos/backend/academy/model"
	cinemamodel "lifeos/backend/cinema/model"
	"lifeos/backend/internal/platform"
	mediamodel "lifeos/backend/media/model"
	projectsmodel "lifeos/backend/projects/model"
	"net/http"
	"strings"
)

// Client cursors never convey access. Re-evaluate the owning app on every
// page, including conditional reads, and only index the caller's own data.
func SpotlightPage(s *platform.Server, ctx context.Context, tx *sql.Tx, r *http.Request, actor cinemamodel.CinemaActor, app, after, known string) (platform.Fields, error) {
	denied := platform.Fields{"denied": true}
	if len(after) > 512 || len(known) > 64 || actor.Restricted {
		return denied, nil
	}
	rows := []platform.Fields{}
	next := ""
	const count = 256
	var err error
	switch app {
	case "cinema":
		if actor.Hidden() || actor.Protected || actor.Age < 18 || actor.Authorize(ctx, tx, "") != nil {
			return denied, nil
		}
		rs, e := tx.QueryContext(ctx, cinemamodel.CinemaSelect+" AND NOT o.concealed AND o.owner=$1 AND o.purpose='video' AND o.state='ready' AND o.id>$4 ORDER BY o.id LIMIT 256", actor.ID, false, actor.Age, after)
		if e != nil {
			return nil, e
		}
		defer rs.Close()
		for rs.Next() {
			m, e := cinemamodel.CinemaRead(rs, actor)
			if e != nil {
				return nil, e
			}
			rows = append(rows, platform.Fields{"id": m.ID, "kind": m.Metadata.Kind, "title": m.Metadata.Title, "terms": m.Metadata.Series, "version": m.Version})
			if len(rows) == count {
				next = m.ID
			}
		}
		err = rs.Err()
	case "finance":
		member, e := platform.Who(ctx, tx, r)
		if e != nil || member.Restricted {
			return denied, nil
		}
		lock, e := platform.FinanceLock(ctx, tx, actor.ID, actor.Session)
		if e != nil || lock.Enabled {
			return denied, nil
		}
		rs, e := tx.QueryContext(ctx, `SELECT id,coalesce(body->>'name',body->>'shop',body->>'category',''),body->>'kind' FROM entries WHERE owner=$1 AND body->>'kind' IN ('expense','income','transfer') AND id::text>$2 ORDER BY id::text LIMIT 256`, actor.ID, after)
		if e != nil {
			return nil, e
		}
		defer rs.Close()
		for rs.Next() {
			var id, title, kind string
			if e = rs.Scan(&id, &title, &kind); e != nil {
				return nil, e
			}
			rows = append(rows, platform.Fields{"id": id, "kind": kind, "title": title})
			if len(rows) == count {
				next = id
			}
		}
		err = rs.Err()
	case "music", "daily", "projects", "learning":
		gate, e := s.AppPolicy(ctx, tx, platform.AppSession{Member: actor.Member, Session: actor.Session, App: app})
		if e != nil {
			return nil, e
		}
		if gate.Protected || gate.Restricted || gate.Check() != nil {
			return denied, nil
		}
		a := platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: gate}
		kinds := map[string][]string{"music": {"track", "episode", "station", "playlist"}, "projects": {"project"}, "daily": {"task", "event", "appointment", "block", "routine"}, "learning": {"course"}}[app]
		limit := count
		if app == "learning" {
			limit = 1
		}
		if app == "projects" {
			limit = 12
		}
		rs, e := tx.QueryContext(ctx, platform.AppItemQuery+" AND i.owner=$2 AND i.kind=ANY($3) AND i.id>$4 ORDER BY i.id LIMIT $5", app, actor.ID, kinds, after, limit)
		if e != nil {
			return nil, e
		}
		defer rs.Close()
		type source struct{ id, name, snap string }
		var books []source
		n := 0
		for rs.Next() {
			item, e := a.ReadItem(rs)
			if e != nil {
				return nil, e
			}
			n++
			if n == limit {
				next = item.ID
			}
			var m struct {
				Title, Name, Artist, Album, Author, Snapshot string
				Hidden                                       bool
				Tasks                                        []projectsmodel.ProjectTask
			}
			if !item.Owned || json.Unmarshal(item.Data, &m) != nil || m.Hidden {
				continue
			}
			if m.Title == "" {
				m.Title = m.Name
			}
			if m.Title == "" {
				continue
			}
			row := platform.Fields{"id": item.ID, "kind": item.Kind, "version": item.Version, "title": m.Title, "updated": item.Changed.Unix(), "terms": strings.TrimSpace(m.Artist + " " + m.Album + " " + m.Author)}
			if item.Kind == "episode" {
				row["feed"] = item.Parent
			}
			rows = append(rows, row)
			if app == "projects" {
				for _, t := range m.Tasks {
					rows = append(rows, platform.Fields{"id": item.ID, "kind": "task", "title": t.Title + " · " + m.Title, "ref": item.ID + "#" + t.ID, "archive": t.Title, "due": t.Due, "stage": t.Stage, "unfinished": t.Completed == "", "version": item.Version})
				}
			}
			if app == "learning" && m.Snapshot != "" {
				books = append(books, source{item.ID, m.Title, m.Snapshot})
			}
		}
		rs.Close()
		if e = rs.Err(); e != nil {
			return nil, e
		}
		for _, b := range books {
			x, e := a.ReadItem(tx.QueryRowContext(ctx, platform.AppItemQuery+" AND i.owner=$2 AND i.kind='snapshot' AND i.id=$3", app, actor.ID, b.snap))
			if e == sql.ErrNoRows {
				continue
			}
			if e != nil {
				return nil, e
			}
			var snap academymodel.LearnSnapshot
			if !x.Owned || json.Unmarshal(x.Data, &snap) != nil {
				continue
			}
			for _, l := range snap.Course.Lessons {
				rows = append(rows, platform.Fields{"id": b.id, "kind": "lesson", "title": l.Title + " · " + b.name, "archive": l.ID, "ref": b.id + "#" + l.ID, "paragraphs": mediamodel.DeskLessonBreak.Split(strings.TrimSpace(l.Text), -1), "version": x.Version})
			}
			for _, c := range snap.Course.Cards {
				heading := []rune(strings.Join(strings.Fields(c.Front), " "))
				if len(heading) == 0 {
					continue
				}
				rows = append(rows, platform.Fields{"id": b.id, "kind": "flashcards", "title": string(heading[:min(110, len(heading))]) + " · " + b.name, "archive": c.ID, "ref": b.id + "#" + c.ID, "terms": c.Topic + " " + c.Deck, "version": x.Version})
			}
		}
	default:
		return nil, platform.Bad("Unknown search collection")
	}
	if err != nil {
		return nil, err
	}
	return spotlightRevision(rows, next, known)
}

func spotlightRevision(rows []platform.Fields, next, known string) (platform.Fields, error) {
	payload, err := json.Marshal(rows)
	if err != nil {
		return nil, err
	}
	revision := fmt.Sprintf("%x", sha256.Sum256(payload))
	result := platform.Fields{"next": next, "revision": revision}
	if revision != known {
		result["rows"] = rows
	}
	return result, nil
}
