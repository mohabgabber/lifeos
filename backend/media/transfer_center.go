package media

import (
	"context"
	cinemapkg "lifeos/backend/cinema"
	cinemamodel "lifeos/backend/cinema/model"
	"lifeos/backend/household"
	"lifeos/backend/internal/platform"
	mediamodel "lifeos/backend/media/model"
	toolboxmodel "lifeos/backend/toolbox/model"
	"net/http"
	"slices"
	"time"
)

func TransferCenter(s *platform.Server, _ http.ResponseWriter, r *http.Request) (any, error) {
	var in mediamodel.CenterRequest
	if e := platform.Decode(r, &in); e != nil {
		return nil, e
	}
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
	allowedCinema := actor.Authorize(ctx, tx, "") == nil && actor.Age >= 18 && !actor.Restricted
	policy := func(app string) (platform.AppSession, error) {
		return s.AppPolicy(ctx, tx, platform.AppSession{Member: actor.Member, Session: actor.Session, App: app})
	}
	music, e := policy("music")
	if e != nil {
		return nil, e
	}
	allowedMusic := music.Check() == nil && !music.Restricted
	list := in.Action == "" || in.Action == "list"
	if !list {
		if in.App != "music" && in.App != "cinema" || in.App == "music" && !allowedMusic || in.App == "cinema" && !allowedCinema {
			return nil, platform.Forbidden
		}
		switch in.Kind {
		case "radio":
			if in.App != "music" || in.Action != "cancel" {
				return nil, platform.Forbidden
			}
			_, e = tx.ExecContext(ctx, "UPDATE radio_job SET state='cancelled' WHERE owner=$1 AND id=$2 AND kind='record' AND state IN ('scheduled','recording')", actor.ID, in.ID)
		case "rss":
			if in.App != "music" || in.Action != "retry" {
				return nil, platform.Forbidden
			}
			res, err := tx.ExecContext(ctx, "UPDATE lifeos_podcast_due d SET due=now(),state='queued' FROM lifeos_item i WHERE d.item=$1 AND d.state='failed' AND i.app=d.app AND i.id=d.item AND i.owner=$2", in.ID, actor.ID)
			if err != nil {
				return nil, err
			}
			if n, _ := res.RowsAffected(); n != 1 {
				return nil, platform.Missing
			}
		case "youtube":
			if !slices.Contains([]string{"cancel", "retry", "dismiss"}, in.Action) {
				return nil, platform.Bad("Unknown import action")
			}
			session := music
			if in.App == "cinema" {
				session = platform.AppSession{Member: actor.Member, Session: actor.Session, App: "cinema", Quota: actor.Quota}
			}
			_, e = mediamodel.ManageYoutube(platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: session}, mediamodel.YoutubeInput{Op: in.Action, ID: in.ID})
		case "torrent":
			if in.App != "cinema" {
				return nil, platform.Forbidden
			}
			c := cinemapkg.TransferFor(actor)
			if c == nil {
				return nil, platform.Forbidden
			}
			e = c.CenterAction(ctx, tx, actor, in)
		default:
			return nil, platform.Bad("Unknown transfer")
		}
		if e != nil {
			return nil, e
		}
		return platform.Done, tx.Commit()
	}
	result := []mediamodel.CenterRow{}
	toolbox, e := policy("toolbox")
	if e != nil {
		return nil, e
	}
	if toolbox.Check() == nil {
		jobs, err := toolboxmodel.TbTransfers(platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: toolbox}, in.Details)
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
			x := mediamodel.CenterRow{Kind: "youtube", App: app, Label: "YouTube import"}
			if e = rows.Scan(&x.ID, &x.State, &raw); e != nil {
				rows.Close()
				return nil, e
			}
			t := mediamodel.YoutubeTask{Id: x.ID, App: app, Owner: actor.ID}
			if e = t.Open(raw); e != nil {
				rows.Close()
				return nil, e
			}
			if t.Job.Direct {
				x.Label = "Direct video import"
				if app == "music" {
					x.Label = "Direct audio import"
				}
				x.Bytes, x.Total = t.Job.Bytes, t.Job.TotalBytes
				if x.State == "running" {
					x.Rate = t.Job.Rate
				}
			} else if t.Job.Playlist {
				x.Label = "YouTube playlist"
			}
			x.Count = len(t.Job.IDs)
			for _, item := range t.Job.Items {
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
				if t.Job.Direct && x.Total > 0 {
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
				if t.Job.Direct || mediamodel.YoutubeReady() {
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
			x := mediamodel.CenterRow{App: "music", Kind: "rss", Label: "Podcast feed"}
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
			x := mediamodel.CenterRow{App: source.app, Kind: source.kind, Label: source.label}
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
	storage := platform.Fields{}
	if in.Details {
		if member, err := platform.Who(ctx, tx, r); err == nil && !member.Restricted {
			used, quota, err := household.MemberStorage(ctx, tx, member.ID)
			if err != nil {
				return nil, err
			}
			storage["finance"] = platform.Fields{"used": used, "quota": int64(quota) << 20}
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
			if a.Check() == nil {
				storage[app] = platform.Fields{"used": size, "quota": int64(a.Quota) << 20}
			}
		}
		if allowedCinema {
			var size int64
			if e = tx.QueryRowContext(ctx, "SELECT coalesce(sum(bytes),0) FROM cinema_storage WHERE owner=$1 AND NOT concealed", actor.ID).Scan(&size); e != nil {
				return nil, e
			}
			storage["cinema"] = platform.Fields{"used": size, "quota": int64(actor.Quota) << 20}
		}
	}
	unavailable := false
	if c := cinemapkg.TransferFor(actor); allowedCinema && c != nil {
		scope, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		action := "progress"
		if in.Details {
			action = "list"
		}
		data, err := c.TransferRequest(scope, tx, actor, cinemamodel.TransferAction{Action: action})
		if err != nil {
			unavailable = true
		} else {
			for _, j := range data.(cinemamodel.TransferArgs)["jobs"].([]cinemamodel.TransferJob) {
				result = append(result, mediamodel.TorrentSummary(j))
			}
		}
	}
	return platform.Fields{"jobs": result, "storage": storage, "unavailable": unavailable}, nil
}
