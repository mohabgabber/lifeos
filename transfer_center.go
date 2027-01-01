package main

import (
	"context"
	"database/sql"
	"net/http"
	"slices"
	"strconv"
	"time"
)

// The cross-app view contains counts, never filenames, URLs, magnets, playback
// grants or decrypted titles. Commands go through the original app policy.
type centerRequest struct {
	Action  string `json:"action"`
	App     string `json:"app"`
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	Details bool   `json:"details"`
	Confirm bool   `json:"confirm"`
}
type centerRow struct {
	ID        string    `json:"id"`
	App       string    `json:"app"`
	Kind      string    `json:"kind"`
	State     string    `json:"state"`
	Label     string    `json:"label"`
	Count     int       `json:"count,omitempty"`
	Completed int       `json:"completed,omitempty"`
	Bytes     int64     `json:"bytes,omitempty"`
	Total     int64     `json:"total,omitempty"`
	Rate      int       `json:"rate,omitempty"`
	Progress  float64   `json:"progress"`
	Actions   []string  `json:"actions,omitempty"`
	Parts     []float64 `json:"parts,omitempty"`
}

func (s *server) transferCenter(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in centerRequest
	if e := decode(r, &in); e != nil {
		return nil, e
	}
	ctx := r.Context()
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	actor, e := cinemaMember(ctx, tx, r)
	if e != nil {
		return nil, e
	}
	allowedCinema := actor.authorize(ctx, tx, "") == nil && actor.age >= 18 && !actor.Restricted
	policy := func(app string) (appSession, error) {
		return s.appPolicy(ctx, tx, appSession{member: actor.member, Session: actor.session, App: app})
	}
	music, e := policy("music")
	if e != nil {
		return nil, e
	}
	allowedMusic := music.check() == nil && !music.Restricted
	list := in.Action == "" || in.Action == "list"
	if !list {
		if in.App != "music" && in.App != "cinema" || in.App == "music" && !allowedMusic || in.App == "cinema" && !allowedCinema {
			return nil, forbidden
		}
		switch in.Kind {
		case "radio":
			if in.App != "music" || in.Action != "cancel" {
				return nil, forbidden
			}
			_, e = tx.ExecContext(ctx, "UPDATE radio_job SET state='cancelled' WHERE owner=$1 AND id=$2 AND kind='record' AND state IN ('scheduled','recording')", actor.ID, in.ID)
		case "rss":
			if in.App != "music" || in.Action != "retry" {
				return nil, forbidden
			}
			res, err := tx.ExecContext(ctx, "UPDATE lifeos_podcast_due d SET due=now(),state='queued' FROM lifeos_item i WHERE d.item=$1 AND d.state='failed' AND i.app=d.app AND i.id=d.item AND i.owner=$2", in.ID, actor.ID)
			if err != nil {
				return nil, err
			}
			if n, _ := res.RowsAffected(); n != 1 {
				return nil, missing
			}
		case "youtube":
			if !slices.Contains([]string{"cancel", "retry", "dismiss"}, in.Action) {
				return nil, bad("Unknown import action")
			}
			session := music
			if in.App == "cinema" {
				session = appSession{member: actor.member, Session: actor.session, App: "cinema", Quota: actor.quota}
			}
			_, e = manageYoutube(appRequest{ctx, tx, session}, youtubeInput{Op: in.Action, ID: in.ID})
		case "torrent":
			if in.App != "cinema" {
				return nil, forbidden
			}
			c := transferFor(actor)
			if c == nil {
				return nil, forbidden
			}
			e = c.centerAction(ctx, tx, actor, in)
		default:
			return nil, bad("Unknown transfer")
		}
		if e != nil {
			return nil, e
		}
		return done, tx.Commit()
	}
	result := []centerRow{}
	toolbox, e := policy("toolbox")
	if e != nil {
		return nil, e
	}
	if toolbox.check() == nil {
		jobs, err := tbTransfers(appRequest{ctx, tx, toolbox}, in.Details)
		if err != nil {
			return nil, err
		}
		result = append(result, jobs...)
	}
	for _, app := range []string{"music", "cinema"} {
		if app == "music" && !allowedMusic || app == "cinema" && !allowedCinema {
			continue
		}
		rows, e := tx.QueryContext(ctx, "SELECT id,state,payload FROM media_imports WHERE owner=$1 AND app=$2 AND NOT concealed ORDER BY state IN ('running','queued') DESC,created DESC LIMIT 120", actor.ID, app)
		if e != nil {
			return nil, e
		}
		for rows.Next() {
			var raw []byte
			x := centerRow{Kind: "youtube", App: app, Label: "YouTube import"}
			if e = rows.Scan(&x.ID, &x.State, &raw); e != nil {
				rows.Close()
				return nil, e
			}
			t := youtubeTask{id: x.ID, app: app, owner: actor.ID}
			if e = t.open(raw); e != nil {
				rows.Close()
				return nil, e
			}
			if t.job.Direct {
				x.Label = "Direct video import"
				if app == "music" {
					x.Label = "Direct audio import"
				}
				x.Bytes, x.Total = t.job.Bytes, t.job.TotalBytes
				if x.State == "running" {
					x.Rate = t.job.Rate
				}
			} else if t.job.Playlist {
				x.Label = "YouTube playlist"
			}
			x.Count = len(t.job.IDs)
			for _, item := range t.job.Items {
				value := 0.0
				if item != "" {
					x.Completed++
					value = 1
				}
				if in.Details && x.Count > 1 {
					x.Parts = append(x.Parts, value)
				}
			}
			if x.Count > 0 {
				x.Progress = float64(x.Completed) / float64(x.Count)
				if t.job.Direct && x.Total > 0 {
					x.Progress = min(.99, float64(x.Bytes)/float64(x.Total))
				}
			}
			switch x.State {
			case "queued", "running":
				x.Actions = []string{"cancel"}
			case "complete":
				x.Progress = 1
				x.Actions = []string{"dismiss"}
			default:
				if x.State != "cancelled" {
					x.State = "failed"
				}
				x.Actions = []string{"dismiss"}
				if t.job.Direct || youtubeReady() {
					x.Actions = append(x.Actions, "retry")
				}
			}
			result = append(result, x)
		}
		rows.Close()
		if e = rows.Err(); e != nil {
			return nil, e
		}
	}
	if allowedMusic {
		rows, err := tx.QueryContext(ctx, "SELECT i.id,d.state FROM lifeos_podcast_due d JOIN lifeos_item i ON i.app=d.app AND i.id=d.item WHERE i.owner=$1 AND (d.state<>'complete' OR (i.created>now()-interval '24 hours' AND d.due>now())) ORDER BY d.state='complete',i.created DESC", actor.ID)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			x := centerRow{App: "music", Kind: "rss", Label: "Podcast feed"}
			if err = rows.Scan(&x.ID, &x.State); err != nil {
				rows.Close()
				return nil, err
			}
			if x.State == "failed" {
				x.Actions = []string{"retry"}
			}
			if x.State == "complete" {
				x.Progress = 1
			}
			result = append(result, x)
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return nil, err
		}
	}
	for _, source := range []struct {
		visible               bool
		app, kind, label, sql string
	}{
		{allowedMusic, "music", "radio", "Radio recording", `SELECT id,CASE state WHEN 'completed' THEN 'complete' WHEN 'recording' THEN 'running' WHEN 'scheduled' THEN 'queued' ELSE state END, bytes,CASE WHEN state='completed' THEN 1 ELSE greatest(0,least(0.99,extract(epoch from now()-due)/(60*greatest(1,minutes)))) END FROM radio_job WHERE owner=$1 AND kind='record' ORDER BY state IN ('scheduled','recording') DESC,due DESC LIMIT 40`},
	} {
		if !source.visible {
			continue
		}
		list, e := tx.QueryContext(ctx, source.sql, actor.ID)
		if e != nil {
			return nil, e
		}
		for list.Next() {
			x := centerRow{App: source.app, Kind: source.kind, Label: source.label}
			if e = list.Scan(&x.ID, &x.State, &x.Bytes, &x.Progress); e != nil {
				list.Close()
				return nil, e
			}
			if x.Kind == "radio" && (x.State == "queued" || x.State == "running") {
				x.Actions = []string{"cancel"}
			}
			result = append(result, x)
		}
		list.Close()
		if e = list.Err(); e != nil {
			return nil, e
		}
	}
	storage := fields{}
	if in.Details {
		if member, err := who(ctx, tx, r); err == nil && !member.Restricted {
			used, quota, err := memberStorage(ctx, tx, member.ID)
			if err != nil {
				return nil, err
			}
			storage["finance"] = fields{"used": used, "quota": int64(quota) << 20}
		}
		rows, e := tx.QueryContext(ctx, "SELECT app,sum(total) FROM lifeos_file WHERE owner=$1 GROUP BY app", actor.ID)
		if e != nil {
			return nil, e
		}
		sizes := map[string]int64{}
		for rows.Next() {
			var app string
			var size int64
			if e = rows.Scan(&app, &size); e != nil {
				rows.Close()
				return nil, e
			}
			sizes[app] = size
		}
		rows.Close()
		if e = rows.Err(); e != nil {
			return nil, e
		}
		for app, size := range sizes {
			a, e := policy(app)
			if e != nil {
				return nil, e
			}
			if a.check() == nil {
				storage[app] = fields{"used": size, "quota": int64(a.Quota) << 20}
			}
		}
		if allowedCinema {
			var size int64
			if e = tx.QueryRowContext(ctx, "SELECT coalesce(sum(bytes),0) FROM cinema_storage WHERE owner=$1 AND NOT concealed", actor.ID).Scan(&size); e != nil {
				return nil, e
			}
			storage["cinema"] = fields{"used": size, "quota": int64(actor.quota) << 20}
		}
	}
	unavailable := false
	if c := transferFor(actor); allowedCinema && c != nil {
		scope, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		action := "progress"
		if in.Details {
			action = "list"
		}
		data, err := c.transferRequest(scope, tx, actor, transferAction{Action: action})
		if err != nil {
			unavailable = true
		} else {
			for _, j := range data.(transferArgs)["jobs"].([]transferJob) {
				result = append(result, torrentSummary(j))
			}
		}
	}
	return fields{"jobs": result, "storage": storage, "unavailable": unavailable}, nil
}

func torrentSummary(j transferJob) centerRow {
	x := centerRow{ID: j.Collection, Kind: "torrent", App: "cinema", Label: "Torrent " + strconv.Itoa(j.Position+1), Rate: j.Down, Progress: j.Percent, State: "running"}
	if j.Remaining > 0 && j.Percent < 1 {
		x.Total = int64(float64(j.Remaining) / (1 - j.Percent))
		x.Bytes = x.Total - j.Remaining
	}
	for i, file := range j.Files {
		if i >= len(j.Wanted) || j.Wanted[i] != 1 || file.Length <= 0 {
			continue
		}
		x.Parts = append(x.Parts, float64(file.Completed)/float64(file.Length))
		x.Count++
		if file.Completed == file.Length {
			x.Completed++
		}
	}
	switch {
	case j.Ready && j.Phase == "done":
		x.State = "complete"
		x.Label = "Imported collection"
		x.Count = j.Imported
		x.Completed = j.Imported
		if j.Imported == 0 {
			x.State = "failed"
			x.Label = "No supported videos"
		}
	case j.StageFull:
		x.State = "failed"
		x.Label = "Torrent storage full"
	case j.Error != 0 || j.Phase == "storage" || j.Phase == "retry":
		x.State = "failed"
		x.Actions = []string{"verify"}
		if j.Phase == "storage" {
			x.Label = "Storage full"
		}
	case j.Ready:
		x.Label = "Adding to Cinema"
	case j.Metadata == 1 && j.Percent == 1 || j.Status == 1 || j.Status == 2:
		x.Label = "Verifying files"
	case j.Status == 0:
		x.State = "paused"
		x.Actions = []string{"resume"}
	default:
		x.Actions = []string{"pause", "first"}
	}
	if x.State != "complete" {
		x.Actions = append(x.Actions, "cancel")
	}
	return x
}

func (c *transferClient) centerAction(ctx context.Context, tx *sql.Tx, a cinemaActor, in centerRequest) error {
	if !slices.Contains([]string{"pause", "resume", "first", "verify", "cancel"}, in.Action) {
		return bad("Unknown torrent action")
	}
	if len(in.ID) != 64 {
		return missing
	}
	jobs, e := c.jobs(ctx, "", true)
	if e != nil {
		return e
	}
	for _, j := range jobs {
		if j.Collection != in.ID {
			continue
		}
		op := transferAction{ID: j.ID, Action: in.Action, Confirm: in.Confirm}
		if in.Action == "resume" {
			full, e := c.jobs(ctx, j.ID, false)
			if e != nil {
				return e
			}
			if len(full) != 1 || full[0].Collection != in.ID {
				return missing
			}
			for i, w := range full[0].Wanted {
				if w == 1 {
					op.Wanted = append(op.Wanted, i)
				}
			}
			if j.DownLimited {
				op.Download = j.DownLimit
			}
			if j.UpLimited {
				op.Upload = j.UpLimit
			}
		}
		_, e = c.transferRequest(ctx, tx, a, op)
		return e
	}
	return missing
}
