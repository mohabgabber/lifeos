package media

import (
	"encoding/json"
	"fmt"
	academymodel "lifeos/backend/academy/model"
	"lifeos/backend/activity"
	cinemapkg "lifeos/backend/cinema"
	cinemamodel "lifeos/backend/cinema/model"
	"lifeos/backend/internal/platform"
	marketsmodel "lifeos/backend/markets/model"
	mediamodel "lifeos/backend/media/model"
	projectsmodel "lifeos/backend/projects/model"
	researchpkg "lifeos/backend/research"
	"lifeos/backend/system"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// On-demand search over the caller's own accessible items. No cross-app
// plaintext index. A PIN always excludes the app outside its own view.
func LibraryDesk(s *platform.Server, w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Mode, Query, App, ID, Scope, Tags string
		Version                           int
		Confirm                           bool
	}
	if e := platform.Decode(r, &in); e != nil {
		return nil, e
	}
	term := strings.ToLower(strings.TrimSpace(in.Query))
	if len(term) > 300 || !slices.Contains([]string{"index", "search", "recent", "shared", "storage", "revoke", "saved", "bookmark", "unbookmark"}, in.Mode) || in.Mode == "search" && len([]rune(term)) < 2 {
		return nil, platform.Bad("Choose a view or enter at least two characters")
	}
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	tx, e := s.Db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	actor, e := cinemamodel.CinemaMember(ctx, tx, r)
	if e != nil {
		return nil, e
	}
	if in.Mode == "index" {
		page, err := activity.SpotlightPage(s, ctx, tx, r, actor, in.App, in.ID, in.Query)
		if err != nil {
			return nil, err
		}
		var until int64
		if err = tx.QueryRowContext(ctx, "SELECT floor(extract(epoch from expires)*1000)::bigint FROM sessions WHERE digest=$1", actor.Session).Scan(&until); err != nil {
			return nil, err
		}
		page["expires"] = until
		return page, nil
	}
	// Only references are saved. Always resolve titles against the live, unlocked
	// source below, including when an app is removed or access changes.
	refs := map[string]string{}
	refIDs := map[string][]string{}
	writeRef := in.Mode == "bookmark" || in.Mode == "unbookmark"
	if writeRef {
		if in.ID == "" || len(in.ID) > 512 || len(in.Tags) > 180 || !slices.Contains([]string{"cinema", "music", "learning", "daily", "research", "projects", "markets"}, in.App) {
			return nil, platform.Bad("Choose a library item and short tags")
		}
		if in.Mode == "unbookmark" {
			if _, e = tx.ExecContext(ctx, "DELETE FROM lifeos_saved_reference WHERE member=$1 AND app=$2 AND item=$3", actor.ID, in.App, in.ID); e != nil {
				return nil, e
			}
			return platform.Done, tx.Commit()
		}
		in.Mode = "saved"
		refIDs[in.App] = []string{mediamodel.ReferenceParent(in.App, in.ID)}
		refs[in.App+"/"+in.ID] = strings.TrimSpace(in.Tags)
	} else if in.Mode == "saved" || in.Mode == "search" || in.Mode == "recent" {
		rs, err := tx.QueryContext(ctx, "SELECT app,item,tags FROM lifeos_saved_reference WHERE member=$1 ORDER BY changed DESC LIMIT 1000", actor.ID)
		if err != nil {
			return nil, err
		}
		for rs.Next() {
			var app, id string
			var b []byte
			if err = rs.Scan(&app, &id, &b); err != nil {
				rs.Close()
				return nil, err
			}
			tags, err := platform.AppSeal(app, actor.ID, "saved/"+id, b, false)
			if err != nil {
				rs.Close()
				return nil, err
			}
			refs[app+"/"+id] = string(tags)
			refIDs[app] = append(refIDs[app], mediamodel.ReferenceParent(app, id))
		}
		rs.Close()
		if rs.Err() != nil {
			return nil, rs.Err()
		}
	}
	hits := []platform.Fields{}
	appHits := map[string]int{}
	normalized := activity.SpotlightTerms(term)
	add := func(app, id, title, kind string, version int, more string) {
		tags, saved := refs[app+"/"+id]
		if in.Mode == "saved" && !saved {
			return
		}
		// Securities and ticker symbols must never be substituted on a fuzzy match.
		if title == "" || len(hits) >= 1000 || (in.Mode == "search" && appHits[app] >= 80) || (in.Mode == "search" || in.Mode == "saved") && !strings.Contains(strings.ToLower(title+" "+more+" "+tags), term) && (kind == "stock" || normalized == "" || !activity.TitleMatches(title+" "+tags, normalized)) {
			return
		}
		appHits[app]++
		hits = append(hits, platform.Fields{"id": id, "title": title, "app": app, "kind": kind, "version": version, "saved": saved, "tags": tags})
	}
	// Use opaque child keys in Saved, while opening live parent records with
	// clients' normal access and revision validation. Titles never become keys.
	child := func(app, ref, id, title, kind string, version int, more, archive string) {
		before := len(hits)
		add(app, ref, title, kind, version, more)
		if len(hits) > before {
			hits[before]["id"] = id
			hits[before]["ref"] = ref
			hits[before]["archive"] = archive
		}
	}
	academy := in.Scope == "academy" && (in.Mode == "search" || in.Mode == "recent")
	if !academy && !actor.Protected && actor.Authorize(ctx, tx, "") == nil && !actor.Restricted && actor.Age >= 18 {
		switch in.Mode {
		case "storage":
			var size, pending int64
			if e = tx.QueryRowContext(ctx, "SELECT coalesce(sum(bytes),0),count(*) FILTER(WHERE state='pending') FROM cinema_objects WHERE owner=$1 AND NOT concealed", actor.ID).Scan(&size, &pending); e != nil {
				return nil, e
			}
			add("cinema", "", fmt.Sprintf("%.1f MB · %d incomplete", float64(size)/(1<<20), pending), "Media", 0, "")
		case "shared", "revoke":
			if in.Mode == "shared" || in.App == "cinema" {
				l, err := cinemamodel.ReadLayout(ctx, tx, actor)
				if err != nil {
					return nil, err
				}
				legacy, _, err := cinemamodel.CinemaCollections(ctx, tx, actor)
				if err != nil {
					return nil, err
				}
				groups, _, err := cinemamodel.ShelfData(ctx, tx, actor, l, legacy)
				if err != nil {
					return nil, err
				}
				if in.Mode == "revoke" {
					g := cinemamodel.PickShelf(groups, in.ID)
					if g == nil || !in.Confirm {
						return nil, platform.Forbidden
					}
					if _, err = cinemapkg.PutLayout(ctx, tx, actor, cinemapkg.CinemaInput{Version: in.Version, Operation: "share", Shelf: *g}); err != nil {
						return nil, err
					}
					return platform.Done, tx.Commit()
				}
				rows, err := tx.QueryContext(ctx, "SELECT id FROM cinema_objects WHERE owner=$1 AND NOT concealed AND share AND state='ready'", actor.ID)
				if err != nil {
					return nil, err
				}
				shared := map[string]bool{}
				for rows.Next() {
					var id string
					if err = rows.Scan(&id); err != nil {
						rows.Close()
						return nil, err
					}
					shared[id] = true
				}
				rows.Close()
				if rows.Err() != nil {
					return nil, rows.Err()
				}
				for _, g := range groups {
					if slices.ContainsFunc(g.Items, func(id string) bool { return shared[id] }) {
						add("cinema", g.ID, g.Name, g.Type, l.Revision, "")
					}
				}
			}
		case "search", "recent", "saved":
			query := cinemamodel.CinemaSelect + " AND o.owner=$1 AND o.purpose='video' AND o.state='ready' ORDER BY o.changed DESC LIMIT 500"
			if in.Mode == "recent" {
				query = cinemamodel.CinemaSelect + " AND p.object_id IS NOT NULL AND o.owner=$1 AND o.purpose='video' AND o.state='ready' ORDER BY o.changed DESC LIMIT 50"
			}
			args := []any{actor.ID, false, actor.Age}
			if in.Mode == "saved" {
				query = cinemamodel.CinemaSelect + " AND o.owner=$1 AND o.purpose='video' AND o.state='ready' AND o.id=ANY($4)"
				args = append(args, refIDs["cinema"])
			}
			rows, err := tx.QueryContext(ctx, query, args...)
			if err != nil {
				return nil, err
			}
			var watched []cinemamodel.CinemaTitle
			for rows.Next() {
				m, err := cinemamodel.CinemaRead(rows, actor)
				if err != nil {
					rows.Close()
					return nil, err
				}
				if in.Mode == "recent" {
					if m.Progress.Position > 0 && !m.Progress.Watched && m.Progress.PlayedAt != nil {
						watched = append(watched, m)
					}
				} else {
					index := len(hits)
					add("cinema", m.ID, m.Metadata.Title, m.Metadata.Kind, m.Version, m.Metadata.Series+" "+m.Metadata.Description)
					if len(hits) > index && in.Mode == "search" {
						if m.Metadata.Poster != "" {
							hits[index]["poster"] = m.Metadata.Poster
						}
						if synopsis := []rune(m.Metadata.Description); len(synopsis) > 0 {
							hits[index]["snippet"] = string(synopsis[:min(240, len(synopsis))])
						}
					}
					if in.Mode == "saved" {
						for k := range refs {
							value, ok := strings.CutPrefix(k, "cinema/"+m.ID+"#")
							if !ok {
								continue
							}
							pos, e := strconv.ParseUint(value, 10, 32)
							if e != nil || pos > 864000 {
								continue
							}
							before := len(hits)
							child("cinema", m.ID+"#"+value, m.ID, m.Metadata.Title, "continue", m.Version, m.Metadata.Series, "")
							if len(hits) > before {
								hits[before]["position"] = pos
							}
						}
					} else if m.Progress.Position > 0 && len(hits) > 0 && hits[len(hits)-1]["id"] == m.ID {
						hits[len(hits)-1]["position"] = m.Progress.Position
					}
				}
			}
			rows.Close()
			if rows.Err() != nil {
				return nil, rows.Err()
			}
			slices.SortFunc(watched, func(a, b cinemamodel.CinemaTitle) int { return b.Progress.PlayedAt.Compare(*a.Progress.PlayedAt) })
			for _, m := range watched[:min(4, len(watched))] {
				before := len(hits)
				add("cinema", m.ID, m.Metadata.Title, "Continue watching", m.Version, "")
				if len(hits) > before {
					hits[before]["position"] = m.Progress.Position
				}
			}
		}
	}
	if !academy && in.Mode == "search" {
		if member, err := platform.Who(ctx, tx, r); err == nil && !member.Restricted {
			if lock, err := platform.FinanceLock(ctx, tx, actor.ID, actor.Session); err == nil && !lock.Enabled {
				rows, err := tx.QueryContext(ctx, `SELECT id,coalesce(body->>'name',body->>'shop',body->>'category',''),body->>'kind' FROM entries WHERE owner=$1 AND body->>'kind' IN ('expense','income','transfer') AND strpos(lower(concat_ws(' ',body->>'name',body->>'shop',body->>'category')),$2)>0 LIMIT 20`, actor.ID, term)
				if err != nil {
					return nil, err
				}
				for rows.Next() {
					var id, title, kind string
					if err = rows.Scan(&id, &title, &kind); err != nil {
						rows.Close()
						return nil, err
					}
					add("finance", id, title, kind, 0, term)
				}
				rows.Close()
				if rows.Err() != nil {
					return nil, rows.Err()
				}
			}
		}
	}
	if !academy && (in.Mode == "search" || in.Mode == "saved" && len(refIDs["markets"]) != 0) {
		gate, err := s.AppPolicy(ctx, tx, platform.AppSession{Member: actor.Member, Session: actor.Session, App: "markets"})
		if err != nil {
			return nil, err
		}
		if !gate.Restricted && !gate.Protected && gate.Check() == nil {
			a := platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: gate}
			appendListing := func(x marketsmodel.Listing) {
				add("markets", x.ID, x.Ticker+" · "+x.Name, "stock", 0, x.ID+" "+x.Venue+" "+x.Currency)
			}
			if in.Mode == "saved" {
				for _, id := range refIDs["markets"] {
					if x, ok := marketsmodel.ListedInstrument(a, id, "USD"); ok {
						appendListing(x)
					}
				}
			} else {
				world, e := marketsmodel.SearchWorld(ctx, tx, term, "", "")
				if e != nil {
					return nil, e
				}
				seen := map[string]bool{}
				for _, x := range world {
					appendListing(x)
					seen[x.ID] = true
				}
				addStatic := func(id string) {
					if !seen[id] {
						if x, ok := marketsmodel.MarketListing(id, "USD"); ok {
							appendListing(x)
							seen[id] = true
						}
					}
				}
				for id := range marketsmodel.Companies {
					addStatic(id)
				}
				for id := range marketsmodel.ExchangeListings {
					addStatic("EGX-" + id)
				}
				for id := range marketsmodel.GlobalListings {
					addStatic(id)
				}
				for id := range marketsmodel.DigitalAssets {
					addStatic("CRYPTO-" + id)
				}
				for _, id := range marketsmodel.MetalGrades {
					addStatic("METALS-" + id)
				}
			}
		}
	}
	kinds := map[string][]string{"music": {"track", "playlist", "episode", "station"}, "learning": {"course"}, "daily": {"task", "routine", "event", "appointment", "block"}, "research": {"archive"}}
	if in.Mode == "search" || in.Mode == "saved" {
		kinds["projects"] = []string{"project"}
		kinds["learning"] = []string{"course", "academy-path"}
	}
	if academy {
		kinds["learning"] = []string{"course", "academy-path"}
	}
	for _, app := range []string{"music", "daily", "learning", "research", "projects"} {
		if kinds[app] == nil || in.Mode == "saved" && len(refIDs[app]) == 0 {
			continue
		}
		if academy && app != "research" && app != "learning" {
			continue
		}
		if in.Mode == "revoke" && in.App != app {
			continue
		}
		permission := app
		gate, err := s.AppPolicy(ctx, tx, platform.AppSession{Member: actor.Member, Session: actor.Session, App: permission})
		if err != nil {
			return nil, err
		}
		if gate.Protected || gate.Restricted || gate.Check() != nil {
			continue
		}
		gate.App = app
		a := platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: gate}
		if in.Mode == "storage" {
			size, err := a.Usage()
			if err != nil {
				return nil, err
			}
			var pending int
			if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM lifeos_file WHERE app=$1 AND owner=$2 AND checksum=''", app, actor.ID).Scan(&pending); err != nil {
				return nil, err
			}
			description := fmt.Sprintf("%.1f MB of %d MB · %d incomplete", float64(size)/(1<<20), a.Quota, pending)
			if platform.AcademyStorage(app) {
				description = fmt.Sprintf("%.1f MB · %d incomplete", float64(size)/(1<<20), pending)
			}
			add(app, "", description, "Files", 0, "")
			continue
		}
		if in.Mode == "revoke" {
			item, err := a.Get(in.ID, true)
			if err != nil || !item.Owned || !in.Confirm || item.Audience == "private" || item.Version != in.Version || !slices.Contains(kinds[app], item.Kind) || app == "daily" {
				return nil, platform.Forbidden
			}
			item.Audience = "private"
			if _, err = a.Save(item, item.Data); err != nil {
				return nil, err
			}
			if _, err = tx.ExecContext(ctx, "DELETE FROM lifeos_file_ticket WHERE app=$1 AND file_id IN (SELECT id FROM lifeos_file WHERE app=$1 AND item=$2)", app, item.ID); err != nil {
				return nil, err
			}
			return platform.Done, tx.Commit()
		}
		paperPositions := map[string]string{}
		if academy && app == "research" && in.Mode == "recent" {
			last, e := a.Tx.QueryContext(ctx, platform.AppItemQuery+" AND i.owner=$2 AND i.kind='paper-position' ORDER BY i.changed DESC LIMIT 100", app, actor.ID)
			if e != nil {
				return nil, e
			}
			for last.Next() {
				x, e := a.ReadItem(last)
				if e != nil {
					last.Close()
					return nil, e
				}
				var d struct{ Source string }
				if x.Owned && json.Unmarshal(x.Data, &d) == nil {
					paperPositions[x.Parent] = d.Source
				}
			}
			last.Close()
			if last.Err() != nil {
				return nil, last.Err()
			}
		}
		query := platform.AppItemQuery + " AND i.owner=$2 AND i.kind=ANY($3)"
		if in.Mode == "shared" {
			query += " AND i.audience<>'private'"
		}
		args := []any{app, actor.ID, kinds[app]}
		snapshots := map[string][2]string{}
		if in.Mode == "saved" && app != "research" {
			query += " AND i.id=ANY($4) ORDER BY i.changed DESC"
			args = append(args, refIDs[app])
		} else if academy && in.Mode == "recent" {
			query += " ORDER BY greatest(i.changed,coalesce((SELECT max(p.changed) FROM lifeos_item p WHERE p.app=i.app AND p.owner=i.owner AND p.kind IN ('progress','study-position','reviews','exam','paper-position') AND p.parent=i.id),i.changed)) DESC LIMIT 5"
		} else if in.Mode == "recent" {
			if app != "music" {
				continue
			}
			query += " AND EXISTS(SELECT 1 FROM lifeos_item p WHERE p.app=i.app AND p.owner=i.owner AND p.kind='progress' AND p.parent=i.id) ORDER BY (SELECT max(p.changed) FROM lifeos_item p WHERE p.app=i.app AND p.owner=i.owner AND p.kind='progress' AND p.parent=i.id) DESC LIMIT 3"
		} else if in.Mode == "search" || in.Mode == "saved" {
			query += " ORDER BY i.changed DESC"
		} else {
			query += " ORDER BY i.changed DESC LIMIT 300"
		}
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			if in.Mode == "search" && appHits[app] >= 80 {
				break
			}
			item, err := a.ReadItem(rows)
			if err != nil {
				rows.Close()
				return nil, err
			}
			var meta struct {
				Title, Name, Artist, Album, Author, Note, Category, Summary string
				Anchor, Text, Outlet, Goal, Description, Snapshot           string
				Tasks                                                       []projectsmodel.ProjectTask
				Cards, Lessons                                              int
				Hidden                                                      bool
				Rows                                                        []researchpkg.ResearchRow
			}
			if json.Unmarshal(item.Data, &meta) != nil || meta.Hidden {
				continue
			}
			label := meta.Title
			if label == "" {
				label = meta.Name
			}
			if label == "" && item.Kind == "mark" {
				label = strings.TrimSpace(meta.Anchor + " " + meta.Note)
				if label == "" {
					label = "Bookmark"
				}
				if len([]rune(label)) > 120 {
					label = string([]rune(label)[:120]) + "…"
				}
				if in.Mode == "search" || in.Mode == "saved" {
					child(app, item.ID, item.Parent, label, "mark", item.Version, meta.Anchor+" "+meta.Note, item.ID)
					continue
				}
			}
			if app == "research" {
				for _, row := range meta.Rows {
					if row.Exclude == "" && (paperPositions[item.ID] == "" || paperPositions[item.ID] == row.ID) {
						before := len(hits)
						add(app, row.ID, row.Title, "Paper", 0, "")
						if len(hits) > before {
							hits[before]["archive"] = item.ID
							if academy && in.Mode == "recent" {
								break
							}
						}
					}
				}
				continue
			}
			kind := item.Kind
			if academy {
				if item.Kind == "course" && meta.Lessons == 0 && meta.Cards > 0 {
					kind = "flashcards"
				}
				if item.Kind == "academy-path" {
					kind = "path"
				}
				meta.Author += " " + meta.Summary
			}
			if in.Mode == "search" || in.Mode == "saved" {
				if app == "learning" && item.Kind == "course" && meta.Snapshot != "" {
					snapshots[meta.Snapshot] = [2]string{item.ID, label}
				}
				if app == "projects" {
					for _, task := range meta.Tasks {
						index := len(hits)
						child(app, item.ID+"#"+task.ID, item.ID, task.Title+" · "+label, "task", item.Version, task.Description, task.Title)
						if in.Mode == "search" && len(hits) > index {
							hits[index]["due"] = task.Due
							hits[index]["stage"] = task.Stage
							hits[index]["unfinished"] = task.Completed == ""
						}
					}
				}
			}
			idx := len(hits)
			add(app, item.ID, label, kind, item.Version, strings.Join([]string{meta.Artist, meta.Album, meta.Author, meta.Summary, meta.Text, meta.Outlet, meta.Goal, meta.Description, meta.Note}, " "))
			if in.Mode == "search" && len(hits) > idx {
				hits[idx]["updated"] = item.Changed.Unix()
				if app == "music" {
					hits[idx]["snippet"] = strings.Trim(strings.Join([]string{meta.Artist, meta.Album}, " · "), " ·")
					if item.Kind == "episode" && item.Parent != "" {
						hits[idx]["feed"] = item.Parent
					}
				}
				if app == "learning" && meta.Lessons > 0 {
					hits[idx]["lessonCount"] = meta.Lessons
				}
			}
		}
		rows.Close()
		if rows.Err() != nil {
			return nil, rows.Err()
		}
		if in.Mode == "search" && (app == "music" || app == "learning") {
			if err := activity.SpotlightDetails(a, hits); err != nil {
				return nil, err
			}
		}
		if in.Mode == "saved" || in.Mode == "search" {
			var extra []platform.Fields
			if app == "research" {
				extra, err = system.DeskPapers(a, term, in.Mode == "saved", refs)
			}
			if err != nil {
				return nil, err
			}
			hits = append(hits, extra...)
		}
		if len(snapshots) > 0 && len(hits) < 1000 {
			keys := make([]string, 0, len(snapshots))
			for k := range snapshots {
				keys = append(keys, k)
			}
			lessons, e := tx.QueryContext(ctx, platform.AppItemQuery+" AND i.owner=$2 AND i.kind='snapshot' AND i.id=ANY($3)", app, actor.ID, keys)
			if e != nil {
				return nil, e
			}
			for lessons.Next() {
				if in.Mode == "search" && appHits[app] >= 80 {
					break
				}
				x, e := a.ReadItem(lessons)
				if e != nil {
					lessons.Close()
					return nil, e
				}
				var snap academymodel.LearnSnapshot
				if !x.Owned || json.Unmarshal(x.Data, &snap) != nil {
					continue
				}
				parent := snapshots[x.ID]
				if parent[0] == "" {
					continue
				}
				for _, lesson := range snap.Course.Lessons {
					before := len(hits)
					child(app, parent[0]+"#"+lesson.ID, parent[0], lesson.Title+" · "+parent[1], "lesson", x.Version, lesson.Text+" "+lesson.Section, lesson.ID)
					if in.Mode == "search" && len(hits) > before {
						mediamodel.DeskMatch(hits[before], lesson.Text, term, true)
					}
				}
				if in.Mode == "search" {
					for _, card := range snap.Course.Cards {
						if appHits[app] >= 80 {
							break
						}
						heading := strings.Join(strings.Fields(card.Front), " ")
						if heading == "" {
							continue
						}
						if runes := []rune(heading); len(runes) > 110 {
							heading = string(runes[:110]) + "…"
						}
						child(app, parent[0]+"#"+card.ID, parent[0], heading+" · "+parent[1], "flashcards", x.Version, card.Topic+" "+card.Deck+" "+strings.Join(card.Tags, " "), card.ID)
					}
				}
			}
			lessons.Close()
			if lessons.Err() != nil {
				return nil, lessons.Err()
			}
		}
	}
	if in.Mode == "search" {
		score := func(hit platform.Fields) int {
			v := strings.ToLower(hit["title"].(string))
			if v == term {
				return 0
			}
			if strings.HasPrefix(v, term) {
				return 1
			}
			if strings.Contains(v, term) {
				return 2
			}
			return 3
		}
		slices.SortStableFunc(hits, func(a, b platform.Fields) int { return score(a) - score(b) })
	}
	if in.Mode == "revoke" {
		return nil, platform.Forbidden
	}
	if writeRef {
		if len(hits) != 1 {
			return nil, platform.Missing
		}
		b, err := platform.AppSeal(in.App, actor.ID, "saved/"+in.ID, []byte(strings.TrimSpace(in.Tags)), true)
		if err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO lifeos_saved_reference(member,app,item,tags) VALUES($1,$2,$3,$4) ON CONFLICT(member,app,item) DO UPDATE SET tags=excluded.tags,changed=now()", actor.ID, in.App, in.ID, b); err != nil {
			return nil, err
		}
		return platform.Done, tx.Commit()
	}
	return platform.Fields{"hits": hits}, nil
}
